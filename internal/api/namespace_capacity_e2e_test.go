package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cloud-efficiency-engine/internal/analysis"
	"cloud-efficiency-engine/internal/analysis/capacity"
	"cloud-efficiency-engine/internal/analysis/optimizer"
	"cloud-efficiency-engine/internal/billing"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
	"cloud-efficiency-engine/internal/metrics"
	"cloud-efficiency-engine/internal/metrics/providers"
	"cloud-efficiency-engine/internal/pricing"
	providerregistry "cloud-efficiency-engine/internal/providers"
)

type namespacedCapacityFixture struct {
	groups []cost.NodeGroupCapacity
}

func (p namespacedCapacityFixture) GetCapacity(context.Context, domain.AnalysisContext) (cost.ClusterCapacity, error) {
	return cost.ClusterCapacity{
		NodeCount: 4, CPUCapacityMillicores: 8000, MemoryCapacityBytes: 16 * 1024 * 1024 * 1024,
		NodeGroups: p.groups,
	}, nil
}

func TestAPIAnalyzeDoesNotRightSizeClusterFromOneNamespace(t *testing.T) {
	for _, tc := range []struct {
		name   string
		groups []cost.NodeGroupCapacity
	}{
		{name: "cluster"},
		{name: "node group", groups: []cost.NodeGroupCapacity{{
			Name: "general", NodeCount: 4, CPUCapacityMillicores: 8000, MemoryCapacityBytes: 16 * 1024 * 1024 * 1024,
		}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scope := domain.AnalysisContext{Provider: domain.CloudProviderAWS, Environment: "test", ClusterName: "test-cluster"}
			registry := providerregistry.NewRegistry()
			const gib = 1024 * 1024 * 1024
			workloads := []domain.WorkloadMetrics{
				{Namespace: "demo", Name: "api", NodeGroup: "general", Replicas: 1, CPURequestMillicores: 1000, MemoryRequestBytes: 2 * gib},
				// The same node group contains substantial demand outside the
				// requested namespace. The fixture metrics provider filters it
				// out, exactly as the real namespace-limited request does.
				{Namespace: "other", Name: "worker", NodeGroup: "general", Replicas: 1, CPURequestMillicores: 6500, MemoryRequestBytes: 13 * gib},
			}
			history := []domain.WorkloadHistory{{
				Namespace: "demo", Name: "api",
				CPUUsageMillicores: buildAPIHistory(time.Now().UTC(), 100, false),
				MemoryUsageBytes:   buildAPIHistory(time.Now().UTC(), gib/4, true),
			}}
			registry.RegisterMetricsProvider(scope.Provider, func(domain.AnalysisContext) (metrics.Provider, metrics.HistoricalProvider, error) {
				return providers.NewMockProvider(workloads), providers.NewMockHistoricalProvider(history), nil
			})
			registry.RegisterPricingProvider(scope.Provider, func(domain.AnalysisContext) (pricing.Provider, error) {
				return pricing.NewStaticProvider(pricing.ResourcePricing{CPUPerCoreHour: .04, MemoryPerGBHour: .005}), nil
			})
			registry.RegisterBillingProvider(scope.Provider, func(domain.AnalysisContext) (billing.Provider, error) { return periodBillingMock{}, nil })
			registry.RegisterCapacityProvider(scope.Provider, func(domain.AnalysisContext) (capacity.Provider, error) {
				return namespacedCapacityFixture{groups: tc.groups}, nil
			})
			engine := analysis.NewEngineWithRegistry(registry, nil, optimizer.DefaultOptimizationPolicy(), nil, cost.NewCalculator(730))
			report := postDemoNamespaceAnalysis(t, engine, scope)
			if report.Namespace != "demo" {
				t.Fatalf("missing report namespace: %q", report.Namespace)
			}
			if len(report.Workloads) != 1 || report.Workloads[0].Workload.Namespace != "demo" {
				t.Fatalf("expected one scoped workload, got %+v", report.Workloads)
			}
			if report.Attribution == nil || report.Attribution.Cluster.NodeCount != 4 || report.Attribution.Cluster.MonthlyCostUSD != 730 {
				t.Fatalf("missing capacity and billing attribution: %+v", report.Attribution)
			}
			if report.Billing == nil || report.Billing.TotalUSD != 24 || report.Summary.ActualCloudCostUSD != 24 {
				t.Fatalf("provider billing must remain unchanged: %+v", report.Billing)
			}
			if report.Summary.PotentialSavingsUSD <= 0 || len(report.TopRecommendations) == 0 {
				t.Fatalf("must preserve genuine scoped workload recommendations: %+v", report)
			}
			// A report read back from JSON and rendered again must not silently
			// lose its scope and regenerate capacity recommendations.
			payload, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			var roundTrip analysis.AnalysisReport
			if err := json.Unmarshal(payload, &roundTrip); err != nil {
				t.Fatal(err)
			}
			if roundTrip.Namespace != report.Namespace || roundTrip.Attribution == nil {
				t.Fatalf("report round trip lost scope or attribution: %+v", roundTrip)
			}
			for _, rec := range append(report.TopRecommendations, roundTrip.TopRecommendations...) {
				if rec.Rule == capacity.ClusterRightsizingRule || rec.Rule == capacity.NodeGroupRightsizingRule {
					t.Errorf("partial namespace must not produce cluster-wide node reduction: %s %d -> %d (monthly $%.2f)", rec.Rule, rec.CurrentNodeCount, rec.SuggestedNodeCount, rec.MonthlySavingsUSD)
				}
			}
		})
	}
}

