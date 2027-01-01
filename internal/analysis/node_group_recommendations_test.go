package analysis

import (
	"encoding/json"
	"testing"

	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
)

func TestBuildTopRecommendations_ShouldIncludeNodeGroupRightsizing(t *testing.T) {
	workloads := []WorkloadAnalysis{
		{
			Workload: domain.WorkloadMetrics{
				Namespace:                "payments",
				Name:                     "api",
				ResourceMetricsAreTotals: true,
				CPURequestMillicores:     500,
				MemoryRequestBytes:       1024 * 1024 * 1024,
				NodeGroup:                "general",
			},
			Recommendations: nil,
		},
	}

	attribution := &cost.AttributionReport{CostBasis: cost.CostBasisClusterPrice,
		Cluster: cost.ClusterCapacity{
			NodeCount:             4,
			CPUCapacityMillicores: 8000,
			MemoryCapacityBytes:   16 * 1024 * 1024 * 1024,
			MonthlyCostUSD:        400,
			NodeGroups: []cost.NodeGroupCapacity{
				{
					Name:                  "general",
					NodeCount:             4,
					CPUCapacityMillicores: 8000,
					MemoryCapacityBytes:   16 * 1024 * 1024 * 1024,
				},
			},
		},
	}

	result := buildTopRecommendations(workloads, "gke-prod", attribution)
	if len(result) != 1 {
		t.Fatalf("expected one recommendation, got %d", len(result))
	}

	if result[0].Rule != "NODE_GROUP_RIGHTSIZING" {
		t.Fatalf("expected node group rule, got %q", result[0].Rule)
	}
	if result[0].Workload != "general" {
		t.Fatalf("expected node group general, got %q", result[0].Workload)
	}
	if result[0].SuggestedNodeCount >= result[0].CurrentNodeCount {
		t.Fatalf("expected a node reduction, got %d -> %d", result[0].CurrentNodeCount, result[0].SuggestedNodeCount)
	}
}

func TestBuildTopRecommendations_ShouldIgnoreAmbiguousNodeGroupPlacement(t *testing.T) {
	workloads := []WorkloadAnalysis{
		{
			Workload: domain.WorkloadMetrics{
				CPURequestMillicores: 500,
				MemoryRequestBytes:   1024 * 1024 * 1024,
				NodeGroup:            "",
			},
		},
	}

	attribution := &cost.AttributionReport{CostBasis: cost.CostBasisClusterPrice,
		Cluster: cost.ClusterCapacity{
			NodeCount:             4,
			CPUCapacityMillicores: 8000,
			MemoryCapacityBytes:   16 * 1024 * 1024 * 1024,
			MonthlyCostUSD:        400,
			NodeGroups: []cost.NodeGroupCapacity{
				{
					Name:                  "general-a",
					NodeCount:             4,
					CPUCapacityMillicores: 8000,
					MemoryCapacityBytes:   16 * 1024 * 1024 * 1024,
				},
			},
		},
	}

	result := buildTopRecommendations(workloads, "cluster", attribution)
	for _, recommendation := range result {
		if recommendation.Rule == "NODE_GROUP_RIGHTSIZING" {
			t.Fatal("did not expect node group recommendation without placement")
		}
	}
}

func TestAnalysisReportDoesNotDiscardWorkloadsInSameNodeGroup(t *testing.T) {
	workloads := []WorkloadAnalysis{
		{Workload: domain.WorkloadMetrics{
			Namespace: "payments", Name: "api", NodeGroup: "general", Replicas: 1,
			CPURequestMillicores: 2500, MemoryRequestBytes: 5 * 1024 * 1024 * 1024,
		}},
		{Workload: domain.WorkloadMetrics{
			Namespace: "orders", Name: "consumer", NodeGroup: "general", Replicas: 1,
			CPURequestMillicores: 2500, MemoryRequestBytes: 5 * 1024 * 1024 * 1024,
		}},
		{Workload: domain.WorkloadMetrics{
			Namespace: "shared", Name: "proxy", NodeGroup: "general", Replicas: 1,
			CPURequestMillicores: 500, MemoryRequestBytes: 1024 * 1024 * 1024,
		}},
	}
	attribution := &cost.AttributionReport{CostBasis: cost.CostBasisClusterPrice,
		Cluster: cost.ClusterCapacity{
			NodeCount: 4, CPUCapacityMillicores: 8000,
			MemoryCapacityBytes: 16 * 1024 * 1024 * 1024,
			MonthlyCostUSD:      400,
			NodeGroups: []cost.NodeGroupCapacity{{
				Name: "general", NodeCount: 4, CPUCapacityMillicores: 8000,
				MemoryCapacityBytes: 16 * 1024 * 1024 * 1024,
			}},
		},
	}
	payload, err := json.Marshal(AnalysisReport{
		Context:   domain.AnalysisContext{ClusterName: "cluster"},
		Workloads: workloads, Attribution: attribution,
	})
	if err != nil {
		t.Fatal(err)
	}
	var report AnalysisReport
	if err := json.Unmarshal(payload, &report); err != nil {
		t.Fatal(err)
	}
	for _, recommendation := range report.TopRecommendations {
		if recommendation.Rule == "NODE_GROUP_RIGHTSIZING" {
			t.Fatalf("must not recommend reducing a node group requiring all four nodes: %+v", recommendation)
		}
	}
}

