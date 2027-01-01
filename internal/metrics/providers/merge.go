package providers

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"cloud-efficiency-engine/internal/domain"
)

type workloadMergeData struct {
	metrics               domain.WorkloadMetrics
	nodeGroupSeen         bool
	nodeGroupAmbiguous    bool
	containerSeen         bool
	containerAmbiguous    bool
	workloadTypeSeen      bool
	workloadTypeAmbiguous bool
}

// Each workload recording rule is already aggregated by namespace and workload.
// Extra labels can identify overlapping sources; neither summing nor choosing
// the last series is defensible without knowing how those sources overlap.
func requireUniqueWorkloadSeries[T any](metric string, rows []T, labels func(T) map[string]string) error {
	seen := make(map[[2]string]struct{}, len(rows))
	for _, row := range rows {
		m := labels(row)
		key := [2]string{m["namespace"], m["workload"]}
		if _, exists := seen[key]; exists {
			return fmt.Errorf("multiple %s series for workload %q/%q", metric, key[0], key[1])
		}
		seen[key] = struct{}{}
	}
	return nil
}

// Workload totals represent nonnegative resource quantities. Keep the
// generic scalar parser unchanged because callers of QueryInstant can use
// signed or fractional values for other measurements.
func parseWorkloadQuantity(raw []interface{}, replicas bool) (int64, error) {
	value, err := parsePrometheusValue(raw)
	if err != nil {
		return 0, err
	}
	// 2^63 is the exclusive upper bound, exactly representable as float64.
	// Comparing to a rounded float64(MaxInt64) with > would admit 2^63.
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value >= float64(1<<63) {
		return 0, fmt.Errorf("workload quantity must be finite, nonnegative, and within int64 range")
	}
	if replicas && (math.Trunc(value) != value || value >= math.Ldexp(1, strconv.IntSize-1)) {
		return 0, fmt.Errorf("replica count must be a whole number within int range")
	}
	return int64(value), nil
}

func mergeMetrics(cpuRequests []prometheusResult, cpuUsage []prometheusResult, memoryRequests []prometheusResult, memoryUsage []prometheusResult, replicas []prometheusResult) ([]domain.WorkloadMetrics, error) {
	for _, input := range []struct {
		name string
		rows []prometheusResult
	}{
		{"CPU request", cpuRequests},
		{"CPU usage", cpuUsage},
		{"memory request", memoryRequests},
		{"memory usage", memoryUsage},
		{"replicas", replicas},
	} {
		if err := requireUniqueWorkloadSeries(input.name, input.rows, func(row prometheusResult) map[string]string { return row.Metric }); err != nil {
			return nil, err
		}
	}

	workloads := make(map[string]*workloadMergeData)

	getWorkload := func(metric map[string]string) *workloadMergeData {
		namespace := metric["namespace"]
		name := metric["workload"]
		key := namespace + "/" + name
		if workloads[key] == nil {
			workloads[key] = &workloadMergeData{metrics: domain.WorkloadMetrics{Namespace: namespace, Name: name, ResourceMetricsAreTotals: true}}
		}
		applyNodeGroupLabel(workloads[key], metric)
		applyContainerLabel(workloads[key], metric)
		applyWorkloadTypeLabel(workloads[key], metric)
		return workloads[key]
	}

	for _, item := range cpuRequests {
		value, err := parseWorkloadQuantity(item.Value, false)
		if err != nil {
			return nil, fmt.Errorf("parse CPU request for workload: %w", err)
		}
		getWorkload(item.Metric).metrics.CPURequestMillicores = value
	}
	for _, item := range cpuUsage {
		value, err := parseWorkloadQuantity(item.Value, false)
		if err != nil {
			return nil, fmt.Errorf("parse CPU usage for workload: %w", err)
		}
		getWorkload(item.Metric).metrics.CPUUsageMillicores = value
	}
	for _, item := range memoryRequests {
		value, err := parseWorkloadQuantity(item.Value, false)
		if err != nil {
			return nil, fmt.Errorf("parse memory request for workload: %w", err)
		}
		getWorkload(item.Metric).metrics.MemoryRequestBytes = value
	}
	for _, item := range memoryUsage {
		value, err := parseWorkloadQuantity(item.Value, false)
		if err != nil {
			return nil, fmt.Errorf("parse memory usage for workload: %w", err)
		}
		getWorkload(item.Metric).metrics.MemoryUsageBytes = value
	}
	for _, item := range replicas {
		value, err := parseWorkloadQuantity(item.Value, true)
		if err != nil {
			return nil, fmt.Errorf("parse replicas for workload: %w", err)
		}
		workload := getWorkload(item.Metric)
		workload.metrics.Replicas = int(value)
	}

	result := make([]domain.WorkloadMetrics, 0, len(workloads))
	for _, item := range workloads {
		if item.nodeGroupAmbiguous {
			item.metrics.NodeGroup = ""
		}
		if item.containerAmbiguous {
			item.metrics.ContainerName = ""
		}
		if item.workloadTypeAmbiguous {
			item.metrics.Type = domain.WorkloadUnknown
		}
		if !item.workloadTypeSeen {
			item.metrics.Type = domain.WorkloadUnknown
		}
		result = append(result, item.metrics)
	}
	return result, nil
}

