package analysis

import (
	"testing"

	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
)

func TestBuildNamespaceCostBreakdown_ShouldAggregateWorkloads(
	t *testing.T,
) {

	// Arrange

	workloads :=
		[]WorkloadAnalysis{
			{
				Workload: domain.WorkloadMetrics{
					Namespace: "payments",
					Name:      "payments-api",
				},

				Recommendations: []domain.Recommendation{
					{
						Rule: "cpu-overprovisioning", Confidence: domain.ConfidenceMedium,
					},
				},

				Cost: &cost.CostEstimate{
					CurrentMonthlyCostUSD:   1000,
					OptimizedMonthlyCostUSD: 700,
					PotentialSavingsUSD:     300,
				},
			},
			{
				Workload: domain.WorkloadMetrics{
					Namespace: "payments",
					Name:      "payments-worker",
				},

				Cost: &cost.CostEstimate{
					CurrentMonthlyCostUSD:   500,
					OptimizedMonthlyCostUSD: 450,
					PotentialSavingsUSD:     50,
				},
			},
			{
				Workload: domain.WorkloadMetrics{
					Namespace: "orders",
					Name:      "orders-api",
				},

				Recommendations: []domain.Recommendation{
					{
						Rule: "memory-overprovisioning", Confidence: domain.ConfidenceHigh,
					},
				},

				Cost: &cost.CostEstimate{
					CurrentMonthlyCostUSD:   800,
					OptimizedMonthlyCostUSD: 600,
					PotentialSavingsUSD:     200,
				},
			},
		}

	// Act

	result :=
		buildNamespaceCostBreakdown(
			workloads,
		)

	// Assert

	if len(result) != 2 {

		t.Fatalf(
			"expected 2 namespaces, got %d",
			len(result),
		)
	}

	if result[0].Namespace !=
		"payments" {

		t.Fatalf(
			"expected payments as first namespace, got %s",
			result[0].Namespace,
		)
	}

	if result[0].WorkloadCount != 2 {

		t.Fatalf(
			"expected 2 payments workloads, got %d",
			result[0].WorkloadCount,
		)
	}

	if result[0].OptimizableWorkloads != 1 {

		t.Fatalf(
			"expected 1 optimizable payments workload, got %d",
			result[0].OptimizableWorkloads,
		)
	}

	if result[0].CurrentMonthlyCostUSD !=
		1500 {

		t.Fatalf(
			"expected payments current cost 1500, got %.2f",
			result[0].CurrentMonthlyCostUSD,
		)
	}

	if result[0].OptimizedMonthlyCostUSD !=
		1150 {

		t.Fatalf(
			"expected payments optimized cost 1150, got %.2f",
			result[0].OptimizedMonthlyCostUSD,
		)
	}

	if result[0].PotentialSavingsUSD !=
		350 {

		t.Fatalf(
			"expected payments savings 350, got %.2f",
			result[0].PotentialSavingsUSD,
		)
	}

	expectedSavingsPercentage :=
		23.33

	if result[0].SavingsPercentage !=
		expectedSavingsPercentage {

		t.Fatalf(
			"expected payments savings percentage %.2f, got %.2f",
			expectedSavingsPercentage,
			result[0].SavingsPercentage,
		)
	}
}

func TestBuildNamespaceCostBreakdown_ShouldSortByPotentialSavings(
	t *testing.T,
) {

	// Arrange

	workloads :=
		[]WorkloadAnalysis{
			{
				Workload: domain.WorkloadMetrics{
					Namespace: "small",
					Name:      "small-api",
				},

				Cost: &cost.CostEstimate{
					CurrentMonthlyCostUSD: 100,
					PotentialSavingsUSD:   10,
				},
			},
			{
				Workload: domain.WorkloadMetrics{
					Namespace: "large",
					Name:      "large-api",
				},

				Cost: &cost.CostEstimate{
					CurrentMonthlyCostUSD: 2000,
					PotentialSavingsUSD:   500,
				},
			},
			{
				Workload: domain.WorkloadMetrics{
					Namespace: "medium",
					Name:      "medium-api",
				},

				Cost: &cost.CostEstimate{
					CurrentMonthlyCostUSD: 1000,
					PotentialSavingsUSD:   100,
				},
			},
		}

	// Act

	result :=
		buildNamespaceCostBreakdown(
			workloads,
		)

	// Assert

	expectedOrder :=
		[]string{
			"large",
			"medium",
			"small",
		}

	for index, expected := range expectedOrder {

		if result[index].Namespace !=
			expected {

			t.Fatalf(
				"expected namespace %s at position %d, got %s",
				expected,
				index,
				result[index].Namespace,
			)
		}
	}
}

