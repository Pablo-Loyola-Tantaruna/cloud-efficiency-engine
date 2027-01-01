package analysis

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"cloud-efficiency-engine/internal/analysis/optimizer"
	"cloud-efficiency-engine/internal/billing"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
	"cloud-efficiency-engine/internal/metrics"
	"cloud-efficiency-engine/internal/pricing"
	providerregistry "cloud-efficiency-engine/internal/providers"
)

type periodMetricsProvider struct{}

func (periodMetricsProvider) GetWorkloads(_ context.Context, namespace string) ([]domain.WorkloadMetrics, error) {
	return []domain.WorkloadMetrics{{Namespace: namespace, Name: "demo", Type: domain.WorkloadDeployment, Replicas: 1, CPURequestMillicores: 1000}}, nil
}

type periodPricingProvider struct{}

func (periodPricingProvider) GetPricing(context.Context) (pricing.ResourcePricing, error) {
	return pricing.ResourcePricing{CPUPerCoreHour: 1}, nil
}

func analyzeBillingPeriod(t *testing.T, namespace string, billingReport billing.CostReport) (*AnalysisReport, error) {
	t.Helper()
	registry := providerregistry.NewRegistry()
	registry.RegisterMetricsProvider(domain.CloudProviderAWS, func(domain.AnalysisContext) (metrics.Provider, metrics.HistoricalProvider, error) {
		return periodMetricsProvider{}, nil, nil
	})
	registry.RegisterPricingProvider(domain.CloudProviderAWS, func(domain.AnalysisContext) (pricing.Provider, error) {
		return periodPricingProvider{}, nil
	})
	registry.RegisterBillingProvider(domain.CloudProviderAWS, func(domain.AnalysisContext) (billing.Provider, error) {
		return &analysisBillingProviderMock{report: billingReport}, nil
	})
	engine := NewEngineWithRegistry(registry, nil, optimizer.DefaultOptimizationPolicy(), nil, cost.NewCalculator(730))
	return engine.Analyze(context.Background(), AnalysisOptions{
		Namespace: namespace,
		Start:     time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC),
		End:       time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC),
		Step:      5 * time.Minute,
		Context:   domain.AnalysisContext{Provider: domain.CloudProviderAWS},
	})
}

func TestBillingPeriodVarianceReconcilesMonthlyBasis(t *testing.T) {
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name         string
		hours        time.Duration
		total        float64
		wantMonthly  float64
		wantVariance float64
	}{
		{"day", 24, 24, 730, 0},
		{"week", 168, 168, 730, 0},
		{"30-day-month", 720, 720, 730, 0},
		{"31-day-month", 744, 744, 730, 0},
		{"reference-month", 730, 730, 730, 0},
		{"above-model", 24, 48, 1460, 730},
		{"below-model", 24, 12, 365, -365},
		{"zero-bill", 24, 0, 0, -730},
		{"fractional-run-rate", 168, 100, 434.52, -295.48},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := analyzeBillingPeriod(t, "", billing.CostReport{Provider: domain.CloudProviderAWS, Start: start, End: start.Add(tc.hours * time.Hour), Currency: "USD", TotalUSD: tc.total, Scope: billing.ScopeCluster})
			if err != nil {
				t.Fatal(err)
			}
			if report.Summary.CurrentMonthlyCostUSD != 730 || report.Summary.ActualCloudCostUSD != tc.total || report.Billing.TotalUSD != tc.total {
				t.Fatalf("monthly model or raw bill changed: %+v / %+v", report.Summary, report.Billing)
			}
			if report.Summary.CostVarianceUSD == nil || *report.Summary.CostVarianceUSD != tc.wantVariance {
				t.Errorf("variance = %v; want %v", report.Summary.CostVarianceUSD, tc.wantVariance)
			}
			raw, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			var decoded struct{ Summary map[string]interface{} }
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatal(err)
			}
			if monthly, ok := decoded.Summary["monthlyizedCloudCostUsd"]; !ok || monthly != tc.wantMonthly {
				t.Errorf("API monthlyizedCloudCostUsd = %v; want %v", monthly, tc.wantMonthly)
			}
			if variance, ok := decoded.Summary["costVarianceUsd"]; !ok || variance != tc.wantVariance {
				t.Errorf("API costVarianceUsd = %v; want %v", variance, tc.wantVariance)
			}
		})
	}
}

func TestBillingPeriodVarianceRejectsInvalidProviderPeriod(t *testing.T) {
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name       string
		start, end time.Time
		total      float64
		currency   string
	}{
		{"zero duration", start, start, 10, "USD"},
		{"reversed duration", start, start.Add(-time.Hour), 10, "USD"},
		{"missing start", time.Time{}, start, 10, "USD"},
		{"missing end", start, time.Time{}, 10, "USD"},
		{"NaN", start, start.Add(time.Hour), math.NaN(), "USD"},
		{"infinite", start, start.Add(time.Hour), math.Inf(1), "USD"},
		{"negative", start, start.Add(time.Hour), -1, "USD"},
		{"non-USD", start, start.Add(time.Hour), 0, "EUR"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, namespace := range []string{"", "demo"} {
				report, err := analyzeBillingPeriod(t, namespace, billing.CostReport{Provider: domain.CloudProviderAWS, Start: tc.start, End: tc.end, Currency: tc.currency, TotalUSD: tc.total})
				if err == nil || report != nil {
					t.Errorf("expected invalid billing evidence rejected in namespace %q; report=%+v err=%v", namespace, report, err)
				}
			}
		})
	}
}

func TestNamespaceBillingVarianceRemainsUnavailableAfterRoundTrip(t *testing.T) {
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	report, err := analyzeBillingPeriod(t, "demo", billing.CostReport{Provider: domain.CloudProviderAWS, Start: start, End: start.Add(24 * time.Hour), Currency: "USD", TotalUSD: 48, Scope: billing.ScopeCluster})
	if err != nil {
		t.Fatal(err)
	}
	if report.Summary.CostVarianceUSD != nil || report.Summary.MonthlyizedCloudCostUSD == nil || *report.Summary.MonthlyizedCloudCostUSD != 1460 {
		t.Fatalf("unexpected scoped summary: %+v", report.Summary)
	}
	// A stale scoped report from an older version must also be safe to render.
	stale := 730.0
	report.Summary.CostVarianceUSD = &stale
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var decoded AnalysisReport
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Namespace != "demo" || decoded.Summary.CostVarianceUSD != nil || decoded.Summary.MonthlyizedCloudCostUSD == nil ||
		*decoded.Summary.MonthlyizedCloudCostUSD != 1460 || decoded.Billing == nil || decoded.Billing.TotalUSD != 48 {
		t.Fatalf("unexpected round-tripped report: %+v", decoded)
	}
	if *report.Summary.CostVarianceUSD != stale {
		t.Fatal("marshaling mutated the original report")
	}
}
