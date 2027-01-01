package capacity

import (
	"testing"

	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
)

func TestBuildNodeGroupRightsizingRecommendations_ShouldRecommendReduction(t *testing.T) {
	groups := []cost.NodeGroupCapacity{
		{
			Name:                  "general",
			CPUCapacityMillicores: 8000,
			MemoryCapacityBytes:   16 * 1024 * 1024 * 1024,
			NodeCount:             4,
			MonthlyCostUSD:        400,
		},
	}

	workloads := []NodeGroupWorkloadView{
		{
			GroupName: "general",
			Workloads: []WorkloadAnalysisView{
				{
					CurrentCPURequestMillicores: 1500,
					CurrentMemoryRequestBytes:   3 * 1024 * 1024 * 1024,
				},
			},
		},
	}

	result, err := BuildNodeGroupRightsizingRecommendations(groups, workloads)
	if err != nil {
		t.Fatal(err)
	}

	if len(result) != 1 {
		t.Fatalf("expected one recommendation, got %d", len(result))
	}

	recommendation := result[0]
	if recommendation.Rule != NodeGroupRightsizingRule {
		t.Fatalf("unexpected rule: %s", recommendation.Rule)
	}
	if recommendation.CurrentNodeCount != 4 || recommendation.SuggestedNodeCount != 1 {
		t.Fatalf("unexpected node counts: %d -> %d", recommendation.CurrentNodeCount, recommendation.SuggestedNodeCount)
	}
	if recommendation.MonthlySavingsUSD != 300 {
		t.Fatalf("expected monthly savings 300, got %.2f", recommendation.MonthlySavingsUSD)
	}
	if recommendation.AnnualizedSavingsUSD != 3600 {
		t.Fatalf("expected annualized savings 3600, got %.2f", recommendation.AnnualizedSavingsUSD)
	}
	if recommendation.Confidence != domain.ConfidenceMedium {
		t.Fatalf("expected medium confidence, got %s", recommendation.Confidence)
	}
	if recommendation.SafetyScore != 70 {
		t.Fatalf("expected safety score 70, got %d", recommendation.SafetyScore)
	}
	if recommendation.SavingsSource != domain.SavingsSourceEstimated {
		t.Fatalf("expected estimated savings source, got %s", recommendation.SavingsSource)
	}
	if !recommendation.Actionable {
		t.Fatal("expected recommendation to be actionable")
	}
}

func TestBuildNodeGroupRightsizingRecommendations_ShouldUseProviderHourlyPricing(t *testing.T) {
	groups := []cost.NodeGroupCapacity{
		{
			Name:                  "priced",
			CPUCapacityMillicores: 8000,
			MemoryCapacityBytes:   16 * 1024 * 1024 * 1024,
			NodeCount:             4,
			HourlyCostUSD:         0.10,
			PricingSource:         cost.PricingSourceProviderPriced,
		},
	}

	workloads := []NodeGroupWorkloadView{
		{
			GroupName: "priced",
			Workloads: []WorkloadAnalysisView{
				{
					CurrentCPURequestMillicores: 1500,
					CurrentMemoryRequestBytes:   3 * 1024 * 1024 * 1024,
				},
			},
		},
	}

	result, err := BuildNodeGroupRightsizingRecommendations(groups, workloads)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 {
		t.Fatalf("expected one recommendation, got %d", len(result))
	}

	recommendation := result[0]
	if recommendation.MonthlySavingsUSD != 219 || recommendation.AnnualizedSavingsUSD != 2628 {
		t.Fatalf("expected three nodes at USD 0.10/hour, got monthly %.2f and annual %.2f", recommendation.MonthlySavingsUSD, recommendation.AnnualizedSavingsUSD)
	}
	if recommendation.Confidence != domain.ConfidenceHigh {
		t.Fatalf("expected high confidence, got %s", recommendation.Confidence)
	}
	if recommendation.SafetyScore != 90 {
		t.Fatalf("expected safety score 90, got %d", recommendation.SafetyScore)
	}
	if recommendation.SavingsSource != domain.SavingsSourceProviderPriced {
		t.Fatalf("expected provider priced source, got %s", recommendation.SavingsSource)
	}
}

