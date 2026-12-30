package rules

import (
	"testing"

	"cloud-efficiency-engine/internal/domain"
)

func TestCPUOverprovisioningRule_WhenCPUUtilizationIsBelowThreshold_ShouldRecommendOptimization(t *testing.T) {
	// Arrange
	rule := NewCPUOverprovisioningRule()

	workload := domain.WorkloadMetrics{
		Namespace:            "payments",
		Name:                 "payments-api",
		Replicas:             3,
		CPURequestMillicores: 1000,
		CPUUsageMillicores:   180,
		MemoryRequestBytes:   2 * 1024 * 1024 * 1024,
		MemoryUsageBytes:     640 * 1024 * 1024,
	}

	// Act
	result := rule.Evaluate(workload)

	// Assert
	if result == nil {
		t.Fatal("expected a recommendation, got nil")
	}

	if result.Rule != "CPU_OVERPROVISIONING" {
		t.Errorf(
			"expected rule CPU_OVERPROVISIONING, got %s",
			result.Rule,
		)
	}

	if result.Severity != domain.SeverityWarning {
		t.Errorf(
			"expected severity %s, got %s",
			domain.SeverityWarning,
			result.Severity,
		)
	}

	if result.Confidence != domain.ConfidenceHigh {
		t.Errorf(
			"expected confidence %s, got %s",
			domain.ConfidenceHigh,
			result.Confidence,
		)
	}
}

func TestCPUOverprovisioningRule_WhenCPUUtilizationIsAboveThreshold_ShouldNotRecommendOptimization(t *testing.T) {
	// Arrange
	rule := NewCPUOverprovisioningRule()

	workload := domain.WorkloadMetrics{
		Namespace:            "orders",
		Name:                 "orders-api",
		Replicas:             2,
		CPURequestMillicores: 500,
		CPUUsageMillicores:   350,
	}

	// Act
	result := rule.Evaluate(workload)

	// Assert
	if result != nil {
		t.Fatalf(
			"expected no recommendation, got %+v",
			result,
		)
	}
}

func TestOverprovisioningRulesPreserveResourceScope(t *testing.T) {
	for _, aggregate := range []bool{false, true} {
		workload := domain.WorkloadMetrics{Namespace: "payments", Name: "api",
			ResourceMetricsAreTotals: aggregate, CPURequestMillicores: 1000, CPUUsageMillicores: 100,
			MemoryRequestBytes: 2147483648, MemoryUsageBytes: 536870912,
		}
		for _, recommendation := range []*domain.Recommendation{
			NewCPUOverprovisioningRule().Evaluate(workload),
			NewMemoryOverprovisioningRule().Evaluate(workload),
		} {
			if recommendation == nil || recommendation.ResourceMetricsAreTotals != aggregate {
				t.Errorf("scope %t was not preserved: %+v", aggregate, recommendation)
			}
		}
	}
}