func TestAnalysisReportPreservesDirectNodeGroupPrices(t *testing.T) {
	const gib = 1024 * 1024 * 1024
	cases := []struct {
		name            string
		monthly, hourly float64
		source          cost.PricingSource
		want            float64
		confidence      domain.Confidence
		savingsSource   domain.SavingsSource
	}{
		{"hourly provider price", 0, .10, cost.PricingSourceProviderPriced, 219, domain.ConfidenceHigh, domain.SavingsSourceProviderPriced},
		{"hourly with unspecified source", 0, .10, "", 219, domain.ConfidenceHigh, domain.SavingsSourceProviderPriced},
		{"monthly takes precedence", 320, .10, cost.PricingSourceProviderPriced, 240, domain.ConfidenceHigh, domain.SavingsSourceProviderPriced},
		{"proportional cluster estimate", 0, 0, "", 300, domain.ConfidenceMedium, domain.SavingsSourceEstimated},
		{"estimate must not retain actual marker", 0, 0, cost.PricingSourceActual, 300, domain.ConfidenceMedium, domain.SavingsSourceEstimated},
		{"estimate must not retain provider marker", 0, 0, cost.PricingSourceProviderPriced, 300, domain.ConfidenceMedium, domain.SavingsSourceEstimated},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			group := cost.NodeGroupCapacity{Name: "general", NodeCount: 4, CPUCapacityMillicores: 8000, MemoryCapacityBytes: 16 * gib, MonthlyCostUSD: tc.monthly, HourlyCostUSD: tc.hourly, PricingSource: tc.source}
			source := AnalysisReport{Context: domain.AnalysisContext{ClusterName: "cluster"}, Workloads: []WorkloadAnalysis{{Workload: domain.WorkloadMetrics{Namespace: "demo", Name: "api", NodeGroup: group.Name, ResourceMetricsAreTotals: true, CPURequestMillicores: 1500, MemoryRequestBytes: 3 * gib}}}, Attribution: &cost.AttributionReport{CostBasis: cost.CostBasisClusterPrice, Cluster: cost.ClusterCapacity{NodeCount: 4, CPUCapacityMillicores: 8000, MemoryCapacityBytes: 16 * gib, MonthlyCostUSD: 400, NodeGroups: []cost.NodeGroupCapacity{group}}}}
			payload, err := json.Marshal(source)
			if err != nil {
				t.Fatal(err)
			}
			var report AnalysisReport
			if err := json.Unmarshal(payload, &report); err != nil {
				t.Fatal(err)
			}
			if len(report.TopRecommendations) != 1 {
				t.Fatalf("expected one node group recommendation, got %+v", report.TopRecommendations)
			}
			got := report.TopRecommendations[0]
			if got.Rule != "NODE_GROUP_RIGHTSIZING" || got.CurrentNodeCount != 4 || got.SuggestedNodeCount != 1 || got.MonthlySavingsUSD != tc.want || got.AnnualizedSavingsUSD != tc.want*12 || got.Confidence != tc.confidence || got.SavingsSource != tc.savingsSource || !got.Actionable {
				t.Fatalf("unexpected group savings: %+v", got)
			}
			if report.Attribution == nil || len(report.Attribution.Cluster.NodeGroups) != 1 || report.Attribution.Cluster.NodeGroups[0] != group || source.Attribution.Cluster.NodeGroups[0] != group {
				t.Fatal("capacity pricing evidence must remain unmodified")
			}
		})
	}
}
