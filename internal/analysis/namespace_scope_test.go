package analysis

import (
	"encoding/json"
	"testing"

	"cloud-efficiency-engine/internal/analysis/capacity"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
)

func TestUnscopedReportRetainsCapacityRecommendations(t *testing.T) {
	const gib = 1024 * 1024 * 1024
	workloads := []WorkloadAnalysis{
		{Workload: domain.WorkloadMetrics{Namespace: "first", Name: "api", NodeGroup: "general", Replicas: 1, CPURequestMillicores: 500, MemoryRequestBytes: gib}},
		{Workload: domain.WorkloadMetrics{Namespace: "second", Name: "worker", NodeGroup: "general", Replicas: 1, CPURequestMillicores: 500, MemoryRequestBytes: gib}},
	}
	for _, tc := range []struct {
		rule   string
		groups []cost.NodeGroupCapacity
	}{
		{rule: capacity.ClusterRightsizingRule},
		{rule: capacity.NodeGroupRightsizingRule, groups: []cost.NodeGroupCapacity{{
			Name: "general", NodeCount: 4, CPUCapacityMillicores: 8000, MemoryCapacityBytes: 16 * gib,
		}}},
	} {
		t.Run(tc.rule, func(t *testing.T) {
			payload, err := json.Marshal(AnalysisReport{
				Context:   domain.AnalysisContext{ClusterName: "cluster"},
				Workloads: workloads,
				Attribution: &cost.AttributionReport{CostBasis: cost.CostBasisClusterPrice, Cluster: cost.ClusterCapacity{
					NodeCount: 4, CPUCapacityMillicores: 8000, MemoryCapacityBytes: 16 * gib, MonthlyCostUSD: 400, NodeGroups: tc.groups,
				}},
			})
			if err != nil {
				t.Fatal(err)
			}
			var report AnalysisReport
			if err := json.Unmarshal(payload, &report); err != nil {
				t.Fatal(err)
			}
			if report.Namespace != "" || len(report.TopRecommendations) != 1 {
				t.Fatalf("unexpected unscoped report: %+v", report)
			}
			rec := report.TopRecommendations[0]
			if rec.Rule != tc.rule || rec.CurrentNodeCount != 4 || rec.SuggestedNodeCount != 1 || rec.MonthlySavingsUSD != 300 || !rec.Actionable {
				t.Fatalf("existing full-inventory recommendation changed: %+v", rec)
			}
		})
	}
}
