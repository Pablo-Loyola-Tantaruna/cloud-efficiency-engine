package analysis

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"cloud-efficiency-engine/internal/billing"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
)

func TestUnknownBillingScopeDoesNotClaimComparableVariance(t *testing.T) {
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	report, err := analyzeBillingPeriod(t, "", billing.CostReport{Provider: domain.CloudProviderAWS, Start: start, End: start.Add(24 * time.Hour), Currency: "USD", TotalUSD: 48})
	if err != nil {
		t.Fatal(err)
	}
	if report.Summary.ActualCloudCostUSD != 48 || report.Summary.MonthlyizedCloudCostUSD == nil || *report.Summary.MonthlyizedCloudCostUSD != 1460 || report.Summary.CostVarianceUSD != nil {
		t.Fatalf("unknown scope must preserve raw billing without comparable variance: %+v", report.Summary)
	}
}

func TestUnknownBillingScopeDoesNotPriceCluster(t *testing.T) {
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	engine := &Engine{costAttributor: cost.NewCostAttributor()}
	bill := &billing.CostReport{Provider: domain.CloudProviderAWS, Start: start, End: start.Add(730 * time.Hour), Currency: "USD", TotalUSD: 400}
	workloads := []domain.WorkloadMetrics{{Name: "api", Replicas: 1, CPURequestMillicores: 1000, MemoryRequestBytes: 4 * 1024 * 1024 * 1024}}
	report, err := engine.calculateAttribution(context.Background(), domain.AnalysisContext{Provider: domain.CloudProviderAWS}, workloads, bill, &attributionCapacityProviderMock{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Cluster.MonthlyCostUSD != 0 || report.AllocatedCostUSD != 0 || report.UnallocatedCostUSD != 0 {
		t.Fatalf("unknown scope must not assign monetary amounts to the cluster: %+v", report)
	}
	if len(report.Workloads) != 1 || report.Workloads[0].CPUAllocationPercentage != 25 || report.Workloads[0].MemoryAllocationPercentage != 25 {
		t.Fatalf("physical allocations should remain available: %+v", report)
	}
}

func TestLegacyUnknownBillingScopeCannotAuthorizeCapacitySavings(t *testing.T) {
	stale := 9000.0
	report := AnalysisReport{Context: domain.AnalysisContext{ClusterName: "cluster"}, Billing: &billing.CostReport{Currency: "USD", TotalUSD: 10000}, Summary: AnalysisSummary{ActualCloudCostUSD: 10000, CostVarianceUSD: &stale}, Workloads: []WorkloadAnalysis{{Workload: domain.WorkloadMetrics{Name: "api", ResourceMetricsAreTotals: true, CPURequestMillicores: 1000, MemoryRequestBytes: 2 * 1024 * 1024 * 1024}}}, Attribution: &cost.AttributionReport{Cluster: cost.ClusterCapacity{NodeCount: 4, CPUCapacityMillicores: 8000, MemoryCapacityBytes: 16 * 1024 * 1024 * 1024, MonthlyCostUSD: 10000}, AllocatedCostUSD: 1250, UnallocatedCostUSD: 8750, Workloads: []cost.WorkloadCostAllocation{{Workload: "api", CPUAllocationPercentage: 12.5, MemoryAllocationPercentage: 12.5, AllocatedCostUSD: 1250, MonthlyCostUSD: 1250}}}}
	type legacyAnalysisReport AnalysisReport
	old, err := json.Marshal(legacyAnalysisReport(report))
	if err != nil {
		t.Fatal(err)
	}
	var decoded AnalysisReport
	if err = json.Unmarshal(old, &decoded); err != nil {
		t.Fatal(err)
	}
	serialized, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	var got AnalysisReport
	if err = json.Unmarshal(serialized, &got); err != nil {
		t.Fatal(err)
	}
	if got.Summary.CostVarianceUSD != nil || got.Attribution == nil || got.Attribution.Cluster.MonthlyCostUSD != 0 || got.Attribution.AllocatedCostUSD != 0 || got.Attribution.UnallocatedCostUSD != 0 || got.Attribution.Workloads[0].AllocatedCostUSD != 0 || got.Attribution.Workloads[0].MonthlyCostUSD != 0 || len(got.TopRecommendations) != 0 {
		t.Fatalf("old report still authorizes unsupported monetary estimates: %+v", got)
	}
	if got.Billing.TotalUSD != 10000 || got.Attribution.Workloads[0].CPUAllocationPercentage != 12.5 || decoded.Attribution.Cluster.MonthlyCostUSD != 10000 {
		t.Fatal("raw bill and physical evidence must be preserved without mutation")
	}
}

type scopeCapacityFixture struct{ cluster cost.ClusterCapacity }

func (p scopeCapacityFixture) GetCapacity(context.Context, domain.AnalysisContext) (cost.ClusterCapacity, error) {
	return p.cluster, nil
}

func TestAttributionRequiresComparableClusterCost(t *testing.T) {
	const gib = 1024 * 1024 * 1024
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name                            string
		scope                           billing.CostScope
		direct, billTotal               float64
		basis                           cost.AttributionCostBasis
		monthly, allocated, unallocated float64
	}{
		{"account", billing.ScopeAccount, 0, 400, cost.CostBasisUnavailable, 0, 0, 0},
		{"project", billing.ScopeProject, 0, 400, cost.CostBasisUnavailable, 0, 0, 0},
		{"credential wide", billing.ScopeCredentialVisible, 0, 400, cost.CostBasisUnavailable, 0, 0, 0},
		{"legacy unknown", "", 0, 400, cost.CostBasisUnavailable, 0, 0, 0},
		{"unrecognized scope", "other", 0, 400, cost.CostBasisUnavailable, 0, 0, 0},
		{"direct cluster price", billing.ScopeAccount, 200, 400, cost.CostBasisClusterPrice, 200, 50, 150},
		{"explicit cluster bill", billing.ScopeCluster, 200, 400, cost.CostBasisClusterBilling, 400, 100, 300},
		{"explicit zero cluster bill", billing.ScopeCluster, 200, 0, cost.CostBasisClusterBilling, 0, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := &Engine{costAttributor: cost.NewCostAttributor()}
			bill := &billing.CostReport{Provider: domain.CloudProviderAWS, Scope: tc.scope, Start: start, End: start.Add(730 * time.Hour), Currency: "USD", TotalUSD: tc.billTotal}
			cluster := cost.ClusterCapacity{CPUCapacityMillicores: 4000, MemoryCapacityBytes: 16 * gib, NodeCount: 2, MonthlyCostUSD: tc.direct}
			w := domain.WorkloadMetrics{Name: "api", Namespace: "demo", Replicas: 1, CPURequestMillicores: 1000, MemoryRequestBytes: 4 * gib}
			report, err := e.calculateAttribution(context.Background(), domain.AnalysisContext{Provider: domain.CloudProviderAWS}, []domain.WorkloadMetrics{w}, bill, scopeCapacityFixture{cluster})
			if err != nil {
				t.Fatal(err)
			}
			if report.CostBasis != tc.basis || report.Cluster.MonthlyCostUSD != tc.monthly || report.AllocatedCostUSD != tc.allocated || report.UnallocatedCostUSD != tc.unallocated || len(report.Workloads) != 1 {
				t.Fatalf("unexpected attribution %#v", report)
			}
			row := report.Workloads[0]
			if row.CPUAllocationPercentage != 25 || row.MemoryAllocationPercentage != 25 || row.AllocatedCostUSD != tc.allocated || bill.TotalUSD != tc.billTotal {
				t.Fatalf("physical or raw billing evidence changed: %#v", row)
			}
		})
	}
}

