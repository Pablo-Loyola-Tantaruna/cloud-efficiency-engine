package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"

	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
	"cloud-efficiency-engine/internal/pricing"
)

type costTestRoundTripper func(*http.Request) (*http.Response, error)

func (f costTestRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// The bundled recording rules sum over all pods of each workload. The desired
// replica count is a separate gauge, not a multiplier for the observed totals.
func TestPrometheusProvider_CostUsesWorkloadTotals(t *testing.T) {
	for _, tc := range []struct {
		name, replicas string
	}{
		{name: "three replicas", replicas: "3"},
		{name: "scaled down but pods still observed", replicas: "0"},
		{name: "replica series absent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := map[string]string{
				"cee_workload_cpu_request_millicores": "1000",
				"cee_workload_cpu_usage_millicores":   "150",
				"cee_workload_memory_request_bytes":   "2147483648",
				"cee_workload_memory_usage_bytes":     "536870912",
				"cee_workload_replicas":               tc.replicas,
			}
			client := &http.Client{Transport: costTestRoundTripper(func(r *http.Request) (*http.Response, error) {
				query := r.URL.Query().Get("query")
				for metric, value := range values {
					if query != workloadMetricQuery(metric, "payments") {
						continue
					}
					var response any
					if value == "" {
						response = map[string]any{"status": "success", "data": map[string]any{"resultType": "vector", "result": []any{}}}
					} else {
						response = prometheusVectorResponse("payments", "api", value)
					}
					body, err := json.Marshal(response)
					if err != nil {
						return nil, err
					}
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{"Content-Type": []string{"application/json"}}}, nil
				}
				return nil, fmt.Errorf("unexpected query %q", query)
			})}
			workloads, err := NewPrometheusProvider("http://prometheus.invalid", client).GetWorkloads(context.Background(), "payments")
			if err != nil || len(workloads) != 1 {
				t.Fatalf("expected one workload, got %v, %v", workloads, err)
			}
			workload := workloads[0]
			if !workload.ResourceMetricsAreTotals {
				t.Fatal("Prometheus workload must identify aggregated units")
			}
			prices := pricing.ResourcePricing{CPUPerCoreHour: .04, MemoryPerGBHour: .005}
			recs := []domain.Recommendation{
				{Rule: "CPU_HISTORICAL_OPTIMIZATION", Workload: "payments/api", Confidence: domain.ConfidenceHigh, CurrentCPURequestMillicores: 1000, SuggestedCPURequestMillicores: 500},
				{Rule: "MEMORY_HISTORICAL_OPTIMIZATION", Workload: "payments/api", Confidence: domain.ConfidenceHigh, CurrentMemoryRequestBytes: 2147483648, SuggestedMemoryRequestBytes: 1073741824},
			}
			calculator := cost.NewCalculator(730)
			estimate := calculator.Estimate(workload, recs, prices)
			if estimate.CurrentMonthlyCostUSD != 36.50 || estimate.OptimizedMonthlyCostUSD != 18.25 || estimate.PotentialSavingsUSD != 18.25 || estimate.AnnualizedSavingsUSD != 219 {
				t.Errorf("expected 36.50 current, 18.25 optimized and savings, 219 annualized; got %+v", estimate)
			}
			recs = calculator.EnrichRecommendations(workload, recs, prices)
			if !recs[0].ResourceMetricsAreTotals || !recs[1].ResourceMetricsAreTotals {
				t.Fatal("recommendations must preserve workload-total scope")
			}
			if recs[0].MonthlySavingsUSD != 14.60 || recs[1].MonthlySavingsUSD != 3.65 {
				t.Errorf("expected CPU and memory savings 14.60 and 3.65, got %v and %v", recs[0].MonthlySavingsUSD, recs[1].MonthlySavingsUSD)
			}
		})
	}
}
