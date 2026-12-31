package analysis

import (
	"encoding/json"
	"time"

	"cloud-efficiency-engine/internal/billing"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
)

type AnalysisReport struct {
	GeneratedAt time.Time `json:"generatedAt"`

	Context domain.AnalysisContext `json:"context"`

	// Namespace identifies a report based on only one namespace of workload
	// metrics. An empty value represents an unscoped report.
	Namespace string `json:"namespace,omitempty"`

	Summary AnalysisSummary `json:"summary"`

	NamespaceBreakdown []NamespaceCostBreakdown `json:"namespaceBreakdown"`

	TopRecommendations []domain.Recommendation `json:"topRecommendations"`

	Workloads []WorkloadAnalysis `json:"workloads"`

	Billing *billing.CostReport `json:"billing,omitempty"`

	Attribution *cost.AttributionReport `json:"attribution,omitempty"`
}

type AnalysisSummary struct {
	TotalWorkloads int `json:"totalWorkloads"`

	OptimizableWorkloads int `json:"optimizableWorkloads"`

	AdvisoryOnlyWorkloads int `json:"advisoryOnlyWorkloads"`

	InsufficientDataWorkloads int `json:"insufficientDataWorkloads"`

	CurrentMonthlyCostUSD float64 `json:"currentMonthlyCostUsd"`

	OptimizedMonthlyCostUSD float64 `json:"optimizedMonthlyCostUsd"`

	PotentialSavingsUSD float64 `json:"potentialSavingsUsd"`

	SavingsPercentage float64 `json:"savingsPercentage"`

	// ActualCloudCostUSD is the provider-reported total for Billing.Start to Billing.End.
	ActualCloudCostUSD float64 `json:"actualCloudCostUsd"`

	// MonthlyizedCloudCostUSD extrapolates the billing period to 730 hours.
	// It is omitted when billing is unavailable, and is not a new invoice amount.
	MonthlyizedCloudCostUSD *float64 `json:"monthlyizedCloudCostUsd,omitempty"`

	// CostVarianceUSD compares monthlyized billing with an unscoped monthly
	// workload model. Namespace-only reports with billing have no comparable
	// amount, so the variance is null rather than zero or a cross-scope delta.
	CostVarianceUSD *float64 `json:"costVarianceUsd"`
}

type WorkloadAnalysis struct {
	Workload domain.WorkloadMetrics `json:"workload"`

	Status string `json:"status"`

	History *domain.WorkloadHistory `json:"history,omitempty"`

	Recommendations []domain.Recommendation `json:"recommendations"`

	Cost *cost.CostEstimate `json:"cost,omitempty"`
}

const (
	WorkloadAnalysisStatusAnalyzed = "ANALYZED"

	WorkloadAnalysisStatusInsufficientData = "INSUFFICIENT_DATA"
)

// HasTrustedOptimization reports whether a workload has an optimization
// recommendation supported by medium- or high-confidence evidence. It does
// not imply an executable action or a nonzero price estimate.
func (workload WorkloadAnalysis) HasTrustedOptimization() bool {
	for _, recommendation := range workload.Recommendations {
		if recommendation.Confidence == domain.ConfidenceMedium || recommendation.Confidence == domain.ConfidenceHigh {
			return true
		}
	}
	return false
}

func (report AnalysisReport) MarshalJSON() ([]byte, error) {
	type alias AnalysisReport

	copy := alias(report)
	capacityAttribution := report.Attribution
	if report.Namespace != "" {
		// Capacity and billing may describe the entire cluster, but the
		// workload inventory does not. Preserve attribution for inspection
		// without treating omitted namespace demand as removable capacity.
		capacityAttribution = nil
		if report.Billing != nil {
			// Also suppress stale cross-scope values when reserializing a
			// previously generated report with known namespace scope.
			copy.Summary.CostVarianceUSD = nil
		}
	}
	copy.TopRecommendations = buildTopRecommendations(
		report.Workloads,
		report.Context.ClusterName,
		capacityAttribution,
	)

	return json.Marshal(copy)
}
