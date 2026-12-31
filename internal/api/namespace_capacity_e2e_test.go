package api

import (
	"context"
	"encoding/json"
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
