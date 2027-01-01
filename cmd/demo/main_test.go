package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"cloud-efficiency-engine/internal/analysis"
	"cloud-efficiency-engine/internal/analysis/optimizer"
	"cloud-efficiency-engine/internal/analysis/rules"
	"cloud-efficiency-engine/internal/api"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
	"cloud-efficiency-engine/internal/metrics/providers"
	"cloud-efficiency-engine/internal/pricing"
)

func TestDemoReport(t *testing.T) {
	var output bytes.Buffer
	if err := run(context.Background(), &output, false); err != nil {
		t.Fatal(err)
	}
	var report analysis.AnalysisReport
	if err := json.Unmarshal(output.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	summary := report.Summary
	if summary.TotalWorkloads != 1 || summary.OptimizableWorkloads != 1 || len(report.Workloads) != 1 {
		t.Fatalf("unexpected workloads: %+v", summary)
	}
	workload := report.Workloads[0]
	if workload.Workload.Namespace != demoNamespace || workload.Workload.Name != demoWorkload {
		t.Fatalf("unexpected synthetic workload: %+v", workload.Workload)
	}
	if workload.Workload.Replicas != 3 || !workload.Workload.ResourceMetricsAreTotals ||
		workload.Workload.CPURequestMillicores != 3000 || workload.Workload.MemoryRequestBytes != 6442450944 {
		t.Fatalf("expected observed resource totals, got %+v", workload.Workload)
	}
	if workload.History == nil || len(workload.History.CPUUsageMillicores) != 577 ||
		len(workload.History.MemoryUsageBytes) != 577 {
		t.Fatal("expected a full 48-hour synthetic history")
	}
	if len(workload.Recommendations) < 2 || workload.Cost == nil {
		t.Fatal("expected CPU and memory recommendations with a cost estimate")
	}
	for _, recommendation := range workload.Recommendations {
		if !recommendation.ResourceMetricsAreTotals {
			t.Fatalf("expected workload-total recommendation, got %+v", recommendation)
		}
	}
	if summary.CurrentMonthlyCostUSD != 109.50 || summary.PotentialSavingsUSD <= 0 ||
		summary.OptimizedMonthlyCostUSD <= 0 ||
		math.Abs(summary.CurrentMonthlyCostUSD-summary.OptimizedMonthlyCostUSD-summary.PotentialSavingsUSD) > 0.011 {
		t.Fatalf("unexpected costs: %+v", summary)
	}
}

func TestDemoMetrics(t *testing.T) {
	var output bytes.Buffer
	if err := run(context.Background(), &output, true); err != nil {
		t.Fatal(err)
	}
	for _, metric := range []string{
		"cee_analysis_total 1\n",
		"cee_analysis_errors_total 0\n",
		"cee_workloads_analyzed_total 1\n",
		"cee_optimizable_workloads_total 1\n",
		"cee_potential_savings_usd ",
	} {
		if !strings.Contains(output.String(), "\n"+metric) {
			t.Errorf("missing metric %q", metric)
		}
	}
}

func TestInvalidPrometheusHistoryPreservesOtherResource(t *testing.T) {
	for _, invalid := range []string{"NaN", "+Inf", "-Inf", "duplicate timestamp", "repeated timestamp"} {
		t.Run(invalid, func(t *testing.T) {
			report := analyzeDemoFixture(t, invalidCPUHistoryFixture(t, invalid))
			assertInvalidCPUHistory(t, report)
		})
	}
}

func invalidCPUHistoryFixture(t *testing.T, invalid string) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query_range" || !strings.Contains(r.URL.Query().Get("query"), "cpu_usage") {
			prometheusFixture(w, r)
			return
		}
		// One invalid observation must not be interpreted as a measured zero.
		recorded := httptest.NewRecorder()
		prometheusFixture(recorded, r)
		var response map[string]any
		if err := json.Unmarshal(recorded.Body.Bytes(), &response); err != nil {
			t.Errorf("invalid fixture: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		series := response["data"].(map[string]any)["result"].([]any)[0].(map[string]any)["values"].([]any)
		invalidateHistoryObservation(series, invalid)
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Errorf("encode fixture: %v", err)
		}
	})
}

func invalidateHistoryObservation(series []any, invalid string) {
	switch invalid {
	case "duplicate timestamp":
		// Even a non-adjacent duplicate must not inflate the sample count.
		series[len(series)-1].([]any)[0] = series[0].([]any)[0]
	case "repeated timestamp":
		for _, sample := range series {
			sample.([]any)[0] = series[0].([]any)[0]
		}
	default:
		series[0].([]any)[1] = invalid
	}
}

func assertInvalidCPUHistory(t *testing.T, report analysis.AnalysisReport) {
	t.Helper()
	workload := report.Workloads[0]
	if workload.History == nil || len(workload.History.CPUUsageMillicores) != 0 || len(workload.History.MemoryUsageBytes) != 577 {
		t.Fatalf("invalid CPU history should be unavailable without dropping valid memory history: summary=%+v", report.Summary)
	}
	foundCPU, foundMemory := false, false
	for _, rec := range workload.Recommendations {
		if rec.Rule == "CPU_OVERPROVISIONING" && rec.Confidence == domain.ConfidenceLow && !rec.Actionable {
			foundCPU = true
		}
		if rec.Rule == "MEMORY_HISTORICAL_OPTIMIZATION" && rec.Confidence == domain.ConfidenceMedium {
			foundMemory = true
		}
	}
	if !foundCPU || !foundMemory {
		t.Errorf("invalid CPU or valid memory mishandled: %+v", workload.Recommendations)
	}
	// Only history-backed memory savings affect the optimized scenario.
	if report.Summary.CurrentMonthlyCostUSD != 109.50 || report.Summary.PotentialSavingsUSD != 13.23 || report.Summary.OptimizedMonthlyCostUSD != 96.27 {
		t.Errorf("unexpected memory-only potential savings: %+v", report.Summary)
	}
}

