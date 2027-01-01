package analysis

import (
	"context"
	"testing"
	"time"

	"cloud-efficiency-engine/internal/billing"
	"cloud-efficiency-engine/internal/domain"
)

type analysisBillingProviderMock struct {
	report billing.CostReport
}

func (
	p *analysisBillingProviderMock,
) GetCost(
	ctx context.Context,
	query billing.CostQuery,
) (
	billing.CostReport,
	error,
) {

	return p.report, nil
}

func TestEngineCalculateBillingSummary(
	t *testing.T,
) {

	engine :=
		&Engine{}

	report :=
		&AnalysisReport{
			Summary: AnalysisSummary{
				CurrentMonthlyCostUSD: 1000,
			},

			Billing: &billing.CostReport{Scope: billing.ScopeCluster,
				Provider: domain.CloudProviderAWS,

				Start: time.Date(
					2026,
					8,
					1,
					0,
					0,
					0,
					0,
					time.UTC,
				),

				End: time.Date(
					2026,
					8,
					31,
					0,
					0,
					0,
					0,
					time.UTC,
				),

				Currency: "USD",

				TotalUSD: 1250,
			},
		}

	if err := engine.calculateBillingSummary(report); err != nil {
		t.Fatal(err)
	}

	if report.Summary.ActualCloudCostUSD !=
		1250 {

		t.Fatalf(
			"expected actual cost 1250, got %f",
			report.Summary.ActualCloudCostUSD,
		)
	}

	if report.Summary.CostVarianceUSD == nil || *report.Summary.CostVarianceUSD != 267.36 {

		t.Fatalf(
			"expected monthly variance 267.36, got %v",
			report.Summary.CostVarianceUSD,
		)
	}
}