func TestAPIAnalyzeRejectsAttributionOutsideObservedCapacity(t *testing.T) {
	t.Run("CPU", func(t *testing.T) {
		testAPICapacityMismatch(t, 5000, "CPU")
	})
	t.Run("memory", func(t *testing.T) {
		testAPICapacityMismatch(t, 1000, "memory")
	})
}

func testAPICapacityMismatch(t *testing.T, cpu int64, resource string) {
	t.Helper()
	scope := domain.AnalysisContext{Provider: domain.CloudProviderAWS, Environment: "test", ClusterName: "synthetic-cluster"}
	registry := providerregistry.NewRegistry()
	const gib = 1024 * 1024 * 1024
	workloads := []domain.WorkloadMetrics{{Namespace: "demo", Name: "api", Replicas: 1, CPURequestMillicores: cpu, MemoryRequestBytes: 10 * gib}, {Namespace: "demo", Name: "worker", Replicas: 1, CPURequestMillicores: cpu, MemoryRequestBytes: 10 * gib}}
	registry.RegisterMetricsProvider(scope.Provider, func(domain.AnalysisContext) (metrics.Provider, metrics.HistoricalProvider, error) {
		return providers.NewMockProvider(workloads), nil, nil
	})
	registry.RegisterPricingProvider(scope.Provider, func(domain.AnalysisContext) (pricing.Provider, error) {
		return pricing.NewStaticProvider(pricing.ResourcePricing{CPUPerCoreHour: .04, MemoryPerGBHour: .005}), nil
	})
	registry.RegisterBillingProvider(scope.Provider, func(domain.AnalysisContext) (billing.Provider, error) { return periodBillingMock{}, nil })
	registry.RegisterCapacityProvider(scope.Provider, func(domain.AnalysisContext) (capacity.Provider, error) { return namespacedCapacityFixture{}, nil })
	engine := analysis.NewEngineWithRegistry(registry, nil, optimizer.DefaultOptimizationPolicy(), nil, cost.NewCalculator(730))
	t.Run("engine", func(t *testing.T) {
		assertEngineCapacityMismatch(t, engine, scope, resource)
	})
	t.Run("HTTP", func(t *testing.T) {
		router := NewRouter(NewHandlerWithContext(engine, nil, scope), NewLogger(), NewHTTPMetrics(), NewAnalysisMetrics())
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/analyze", strings.NewReader(`{"namespace":"demo"}`)))
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("expected HTTP 500, got %d", w.Code)
		}
		var response ErrorResponse
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Code != ErrCodeAnalysisFailed {
			t.Fatalf("expected analysis error, got %s / %v", w.Body.String(), err)
		}
		want := "observed " + resource + " requests exceed cluster capacity; check pending or rollout workloads and capacity inventory before retrying"
		if response.Message != want {
			t.Errorf("expected safe diagnostic %q, got %q", want, response.Message)
		}
		if strings.Contains(w.Body.String(), `"attribution"`) || strings.Contains(w.Body.String(), `"topRecommendations"`) {
			t.Fatalf("partial report exposed: %s", w.Body.String())
		}
	})
}