func TestBuildNodeGroupRightsizingRecommendations_ShouldIgnoreGroupsWithoutWorkloads(t *testing.T) {
	groups := []cost.NodeGroupCapacity{
		{
			Name:                  "general",
			CPUCapacityMillicores: 4000,
			MemoryCapacityBytes:   8 * 1024 * 1024 * 1024,
			NodeCount:             2,
			MonthlyCostUSD:        100,
		},
	}

	result, err := BuildNodeGroupRightsizingRecommendations(groups, nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(result) != 0 {
		t.Fatalf("expected no recommendations, got %d", len(result))
	}
}

func TestBuildNodeGroupRightsizingRecommendations_ShouldRejectInvalidCapacity(t *testing.T) {
	groups := []cost.NodeGroupCapacity{
		{
			Name:                  "broken",
			CPUCapacityMillicores: 0,
			MemoryCapacityBytes:   8 * 1024 * 1024 * 1024,
			NodeCount:             2,
			MonthlyCostUSD:        100,
		},
	}

	_, err := BuildNodeGroupRightsizingRecommendations(groups, nil)
	if err == nil {
		t.Fatal("expected validation error")
	}
}

func TestBuildNodeGroupRightsizingRecommendationsAggregatesSplitAssignments(t *testing.T) {
	groups := []cost.NodeGroupCapacity{
		{
			Name: "general", CPUCapacityMillicores: 8000,
			MemoryCapacityBytes: 16 * 1024 * 1024 * 1024,
			NodeCount:           4, MonthlyCostUSD: 400,
		},
	}
	// Three workloads occupying most of the group's capacity: none of the
	// three is sufficient evidence of idle nodes by itself.
	first := WorkloadAnalysisView{CurrentCPURequestMillicores: 2500, CurrentMemoryRequestBytes: 5 * 1024 * 1024 * 1024}
	second := WorkloadAnalysisView{CurrentCPURequestMillicores: 2500, CurrentMemoryRequestBytes: 5 * 1024 * 1024 * 1024}
	third := WorkloadAnalysisView{CurrentCPURequestMillicores: 500, CurrentMemoryRequestBytes: 1024 * 1024 * 1024}
	for _, tc := range []struct {
		name        string
		assignments []NodeGroupWorkloadView
	}{
		{"single assignment", []NodeGroupWorkloadView{{GroupName: "general", Workloads: []WorkloadAnalysisView{first, second, third}}}},
		{"split assignments", []NodeGroupWorkloadView{
			{GroupName: "general", Workloads: []WorkloadAnalysisView{first, second}},
			{GroupName: "general", Workloads: []WorkloadAnalysisView{third}},
		}},
		{"reversed split assignments", []NodeGroupWorkloadView{
			{GroupName: "general", Workloads: []WorkloadAnalysisView{third}},
			{GroupName: "general", Workloads: []WorkloadAnalysisView{first, second}},
		}},
		{"empty assignment", []NodeGroupWorkloadView{
			{GroupName: "general", Workloads: []WorkloadAnalysisView{first, second, third}},
			{GroupName: "general"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := BuildNodeGroupRightsizingRecommendations(groups, tc.assignments)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 0 {
				t.Fatalf("all four nodes are required with the safety margin: got %+v", got)
			}
		})
	}
}

func TestBuildNodeGroupRightsizingRecommendationsUsesCombinedDemand(t *testing.T) {
	groups := []cost.NodeGroupCapacity{{
		Name: "general", CPUCapacityMillicores: 8000,
		MemoryCapacityBytes: 16 * 1024 * 1024 * 1024,
		NodeCount:           4, MonthlyCostUSD: 400,
	}}
	assigned := []NodeGroupWorkloadView{
		{GroupName: "general", Workloads: []WorkloadAnalysisView{{
			CurrentCPURequestMillicores: 1000, CurrentMemoryRequestBytes: 2 * 1024 * 1024 * 1024,
		}}},
		{GroupName: "general", Workloads: []WorkloadAnalysisView{{
			CurrentCPURequestMillicores: 1000, CurrentMemoryRequestBytes: 2 * 1024 * 1024 * 1024,
		}}},
	}
	assigned = append(assigned, NodeGroupWorkloadView{GroupName: "general"})
	got, err := BuildNodeGroupRightsizingRecommendations(groups, assigned)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].SuggestedNodeCount != 2 || got[0].MonthlySavingsUSD != 200 {
		t.Fatalf("expected two nodes and $200/month potential savings: got %+v", got)
	}
}
