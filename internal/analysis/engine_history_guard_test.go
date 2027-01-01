package analysis

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"cloud-efficiency-engine/internal/analysis/optimizer"
	"cloud-efficiency-engine/internal/analysis/rules"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
	"cloud-efficiency-engine/internal/metrics/providers"
	"cloud-efficiency-engine/internal/pricing"
)

func TestEngineHistoricalEvidenceGuardsSnapshotRecommendations(t *testing.T) {
	const gib = 1024 * 1024 * 1024
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	samples := func(n int, value float64) []domain.MetricSample {
		result := make([]domain.MetricSample, n)
		for i := range result {
			result[i] = domain.MetricSample{Timestamp: now.Add(time.Duration(i-n) * 5 * time.Minute), Value: value}
		}
		return result
	}
	for _, tc := range []struct {
		name                            string
		cpu, memory                     []domain.MetricSample
		zeroSnapshot                    bool
		trusted                         bool
		lowCPUHistory, lowMemoryHistory bool
		wantCPU, wantMemory             string
		targetCPU                       int64
	}{
		{name: "trusted high usage vetoes both snapshots", trusted: true, cpu: samples(300, 950), memory: samples(300, float64(gib)*1.9)},
		{name: "out of range finite historical usage vetoes reductions", trusted: true, cpu: samples(300, 1e20), memory: samples(300, 1e20)},
		{name: "CPU veto does not hide absent memory", trusted: true, cpu: samples(300, 950), wantMemory: "MEMORY_OVERPROVISIONING"},
		{name: "memory veto does not hide absent CPU", trusted: true, memory: samples(300, float64(gib)*1.9), wantCPU: "CPU_OVERPROVISIONING", targetCPU: 300},
		{name: "sparse history does not veto advisory", cpu: samples(1, 950), memory: samples(1, float64(gib)*1.9), wantCPU: "CPU_OVERPROVISIONING", wantMemory: "MEMORY_OVERPROVISIONING", targetCPU: 300},
		{name: "sparse low history remains advisory", cpu: samples(1, 90), memory: samples(1, gib/8), wantCPU: "CPU_HISTORICAL_OPTIMIZATION", wantMemory: "MEMORY_HISTORICAL_OPTIMIZATION", lowCPUHistory: true, lowMemoryHistory: true, targetCPU: 150},
		{name: "sparse low CPU retains trusted memory savings", cpu: samples(1, 90), memory: samples(300, gib/8), wantCPU: "CPU_HISTORICAL_OPTIMIZATION", wantMemory: "MEMORY_HISTORICAL_OPTIMIZATION", lowCPUHistory: true, trusted: true, targetCPU: 150},

		{name: "invalid history does not veto advisory", cpu: samples(300, -10), memory: samples(300, -1), wantCPU: "CPU_OVERPROVISIONING", wantMemory: "MEMORY_OVERPROVISIONING", targetCPU: 300},
		{name: "trusted reduction preserves historical target", trusted: true, cpu: samples(300, 500), memory: samples(300, float64(gib)*1.9), wantCPU: "CPU_HISTORICAL_OPTIMIZATION", targetCPU: 600},
		{name: "measured zero history is not missing", trusted: true, cpu: samples(300, 0), memory: samples(300, 0), zeroSnapshot: true, wantCPU: "CPU_HISTORICAL_OPTIMIZATION", wantMemory: "MEMORY_HISTORICAL_OPTIMIZATION", targetCPU: 100},
		{name: "ambiguous zero snapshot has no evidence", zeroSnapshot: true},
		{name: "snapshot without history is advisory", wantCPU: "CPU_OVERPROVISIONING", wantMemory: "MEMORY_OVERPROVISIONING", targetCPU: 300},
	} {
		t.Run(tc.name, func(t *testing.T) {
			workload := domain.WorkloadMetrics{Namespace: "payments", Name: "api", Type: domain.WorkloadDeployment, Replicas: 1,
				CPURequestMillicores: 1000, CPUUsageMillicores: 90, MemoryRequestBytes: 2 * gib, MemoryUsageBytes: gib / 8}
			if tc.zeroSnapshot {
				workload.CPUUsageMillicores = 0
				workload.MemoryUsageBytes = 0
			}
			history := domain.WorkloadHistory{Namespace: workload.Namespace, Name: workload.Name, CPUUsageMillicores: tc.cpu, MemoryUsageBytes: tc.memory}
			engine := NewEngine(providers.NewMockProvider([]domain.WorkloadMetrics{workload}),
				providers.NewMockHistoricalProvider([]domain.WorkloadHistory{history}),
				&testPricingProvider{prices: pricing.ResourcePricing{CPUPerCoreHour: 0.04, MemoryPerGBHour: 0.005}},
				[]rules.Rule{rules.NewCPUOverprovisioningRule(), rules.NewMemoryOverprovisioningRule()},
				optimizer.DefaultOptimizationPolicy(), nil, cost.NewCalculator(730))
			report, err := engine.Analyze(context.Background(), AnalysisOptions{Namespace: workload.Namespace, Start: now.Add(-7 * 24 * time.Hour), End: now, Step: 5 * time.Minute})
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]bool{}
			if tc.wantCPU != "" {
				want[tc.wantCPU] = true
			}
			if tc.wantMemory != "" {
				want[tc.wantMemory] = true
			}
			if len(report.Workloads) != 1 {
				t.Fatalf("expected one workload: %+v", report.Workloads)
			}
			wantStatus := WorkloadAnalysisStatusInsufficientData
			if tc.trusted {
				wantStatus = WorkloadAnalysisStatusAnalyzed
			}
			if report.Workloads[0].Status != wantStatus {
				t.Errorf("status = %s, want %s", report.Workloads[0].Status, wantStatus)
			}

			for _, rec := range report.Workloads[0].Recommendations {
				if !want[rec.Rule] {
					t.Errorf("unexpected recommendation: %+v", rec)
				}
				delete(want, rec.Rule)
				if rec.Rule == tc.wantCPU && rec.SuggestedCPURequestMillicores != tc.targetCPU {
					t.Errorf("CPU target = %d, want %d", rec.SuggestedCPURequestMillicores, tc.targetCPU)
				}
				if rec.Rule == "CPU_OVERPROVISIONING" || rec.Rule == "MEMORY_OVERPROVISIONING" {
					if rec.Confidence != domain.ConfidenceLow || rec.Actionable || rec.MonthlySavingsUSD <= 0 {
						t.Errorf("snapshot should preserve exploratory estimate and be low confidence/non-actionable: %+v", rec)
					}
				} else if (rec.Rule == tc.wantCPU && tc.lowCPUHistory) || (rec.Rule == tc.wantMemory && tc.lowMemoryHistory) {
					if rec.Confidence != domain.ConfidenceLow || rec.Actionable || rec.MonthlySavingsUSD <= 0 {
						t.Errorf("sparse historical estimate must remain advisory: %+v", rec)
					}
				} else if rec.Confidence != domain.ConfidenceMedium {
					t.Errorf("300 observed samples should permit medium confidence: %+v", rec)
				}
			}
			if len(want) > 0 {
				t.Errorf("missing expected recommendations %v", want)
			}
			if report.Summary.CurrentMonthlyCostUSD != 36.50 || report.Summary.ActualCloudCostUSD != 0 || report.Summary.MonthlyizedCloudCostUSD != nil || report.Billing != nil {
				t.Errorf("cost semantics changed: %+v", report.Summary)
			}
			trustedCPU := tc.wantCPU == "CPU_HISTORICAL_OPTIMIZATION" && !tc.lowCPUHistory
			trustedMemory := tc.wantMemory == "MEMORY_HISTORICAL_OPTIMIZATION" && !tc.lowMemoryHistory
			if !trustedCPU && !trustedMemory && (report.Summary.PotentialSavingsUSD != 0 || report.Summary.OptimizedMonthlyCostUSD != 36.50) {
				t.Errorf("false savings: %+v", report.Summary)
			}
			wantOptimizable := 0
			if trustedCPU || trustedMemory {
				wantOptimizable = 1
			}
			if report.Summary.OptimizableWorkloads != wantOptimizable || len(report.NamespaceBreakdown) != 1 || report.NamespaceBreakdown[0].OptimizableWorkloads != wantOptimizable {
				t.Errorf("optimizable count should exclude advisory-only workloads: summary=%+v namespace=%+v", report.Summary, report.NamespaceBreakdown)
			}
			wantAdvisoryOnly := 0
			if wantOptimizable == 0 && (tc.wantCPU != "" || tc.wantMemory != "") {
				wantAdvisoryOnly = 1
			}
			wantInsufficient := 0
			if !tc.trusted {
				wantInsufficient = 1
			}
			if report.Summary.AdvisoryOnlyWorkloads != wantAdvisoryOnly || report.Summary.InsufficientDataWorkloads != wantInsufficient {
				t.Errorf("unexpected evidence counts: %+v", report.Summary)
			}
			if len(report.NamespaceBreakdown) == 1 {
				b := report.NamespaceBreakdown[0]
				if b.AdvisoryOnlyWorkloads != wantAdvisoryOnly || b.InsufficientDataWorkloads != wantInsufficient {
					t.Errorf("namespace evidence counts diverge: %+v", b)
				}
			}
			if (trustedCPU || trustedMemory) && report.Summary.PotentialSavingsUSD <= 0 {
				t.Errorf("valid history should retain positive potential savings: %+v", report.Summary)
			}

			if tc.lowCPUHistory && trustedMemory && report.Summary.PotentialSavingsUSD != 6.62 {
				t.Errorf("only trusted memory should contribute $6.62: %+v", report.Summary)
			}

			raw, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			var encoded AnalysisReport
			if err := json.Unmarshal(raw, &encoded); err != nil {
				t.Fatal(err)
			}
			for _, rec := range encoded.TopRecommendations {
				if rec.Rule == "CPU_OVERPROVISIONING" || rec.Rule == "MEMORY_OVERPROVISIONING" {
					t.Errorf("advisory leaked into top actionable recommendations: %+v", rec)
				}
			}
		})
	}
}