func TestBuildNamespaceCostBreakdown_ShouldHandleUnknownNamespace(
	t *testing.T,
) {

	// Arrange

	workloads :=
		[]WorkloadAnalysis{
			{
				Workload: domain.WorkloadMetrics{
					Name: "unknown-api",
				},

				Cost: &cost.CostEstimate{
					CurrentMonthlyCostUSD: 100,
					PotentialSavingsUSD:   20,
				},
			},
		}

	// Act

	result :=
		buildNamespaceCostBreakdown(
			workloads,
		)

	// Assert

	if len(result) != 1 {

		t.Fatalf(
			"expected 1 namespace, got %d",
			len(result),
		)
	}

	if result[0].Namespace !=
		"unknown" {

		t.Fatalf(
			"expected unknown namespace, got %s",
			result[0].Namespace,
		)
	}
}

func TestEvidenceCountsPartitionRecommendationsByConfidence(t *testing.T) {
	workloads := []WorkloadAnalysis{
		{Workload: domain.WorkloadMetrics{Namespace: "payments", Name: "trusted"}, Status: WorkloadAnalysisStatusAnalyzed, Recommendations: []domain.Recommendation{{Confidence: domain.ConfidenceHigh}, {Confidence: domain.ConfidenceLow}}},
		{Workload: domain.WorkloadMetrics{Namespace: "payments", Name: "advisory"}, Status: WorkloadAnalysisStatusInsufficientData, Recommendations: []domain.Recommendation{{Confidence: domain.ConfidenceLow}}},
		{Workload: domain.WorkloadMetrics{Namespace: "payments", Name: "unknown"}, Status: WorkloadAnalysisStatusAnalyzed, Recommendations: []domain.Recommendation{{Confidence: ""}}},
		{Workload: domain.WorkloadMetrics{Namespace: "orders", Name: "no-evidence"}, Status: WorkloadAnalysisStatusInsufficientData},
		{Workload: domain.WorkloadMetrics{Namespace: "orders", Name: "no-reduction"}, Status: WorkloadAnalysisStatusAnalyzed},
	}
	report := &AnalysisReport{Workloads: workloads}
	(&Engine{}).calculateSummary(report)
	report.NamespaceBreakdown = buildNamespaceCostBreakdown(workloads)
	if report.Summary.TotalWorkloads != 5 || report.Summary.OptimizableWorkloads != 1 || report.Summary.AdvisoryOnlyWorkloads != 2 || report.Summary.InsufficientDataWorkloads != 2 {
		t.Fatalf("unexpected summary: %+v", report.Summary)
	}
	byNamespace := map[string]NamespaceCostBreakdown{}
	for _, group := range report.NamespaceBreakdown {
		byNamespace[group.Namespace] = group
	}
	payments := byNamespace["payments"]
	if payments.WorkloadCount != 3 || payments.OptimizableWorkloads != 1 || payments.AdvisoryOnlyWorkloads != 2 || payments.InsufficientDataWorkloads != 1 {
		t.Errorf("unexpected payments breakdown: %+v", payments)
	}
	orders := byNamespace["orders"]
	if orders.WorkloadCount != 2 || orders.OptimizableWorkloads != 0 || orders.AdvisoryOnlyWorkloads != 0 || orders.InsufficientDataWorkloads != 1 {
		t.Errorf("unexpected orders breakdown: %+v", orders)
	}
}
