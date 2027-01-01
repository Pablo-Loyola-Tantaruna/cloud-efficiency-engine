package api

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cloud-efficiency-engine/internal/analysis"
	"cloud-efficiency-engine/internal/analysis/optimizer"
	"cloud-efficiency-engine/internal/analysis/resolver"
	"cloud-efficiency-engine/internal/analysis/rules"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/metrics/providers"
	"cloud-efficiency-engine/internal/pricing"
)

func TestAnalyzeRejectsInvalidPrometheusEvidence(t *testing.T) {
	cases := []struct {
		name, metric, value string
	}{
		{name: "control"},
		{name: "duplicate instant"},
		{name: "reversed instant"},
		{name: "duplicate range"},
		{name: "reversed range"},
		{name: "negative CPU request", metric: "cpu_request_millicores", value: "-1"},
		{name: "nan CPU usage", metric: "cpu_usage_millicores", value: "NaN"},
		{name: "memory request overflow", metric: "memory_request_bytes", value: "1e20"},
		{name: "infinite memory usage", metric: "memory_usage_bytes", value: "+Inf"},
		{name: "fractional replicas", metric: "replicas", value: "1.5"},
	}
	for _, tc := range cases {
		mode := tc.name
		t.Run(mode, func(t *testing.T) {
			fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				values := map[string]string{"cpu_request_millicores": "3000", "cpu_usage_millicores": "600", "memory_request_bytes": "6442450944", "memory_usage_bytes": "2202009600", "replicas": "3"}
				key, ok := strings.CutPrefix(r.URL.Query().Get("query"), "cee_workload_")
				key, suffix := strings.CutSuffix(key, `{namespace="demo"}`)
				value, known := values[key]
				if !ok || !suffix || !known {
					http.Error(w, "unexpected query", http.StatusBadRequest)
					return
				}
				resultType := "vector"
				if r.URL.Path == "/api/v1/query_range" {
					resultType = "matrix"
				}
				if resultType == "vector" && key == tc.metric {
					value = tc.value
				}
				series := func(source, sample string) map[string]any {
					row := map[string]any{"metric": map[string]string{"namespace": "demo", "workload": "api", "source": source}}
					if resultType == "matrix" {
						samples := make([][]any, 576)
						for i := range samples {
							samples[i] = []any{1700000000 + 300*i, sample}
						}
						row["values"] = samples
					} else {
						row["value"] = []any{1700000000, sample}
					}
					return row
				}
				rows := []any{series("a", value)}
				if resultType == "vector" && key == "cpu_request_millicores" && strings.HasSuffix(mode, "instant") ||
					resultType == "matrix" && key == "cpu_usage_millicores" && strings.HasSuffix(mode, "range") {
					rows = append(rows, series("b", "1000"))
					if strings.HasPrefix(mode, "reversed") {
						rows[0], rows[1] = rows[1], rows[0]
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{"resultType": resultType, "result": rows}})
			}))
			defer fixture.Close()
			provider := providers.NewPrometheusProvider(fixture.URL, fixture.Client())
			engine := analysis.NewEngine(provider, provider,
				pricing.NewStaticProvider(pricing.ResourcePricing{CPUPerCoreHour: 0.04, MemoryPerGBHour: 0.005}),
				[]rules.Rule{rules.NewCPUOverprovisioningRule(), rules.NewMemoryOverprovisioningRule()},
				optimizer.DefaultOptimizationPolicy(), resolver.NewResolver(), cost.NewCalculator(730))
			metrics := NewAnalysisMetrics()
			router := NewRouter(NewHandler(engine, metrics), NewLogger(), NewHTTPMetrics(), metrics)
			request := httptest.NewRequest(http.MethodPost, "/api/v1/analyze", strings.NewReader(`{"namespace":"demo","lookbackHours":48,"stepSeconds":300}`))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if mode == "control" {
				var report analysis.AnalysisReport
				if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &report) != nil || math.Abs(report.Summary.CurrentMonthlyCostUSD-109.5) > .001 {
					t.Fatalf("normal fixture failed: status %d, cost %f", response.Code, report.Summary.CurrentMonthlyCostUSD)
				}
				return
			}
			var result ErrorResponse
			if response.Code != http.StatusInternalServerError || json.Unmarshal(response.Body.Bytes(), &result) != nil || result.Code != ErrCodeAnalysisFailed {
				t.Errorf("invalid fixture returned status %d, expected ANALYSIS_FAILED", response.Code)
			}
		})
	}
}