func analyzeDemoFixture(t *testing.T, handler http.Handler) analysis.AnalysisReport {
	t.Helper()
	fixture := httptest.NewServer(handler)
	defer fixture.Close()
	provider := providers.NewPrometheusProvider(fixture.URL, fixture.Client())
	engine := analysis.NewEngine(provider, provider,
		pricing.NewStaticProvider(pricing.ResourcePricing{CPUPerCoreHour: 0.04, MemoryPerGBHour: 0.005}),
		[]rules.Rule{rules.NewCPUOverprovisioningRule(), rules.NewMemoryOverprovisioningRule()},
		optimizer.DefaultOptimizationPolicy(), nil, cost.NewCalculator(730))
	analysisMetrics := api.NewAnalysisMetrics()
	router := api.NewRouter(api.NewHandler(engine, analysisMetrics),
		slog.New(slog.NewTextHandler(io.Discard, nil)), api.NewHTTPMetrics(), analysisMetrics)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/analyze",
		strings.NewReader(`{"namespace":"synthetic-demo","lookbackHours":48,"stepSeconds":300}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("analysis response: %d %s", response.Code, response.Body)
	}
	var report analysis.AnalysisReport
	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
		t.Fatalf("analysis JSON: %v", err)
	}
	metricResponse := httptest.NewRecorder()
	router.ServeHTTP(metricResponse, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if metricResponse.Code != http.StatusOK || !strings.Contains(metricResponse.Body.String(), "\ncee_optimizable_workloads_total "+strconv.Itoa(report.Summary.OptimizableWorkloads)+"\n") {
		t.Fatalf("optimizable metric disagrees with report: %d %s", metricResponse.Code, metricResponse.Body)
	}
	return report
}

func TestSparsePrometheusHistoryIsAdvisory(t *testing.T) {
	for _, test := range []struct {
		name          string
		sparseMemory  bool
		wantPotential float64
	}{
		{name: "both resources sparse", sparseMemory: true},
		{name: "CPU sparse with trusted memory", wantPotential: 13.23},
	} {
		t.Run(test.name, func(t *testing.T) {
			report := analyzeDemoFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				query := r.URL.Query().Get("query")
				if r.URL.Path != "/api/v1/query_range" || (!strings.Contains(query, "cpu_usage") && (!test.sparseMemory || !strings.Contains(query, "memory_usage"))) {
					prometheusFixture(w, r)
					return
				}
				recorded := httptest.NewRecorder()
				prometheusFixture(recorded, r)
				var response map[string]any
				if err := json.Unmarshal(recorded.Body.Bytes(), &response); err != nil {
					t.Errorf("invalid fixture: %v", err)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				result := response["data"].(map[string]any)["result"].([]any)[0].(map[string]any)
				result["values"] = result["values"].([]any)[:1]
				_ = json.NewEncoder(w).Encode(response)
			}))
			if report.Summary.CurrentMonthlyCostUSD != 109.50 || report.Summary.PotentialSavingsUSD != test.wantPotential || report.Summary.OptimizedMonthlyCostUSD != 109.50-test.wantPotential {
				t.Errorf("sparse history must not lower optimized costs: %+v", report.Summary)
			}
			wantOptimizable, wantAdvisory, wantInsufficient := 1, 0, 0
			if test.sparseMemory {
				wantOptimizable, wantAdvisory, wantInsufficient = 0, 1, 1
			}
			if report.Summary.OptimizableWorkloads != wantOptimizable || report.Summary.AdvisoryOnlyWorkloads != wantAdvisory || report.Summary.InsufficientDataWorkloads != wantInsufficient {
				t.Errorf("API summary evidence counts: %+v", report.Summary)
			}
			if len(report.NamespaceBreakdown) != 1 {
				t.Fatalf("expected one namespace: %+v", report.NamespaceBreakdown)
			}
			b := report.NamespaceBreakdown[0]
			if b.OptimizableWorkloads != wantOptimizable || b.AdvisoryOnlyWorkloads != wantAdvisory || b.InsufficientDataWorkloads != wantInsufficient {
				t.Errorf("API namespace evidence counts: %+v", b)
			}
			workload := report.Workloads[0]
			if len(workload.History.CPUUsageMillicores) != 1 {
				t.Fatal("expected sparse CPU evidence")
			}
			wantStatus := analysis.WorkloadAnalysisStatusAnalyzed
			if test.sparseMemory {
				wantStatus = analysis.WorkloadAnalysisStatusInsufficientData
			}
			if workload.Status != wantStatus {
				t.Errorf("status=%s, want %s", workload.Status, wantStatus)
			}
			foundCPU := false
			for _, rec := range workload.Recommendations {
				if rec.Rule == "CPU_HISTORICAL_OPTIMIZATION" && rec.Confidence == domain.ConfidenceLow && !rec.Actionable && rec.MonthlySavingsUSD > 0 {
					foundCPU = true
				}
			}
			if !foundCPU {
				t.Errorf("missing sparse historical advisory: %+v", workload.Recommendations)
			}
		})
	}
}
