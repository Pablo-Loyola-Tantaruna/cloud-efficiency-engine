package analysis

import (
	"encoding/json"
	"math"
	"testing"

	"cloud-efficiency-engine/internal/analysis/capacity"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
)

func TestUnscopedCapacityUsesReplicaDemand(t *testing.T) {
	const gib int64 = 1024 * 1024 * 1024
	tests := []struct {
		name                          string
		replicas                      int
		totals                        bool
		cpu, memory                   int64
		suggestedCPU, suggestedMemory int64
		confidence                    domain.Confidence
		wantNodes                     int64
	}{
		{"per replica saturated", 7, false, 1000, 2 * gib, 0, 0, "", 0},
		{"aggregate saturated", 7, true, 7000, 14 * gib, 0, 0, "", 0},
		{"per replica trusted", 7, false, 1000, 2 * gib, 500, gib, domain.ConfidenceMedium, 3},
		{"aggregate trusted", 7, true, 7000, 14 * gib, 3500, 7 * gib, domain.ConfidenceMedium, 3},
		{"per replica advisory", 7, false, 1000, 2 * gib, 500, gib, domain.ConfidenceLow, 0},
		{"scaled to zero", 0, false, 1000, 2 * gib, 500, gib, domain.ConfidenceMedium, 0},
		{"aggregate zero desired", 0, true, 1000, 2 * gib, 0, 0, "", 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, useGroup := range []bool{false, true} {
				cluster := cost.ClusterCapacity{NodeCount: 4, CPUCapacityMillicores: 8000, MemoryCapacityBytes: 16 * gib, MonthlyCostUSD: 400}
				rule := capacity.ClusterRightsizingRule
				if useGroup {
					rule = capacity.NodeGroupRightsizingRule
					cluster.NodeGroups = []cost.NodeGroupCapacity{{Name: "general", NodeCount: 4, CPUCapacityMillicores: 8000, MemoryCapacityBytes: 16 * gib, MonthlyCostUSD: 400}}
				}
				t.Run(rule, func(t *testing.T) {
					w := WorkloadAnalysis{Workload: domain.WorkloadMetrics{Name: "api", Namespace: "demo", NodeGroup: "general", Replicas: tc.replicas, ResourceMetricsAreTotals: tc.totals, CPURequestMillicores: tc.cpu, MemoryRequestBytes: tc.memory}}
					if tc.suggestedCPU > 0 {
						w.Recommendations = []domain.Recommendation{{Confidence: tc.confidence, ResourceMetricsAreTotals: tc.totals, SuggestedCPURequestMillicores: tc.suggestedCPU, SuggestedMemoryRequestBytes: tc.suggestedMemory}}
					}
					report := AnalysisReport{Context: domain.AnalysisContext{ClusterName: "cluster"}, Workloads: []WorkloadAnalysis{w}, Attribution: &cost.AttributionReport{CostBasis: cost.CostBasisClusterPrice, Cluster: cluster}}
					assertReplicaCapacityReport(t, report, rule, tc.wantNodes)
				})
			}
		})
	}
}

func assertReplicaCapacityReport(t *testing.T, report AnalysisReport, rule string, wantNodes int64) {
	t.Helper()
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var decoded AnalysisReport
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	var got int64
	for _, r := range decoded.TopRecommendations {
		if r.Rule == rule {
			got = r.SuggestedNodeCount
			if r.MonthlySavingsUSD != float64(4-got)*100 {
				t.Errorf("unexpected modeled savings %+v", r)
			}
		}
	}
	if got != wantNodes {
		t.Errorf("capacity nodes=%d, want %d: %+v", got, wantNodes, decoded.TopRecommendations)
	}
	original, actual := report.Workloads[0], decoded.Workloads[0]
	if actual.Workload.CPURequestMillicores != original.Workload.CPURequestMillicores || actual.Workload.MemoryRequestBytes != original.Workload.MemoryRequestBytes {
		t.Fatal("report must preserve original workload metrics")
	}
	if len(actual.Recommendations) != len(original.Recommendations) {
		t.Fatal("report must preserve original recommendations")
	}
	if len(actual.Recommendations) > 0 && (actual.Recommendations[0].SuggestedCPURequestMillicores != original.Recommendations[0].SuggestedCPURequestMillicores || actual.Recommendations[0].SuggestedMemoryRequestBytes != original.Recommendations[0].SuggestedMemoryRequestBytes) {
		t.Fatal("report must preserve source recommendation units")
	}
}

// Invalid per-replica demand must disable capacity advice rather than drop
// just that workload and wrongly imply extra capacity. Other advice survives.
func TestInvalidCapacityReplicaDemandPreservesWorkloadAdvice(t *testing.T) {
	const gib int64 = 1024 * 1024 * 1024
	for _, invalid := range []domain.WorkloadMetrics{
		{Name: "negative", NodeGroup: "general", Replicas: -1, CPURequestMillicores: 1000, MemoryRequestBytes: gib},
		{Name: "overflow", NodeGroup: "general", Replicas: 2, CPURequestMillicores: math.MaxInt64, MemoryRequestBytes: gib},
	} {
		t.Run(invalid.Name, func(t *testing.T) {
			for _, topology := range []struct {
				name   string
				groups []cost.NodeGroupCapacity
			}{
				{name: "cluster"}, {name: "group", groups: []cost.NodeGroupCapacity{{Name: "general", NodeCount: 4, CPUCapacityMillicores: 8000, MemoryCapacityBytes: 16 * gib, MonthlyCostUSD: 400}}},
			} {
				t.Run(topology.name, func(t *testing.T) {
					workloads := []WorkloadAnalysis{
						{Workload: domain.WorkloadMetrics{Name: "valid", NodeGroup: "general", Replicas: 1, CPURequestMillicores: 1000, MemoryRequestBytes: gib}, Recommendations: []domain.Recommendation{{Rule: "WORKLOAD", Actionable: true, AnnualizedSavingsUSD: 100}}},
						{Workload: invalid},
					}
					attribution := &cost.AttributionReport{CostBasis: cost.CostBasisClusterPrice, Cluster: cost.ClusterCapacity{NodeCount: 4, CPUCapacityMillicores: 8000, MemoryCapacityBytes: 16 * gib, MonthlyCostUSD: 400, NodeGroups: topology.groups}}
					got := buildTopRecommendations(workloads, "cluster", attribution)
					if len(got) != 1 || got[0].Rule != "WORKLOAD" {
						t.Fatalf("expected only unrelated workload advice: %+v", got)
					}
				})
			}
		})
	}
}
