package rules

import (
	"fmt"
	"math"

	"cloud-efficiency-engine/internal/domain"
)

const defaultMemoryThreshold = 0.40

type MemoryOverprovisioningRule struct {
	Threshold float64
}

func NewMemoryOverprovisioningRule() MemoryOverprovisioningRule {
	return MemoryOverprovisioningRule{
		Threshold: defaultMemoryThreshold,
	}
}

func (r MemoryOverprovisioningRule) Evaluate(
	workload domain.WorkloadMetrics,
) *domain.Recommendation {

	// A zero snapshot can also mean the metric was not collected.
	if workload.MemoryRequestBytes <= 0 || workload.MemoryUsageBytes <= 0 {
		return nil
	}

	utilization := float64(workload.MemoryUsageBytes) /
		float64(workload.MemoryRequestBytes)

	if utilization >= r.Threshold {
		return nil
	}

	suggestedRequest := int64(
		math.Ceil(
			float64(workload.MemoryUsageBytes) / r.Threshold,
		),
	)

	return &domain.Recommendation{
		Rule: "MEMORY_OVERPROVISIONING",
		Workload: fmt.Sprintf(
			"%s/%s",
			workload.Namespace,
			workload.Name,
		),
		Description: fmt.Sprintf(
			"Memory utilization is %.1f%% of the requested memory. "+
				"Single-observation advisory; validate with historical usage before changing requests.",
			utilization*100,
		),
		Severity:                    domain.SeverityWarning,
		Confidence:                  domain.ConfidenceLow,
		ResourceMetricsAreTotals:    workload.ResourceMetricsAreTotals,
		CurrentMemoryRequestBytes:   workload.MemoryRequestBytes,
		SuggestedMemoryRequestBytes: suggestedRequest,
	}
}