func TestBroadBillingSummaryIsNotComparable(t *testing.T) {
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	for _, scope := range []billing.CostScope{billing.ScopeAccount, billing.ScopeProject, billing.ScopeCredentialVisible, "other"} {
		t.Run(string(scope), func(t *testing.T) {
			report, err := analyzeBillingPeriod(t, "", billing.CostReport{Provider: domain.CloudProviderAWS, Scope: scope, Start: start, End: start.Add(24 * time.Hour), Currency: "USD", TotalUSD: 48})
			if err != nil {
				t.Fatal(err)
			}
			if report.Summary.ActualCloudCostUSD != 48 || report.Summary.MonthlyizedCloudCostUSD == nil || *report.Summary.MonthlyizedCloudCostUSD != 1460 || report.Summary.CostVarianceUSD != nil {
				t.Fatalf("cross-scope variance: %#v", report.Summary)
			}
		})
	}
}

func TestUnavailableAttributionPreservesDirectGroupPricing(t *testing.T) {
	const gib = 1024 * 1024 * 1024
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	direct := cost.NodeGroupCapacity{Name: "direct", NodeCount: 4, CPUCapacityMillicores: 8000, MemoryCapacityBytes: 16 * gib, HourlyCostUSD: .10, PricingSource: cost.PricingSourceProviderPriced}
	unpriced := cost.NodeGroupCapacity{Name: "unpriced", NodeCount: 4, CPUCapacityMillicores: 8000, MemoryCapacityBytes: 16 * gib}
	report := AnalysisReport{
		Context: domain.AnalysisContext{ClusterName: "cluster"},
		Billing: &billing.CostReport{Provider: domain.CloudProviderAWS, Scope: billing.ScopeAccount, Start: start, End: start.Add(730 * time.Hour), Currency: "USD", TotalUSD: 10000},
		Attribution: &cost.AttributionReport{
			CostBasis:        cost.CostBasisClusterBilling, // Invalid: contrary to the account-scoped billing evidence.
			Cluster:          cost.ClusterCapacity{NodeCount: 8, CPUCapacityMillicores: 16000, MemoryCapacityBytes: 32 * gib, MonthlyCostUSD: 10000, NodeGroups: []cost.NodeGroupCapacity{direct, unpriced}},
			Workloads:        []cost.WorkloadCostAllocation{{Workload: "demo/api", Namespace: "demo", CPURequestMillicores: 1500, MemoryRequestBytes: 3 * gib, AllocatedCostUSD: 500, MonthlyCostUSD: 500}},
			AllocatedCostUSD: 500, UnallocatedCostUSD: 9500,
		},
		Workloads: []WorkloadAnalysis{
			{Workload: domain.WorkloadMetrics{Namespace: "demo", Name: "api", NodeGroup: "direct", ResourceMetricsAreTotals: true, CPURequestMillicores: 1500, MemoryRequestBytes: 3 * gib}},
			{Workload: domain.WorkloadMetrics{Namespace: "demo", Name: "worker", NodeGroup: "unpriced", ResourceMetricsAreTotals: true, CPURequestMillicores: 1500, MemoryRequestBytes: 3 * gib}},
		},
	}
	payload, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var got AnalysisReport
	if err = json.Unmarshal(payload, &got); err != nil {
		t.Fatal(err)
	}
	if got.Attribution == nil || got.Attribution.CostBasis != cost.CostBasisUnavailable || got.Attribution.Cluster.MonthlyCostUSD != 0 || got.Attribution.Workloads[0].AllocatedCostUSD != 0 || got.Attribution.Cluster.NodeGroups[0] != direct {
		t.Fatalf("unsafe attribution or lost direct pricing: %+v", got.Attribution)
	}
	if len(got.TopRecommendations) != 1 || got.TopRecommendations[0].Workload != "direct" || got.TopRecommendations[0].MonthlySavingsUSD != 219 {
		t.Fatalf("expected only independently priced recommendation: %+v", got.TopRecommendations)
	}
	if report.Attribution.Cluster.MonthlyCostUSD != 10000 || report.Attribution.Workloads[0].AllocatedCostUSD != 500 {
		t.Fatal("marshalling mutated input")
	}
}

func TestUnavailableAttributionStillValidatesPhysicalCapacity(t *testing.T) {
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	e := &Engine{costAttributor: cost.NewCostAttributor()}
	bill := &billing.CostReport{Scope: billing.ScopeAccount, Start: start, End: start.Add(730 * time.Hour), Currency: "USD", TotalUSD: 400}
	cluster := cost.ClusterCapacity{CPUCapacityMillicores: 4000, MemoryCapacityBytes: 16 * 1024 * 1024 * 1024}
	w := domain.WorkloadMetrics{Name: "overcapacity", Replicas: 1, CPURequestMillicores: 4100, MemoryRequestBytes: 1024}
	_, err := e.calculateAttribution(context.Background(), domain.AnalysisContext{}, []domain.WorkloadMetrics{w}, bill, scopeCapacityFixture{cluster})
	if !errors.Is(err, cost.ErrCPUCapacityMismatch) {
		t.Fatalf("capacity validation must be preserved: %v", err)
	}
}
