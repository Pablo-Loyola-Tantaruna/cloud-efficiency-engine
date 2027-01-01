package analysis

import (
	"encoding/json"
	"testing"

	"cloud-efficiency-engine/internal/analysis/capacity"
	"cloud-efficiency-engine/internal/analysis/optimizer"
	"cloud-efficiency-engine/internal/analysis/rules"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
	"cloud-efficiency-engine/internal/pricing"
)

func TestUnscopedReportCapacityUsesOnlyTrustedResourceSuggestions(t *testing.T) {
	const gib = 1024 * 1024 * 1024
	cluster := cost.ClusterCapacity{
		NodeCount: 4, CPUCapacityMillicores: 8000, MemoryCapacityBytes: 16 * gib, MonthlyCostUSD: 400,
	}
	for _, topology := range []struct {
		name, rule string
		groups     []cost.NodeGroupCapacity
	}{
		{name: "cluster", rule: capacity.ClusterRightsizingRule},
		{name: "node group", rule: capacity.NodeGroupRightsizingRule, groups: []cost.NodeGroupCapacity{{
			Name: "general", NodeCount: 4, CPUCapacityMillicores: 8000, MemoryCapacityBytes: 16 * gib, MonthlyCostUSD: 400,
		}}},
	} {
		t.Run(topology.name, func(t *testing.T) {
			for _, tc := range []struct {
				name          string
				cpu, memory   domain.Confidence
				wantReduction bool
			}{
				{name: "snapshot advisory", cpu: domain.ConfidenceLow, memory: domain.ConfidenceLow},
				{name: "missing confidence"},
				{name: "CPU advisory", cpu: domain.ConfidenceLow, memory: domain.ConfidenceHigh},
				{name: "memory advisory", cpu: domain.ConfidenceMedium, memory: domain.ConfidenceLow},
				{name: "medium confidence control", cpu: domain.ConfidenceMedium, memory: domain.ConfidenceMedium, wantReduction: true},
				{name: "high confidence control", cpu: domain.ConfidenceHigh, memory: domain.ConfidenceHigh, wantReduction: true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					report := capacityConfidenceReport(t, cluster, topology.groups)
					for i := range report.Workloads[0].Recommendations {
						rec := &report.Workloads[0].Recommendations[i]
						rec.Confidence = tc.cpu
						if rec.SuggestedMemoryRequestBytes > 0 {
							rec.Confidence = tc.memory
						}
					}
					assertCapacityConfidenceReport(t, report, topology.rule, tc.wantReduction)
				})
			}
		})
	}
}

func assertCapacityConfidenceReport(t *testing.T, report AnalysisReport, rule string, wantReduction bool) {
	t.Helper()
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var decoded AnalysisReport
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, rec := range decoded.TopRecommendations {
		if rec.Rule != rule {
			continue
		}
		found = true
		if rec.SuggestedNodeCount != 1 || rec.MonthlySavingsUSD != 300 {
			t.Errorf("unexpected capacity estimate: %+v", rec)
		}
	}
	if found != wantReduction {
		t.Errorf("capacity reduction=%v, want %v; recommendations: %+v", found, wantReduction, decoded.TopRecommendations)
	}
	if len(decoded.Workloads[0].Recommendations) != 2 {
		t.Fatal("workload advisory evidence must remain inspectable")
	}
}

// Generate actual snapshot advisories through the engine's workload analysis path.
// The synthetic attribution represents the unscoped, whole-cluster report model,
// not the namespace-only HTTP route.
func capacityConfidenceReport(t *testing.T, cluster cost.ClusterCapacity, groups []cost.NodeGroupCapacity) AnalysisReport {
	t.Helper()
	const gib = 1024 * 1024 * 1024
	engine := NewEngine(nil, nil, nil, []rules.Rule{rules.NewCPUOverprovisioningRule(), rules.NewMemoryOverprovisioningRule()},
		optimizer.DefaultOptimizationPolicy(), nil, cost.NewCalculator(730))
	workload := engine.analyzeWorkload(domain.WorkloadMetrics{
		Namespace: "demo", Name: "api", NodeGroup: "general", Replicas: 1,
		CPURequestMillicores: 7000, CPUUsageMillicores: 150,
		MemoryRequestBytes: 14 * gib, MemoryUsageBytes: gib / 4,
	}, nil, pricing.ResourcePricing{CPUPerCoreHour: 0.04, MemoryPerGBHour: 0.005})
	if len(workload.Recommendations) != 2 {
		t.Fatalf("expected two snapshot advisories: %+v", workload.Recommendations)
	}
	for _, rec := range workload.Recommendations {
		if rec.Confidence != domain.ConfidenceLow || rec.Actionable {
			t.Fatalf("snapshot evidence unexpectedly trusted: %+v", rec)
		}
	}

	cluster.NodeGroups = groups
	return AnalysisReport{Context: domain.AnalysisContext{ClusterName: "synthetic-cluster"},
		Workloads: []WorkloadAnalysis{workload}, Attribution: &cost.AttributionReport{CostBasis: cost.CostBasisClusterPrice, Cluster: cluster}}
}