func applyNodeGroupLabel(workload *workloadMergeData, metric map[string]string) {
	if workload == nil || workload.nodeGroupAmbiguous {
		return
	}

	candidate := ""
	for _, key := range []string{"node_group", "nodegroup", "node_pool", "nodepool", "eks_nodegroup", "aks_nodepool", "gke_nodepool"} {
		candidate = strings.TrimSpace(metric[key])
		if candidate != "" {
			break
		}
	}
	if candidate == "" {
		return
	}

	if !workload.nodeGroupSeen {
		workload.metrics.NodeGroup = candidate
		workload.nodeGroupSeen = true
		return
	}
	if !strings.EqualFold(workload.metrics.NodeGroup, candidate) {
		workload.metrics.NodeGroup = ""
		workload.nodeGroupAmbiguous = true
	}
}

func applyContainerLabel(workload *workloadMergeData, metric map[string]string) {
	if workload == nil || workload.containerAmbiguous {
		return
	}

	candidate := strings.TrimSpace(metric["container"])
	if candidate == "" || candidate == "POD" {
		return
	}

	if !workload.containerSeen {
		workload.metrics.ContainerName = candidate
		workload.containerSeen = true
		return
	}
	if workload.metrics.ContainerName != candidate {
		workload.metrics.ContainerName = ""
		workload.containerAmbiguous = true
	}
}

func applyWorkloadTypeLabel(workload *workloadMergeData, metric map[string]string) {
	if workload == nil || workload.workloadTypeAmbiguous {
		return
	}

	candidate := ""
	for _, key := range []string{"workload_kind", "workload_type", "kind", "owner_kind"} {
		candidate = strings.TrimSpace(metric[key])
		if candidate != "" {
			break
		}
	}
	if candidate == "" {
		return
	}

	workloadType := normalizeWorkloadType(candidate)
	if !workload.workloadTypeSeen {
		workload.metrics.Type = workloadType
		workload.workloadTypeSeen = true
		return
	}
	if workload.metrics.Type != workloadType {
		workload.metrics.Type = domain.WorkloadUnknown
		workload.workloadTypeAmbiguous = true
	}
}

func normalizeWorkloadType(value string) domain.WorkloadType {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "deployment":
		return domain.WorkloadDeployment
	case "statefulset", "stateful-set":
		return domain.WorkloadStatefulSet
	case "daemonset", "daemon-set":
		return domain.WorkloadDaemonSet
	case "job":
		return domain.WorkloadJob
	default:
		return domain.WorkloadUnknown
	}
}