func assertEngineCapacityMismatch(t *testing.T, engine AnalysisService, scope domain.AnalysisContext, resource string) {
	t.Helper()
	end := time.Now().UTC()
	report, err := engine.Analyze(context.Background(), analysis.AnalysisOptions{Namespace: "demo", Context: scope, Start: end.Add(-24 * time.Hour), End: end, Step: 5 * time.Minute})
	if err == nil || !strings.Contains(err.Error(), resource+" requests exceed cluster capacity") || report != nil {
		if report != nil && report.Attribution != nil {
			t.Errorf("unexpected allocated amount: %f of %f", report.Attribution.AllocatedCostUSD, report.Attribution.Cluster.MonthlyCostUSD)
		}
		t.Fatalf("expected explicit attribution error without partial report; got error %v", err)
	}
}

type accountPeriodBillingMock struct{}

func (accountPeriodBillingMock) GetCost(ctx context.Context, query billing.CostQuery) (billing.CostReport, error) {
	report, err := (periodBillingMock{}).GetCost(ctx, query)
	report.Scope = billing.ScopeAccount
	return report, err
}

func TestAPIAnalyzeDoesNotAllocateAccountBillToNamespace(t *testing.T) {
	const gib = 1024 * 1024 * 1024
	scope := domain.AnalysisContext{Provider: domain.CloudProviderAWS, Environment: "test", ClusterName: "synthetic-cluster"}
	registry := providerregistry.NewRegistry()
	registry.RegisterMetricsProvider(scope.Provider, func(domain.AnalysisContext) (metrics.Provider, metrics.HistoricalProvider, error) {
		workloads := []domain.WorkloadMetrics{{Namespace: "demo", Name: "api", Replicas: 1, CPURequestMillicores: 2000, MemoryRequestBytes: 4 * gib}}
		return providers.NewMockProvider(workloads), nil, nil
	})
	registry.RegisterPricingProvider(scope.Provider, func(domain.AnalysisContext) (pricing.Provider, error) {
		return pricing.NewStaticProvider(pricing.ResourcePricing{CPUPerCoreHour: .04, MemoryPerGBHour: .005}), nil
	})
	registry.RegisterBillingProvider(scope.Provider, func(domain.AnalysisContext) (billing.Provider, error) { return accountPeriodBillingMock{}, nil })
	registry.RegisterCapacityProvider(scope.Provider, func(domain.AnalysisContext) (capacity.Provider, error) { return namespacedCapacityFixture{}, nil })
	engine := analysis.NewEngineWithRegistry(registry, nil, optimizer.DefaultOptimizationPolicy(), nil, cost.NewCalculator(730))
	report := postDemoNamespaceAnalysis(t, engine, scope)
	if report.Billing == nil || report.Billing.Scope != billing.ScopeAccount || report.Billing.TotalUSD != 24 ||
		report.Summary.ActualCloudCostUSD != 24 || report.Summary.MonthlyizedCloudCostUSD == nil ||
		*report.Summary.MonthlyizedCloudCostUSD != 730 || report.Summary.CostVarianceUSD != nil {
		t.Fatalf("raw billing evidence must remain available and not be compared across scope: %+v", report)
	}
	assertUnavailableNamespaceAttribution(t, report)
}

func assertUnavailableNamespaceAttribution(t *testing.T, report analysis.AnalysisReport) {
	t.Helper()
	attribution := report.Attribution
	if attribution == nil || attribution.CostBasis != cost.CostBasisUnavailable || attribution.Cluster.MonthlyCostUSD != 0 ||
		attribution.AllocatedCostUSD != 0 || attribution.UnallocatedCostUSD != 0 || len(attribution.Workloads) != 1 {
		t.Fatalf("namespace attribution must not inherit account-wide billing: %+v", attribution)
	}
	row := attribution.Workloads[0]
	if row.CPUAllocationPercentage != 25 || row.MemoryAllocationPercentage != 25 || row.AllocatedCostUSD != 0 || row.MonthlyCostUSD != 0 {
		t.Fatalf("physical allocation must remain available without assigning cost: %+v", row)
	}
	for _, rec := range report.TopRecommendations {
		if rec.Rule == capacity.ClusterRightsizingRule || rec.Rule == capacity.NodeGroupRightsizingRule {
			t.Fatal("namespace attribution must not authorize capacity savings")
		}
	}
}
