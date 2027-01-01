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
	"cloud-efficiency-engine/internal/analysis/optimizer"
	"cloud-efficiency-engine/internal/analysis/resolver"
	"cloud-efficiency-engine/internal/analysis/rules"
	"cloud-efficiency-engine/internal/billing"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
	"cloud-efficiency-engine/internal/metrics"
	"cloud-efficiency-engine/internal/metrics/providers"
	"cloud-efficiency-engine/internal/pricing"
	providerregistry "cloud-efficiency-engine/internal/providers"
)

func TestAPI_Analyze_EndToEnd_ShouldReturnAnalysisReport(
	t *testing.T,
) {

	// Arrange

	namespace :=
		"cloud-efficiency-engine"

	workload :=
		domain.WorkloadMetrics{
			Namespace: namespace,
			Name:      "payments-api",

			Type: domain.WorkloadDeployment,

			Replicas: 3,

			CPURequestMillicores: 1000,
			CPUUsageMillicores:   200,

			MemoryRequestBytes: 2 *
				1024 *
				1024 *
				1024,

			MemoryUsageBytes: 700 *
				1024 *
				1024,
		}

	metricsProvider :=
		providers.NewMockProvider(
			[]domain.WorkloadMetrics{
				workload,
			},
		)

	now :=
		time.Now().UTC()

	historicalProvider :=
		providers.NewMockHistoricalProvider(
			[]domain.WorkloadHistory{
				{
					Namespace: namespace,
					Name:      "payments-api",

					CPUUsageMillicores: buildAPIHistory(
						now,
						200,
						false,
					),

					MemoryUsageBytes: buildAPIHistory(
						now,
						700*
							1024*
							1024,
						true,
					),
				},
			},
		)

	pricingProvider :=
		pricing.NewStaticProvider(
			pricing.ResourcePricing{
				CPUPerCoreHour:  0.04,
				MemoryPerGBHour: 0.005,
			},
		)

	calculator :=
		cost.NewCalculator(
			730,
		)

	engine :=
		analysis.NewEngine(
			metricsProvider,
			historicalProvider,
			pricingProvider,

			[]rules.Rule{
				rules.NewCPUOverprovisioningRule(),
				rules.NewMemoryOverprovisioningRule(),
			},

			optimizer.DefaultOptimizationPolicy(),

			resolver.NewResolver(),

			calculator,
		)

	analysisMetrics :=
		NewAnalysisMetrics()

	handler :=
		NewHandler(
			engine,
			analysisMetrics,
		)

	router :=
		NewRouter(
			handler,
			NewLogger(),
			NewHTTPMetrics(),
			NewAnalysisMetrics(),
		)

	server :=
		httptest.NewServer(router)

	defer server.Close()

	// Act

	body :=
		`{
			"namespace": "cloud-efficiency-engine",
			"lookbackHours": 48,
			"stepSeconds": 300
		}`

	request, err :=
		http.NewRequest(
			http.MethodPost,
			server.URL+"/api/v1/analyze",
			strings.NewReader(body),
		)

	if err != nil {
		t.Fatalf(
			"failed to create request: %v",
			err,
		)
	}

	request.Header.Set(
		"Content-Type",
		"application/json",
	)

	request.Header.Set(
		"X-Request-ID",
		"e2e-test-123",
	)

	response, err :=
		server.Client().Do(request)

	if err != nil {
		t.Fatalf(
			"request failed: %v",
			err,
		)
	}

	defer response.Body.Close()

	// Assert

	if response.StatusCode !=
		http.StatusOK {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusOK,
			response.StatusCode,
		)
	}

	if response.Header.Get(
		"X-Request-ID",
	) != "e2e-test-123" {

		t.Fatalf(
			"expected request ID e2e-test-123, got %s",
			response.Header.Get(
				"X-Request-ID",
			),
		)
	}

	if !strings.Contains(
		response.Header.Get("Content-Type"),
		"application/json",
	) {

		t.Fatalf(
			"expected JSON response",
		)
	}

	var report analysis.AnalysisReport

	if err :=
		json.NewDecoder(
			response.Body,
		).Decode(&report); err != nil {

		t.Fatalf(
			"failed to decode analysis report: %v",
			err,
		)
	}

	if report.GeneratedAt.IsZero() {

		t.Fatal(
			"expected generatedAt",
		)
	}

	if report.Summary.TotalWorkloads != 1 {

		t.Fatalf(
			"expected 1 workload, got %d",
			report.Summary.TotalWorkloads,
		)
	}

	if len(report.Workloads) != 1 {

		t.Fatalf(
			"expected 1 workload analysis, got %d",
			len(report.Workloads),
		)
	}

	workloadAnalysis :=
		report.Workloads[0]

	if workloadAnalysis.Workload.Namespace !=
		namespace {

		t.Fatalf(
			"expected namespace %s, got %s",
			namespace,
			workloadAnalysis.Workload.Namespace,
		)
	}

	if workloadAnalysis.Workload.Name !=
		"payments-api" {

		t.Fatalf(
			"expected payments-api, got %s",
			workloadAnalysis.Workload.Name,
		)
	}

	if len(
		workloadAnalysis.Recommendations,
	) == 0 {

		t.Fatal(
			"expected at least one recommendation",
		)
	}

	if workloadAnalysis.Cost == nil {

		t.Fatal(
			"expected cost estimate",
		)
	}

	if workloadAnalysis.Cost.
		CurrentMonthlyCostUSD <= 0 {

		t.Fatal(
			"expected current monthly cost",
		)
	}

	if workloadAnalysis.Cost.
		PotentialSavingsUSD <= 0 {

		t.Fatal(
			"expected potential savings",
		)
	}

	if report.Summary.
		PotentialSavingsUSD <= 0 {

		t.Fatal(
			"expected report potential savings",
		)
	}
}

func TestAPI_Analyze_ShouldRejectInvalidRequest(
	t *testing.T,
) {

	// Arrange

	handler :=
		NewHandler(
			nil,
			NewAnalysisMetrics(),
		)

	router :=
		NewRouter(
			handler,
			NewLogger(),
			NewHTTPMetrics(),
			NewAnalysisMetrics(),
		)

	server :=
		httptest.NewServer(router)

	defer server.Close()

	request, err :=
		http.NewRequest(
			http.MethodPost,
			server.URL+"/api/v1/analyze",
			strings.NewReader(
				`{
					"namespace": "",
					"lookbackHours": 168,
					"stepSeconds": 300
				}`,
			),
		)

	if err != nil {
		t.Fatalf(
			"failed to create request: %v",
			err,
		)
	}

	request.Header.Set(
		"Content-Type",
		"application/json",
	)

	// Act

	response, err :=
		server.Client().Do(request)

	if err != nil {
		t.Fatalf(
			"request failed: %v",
			err,
		)
	}

	defer response.Body.Close()

	// Assert

	if response.StatusCode !=
		http.StatusBadRequest {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusBadRequest,
			response.StatusCode,
		)
	}
}

func TestAPI_Analyze_ShouldRejectUnsupportedMethod(
	t *testing.T,
) {

	// Arrange

	handler :=
		NewHandler(
			nil,
			NewAnalysisMetrics(),
		)

	router :=
		NewRouter(
			handler,
			NewLogger(),
			NewHTTPMetrics(),
			NewAnalysisMetrics(),
		)

	server :=
		httptest.NewServer(router)

	defer server.Close()

	request, err :=
		http.NewRequest(
			http.MethodGet,
			server.URL+"/api/v1/analyze",
			nil,
		)

	if err != nil {
		t.Fatalf(
			"failed to create request: %v",
			err,
		)
	}

	// Act

	response, err :=
		server.Client().Do(request)

	if err != nil {
		t.Fatalf(
			"request failed: %v",
			err,
		)
	}

	defer response.Body.Close()

	// Assert

	if response.StatusCode !=
		http.StatusMethodNotAllowed {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusMethodNotAllowed,
			response.StatusCode,
		)
	}
}

func TestAPI_Health_ShouldReturnUP(
	t *testing.T,
) {

	// Arrange

	handler :=
		NewHandler(
			nil,
			NewAnalysisMetrics(),
		)

	router :=
		NewRouter(
			handler,
			NewLogger(),
			NewHTTPMetrics(),
			NewAnalysisMetrics(),
		)

	server :=
		httptest.NewServer(router)

	defer server.Close()

	// Act

	response, err :=
		server.Client().Get(
			server.URL + "/health",
		)

	if err != nil {
		t.Fatalf(
			"request failed: %v",
			err,
		)
	}

	defer response.Body.Close()

	// Assert

	if response.StatusCode !=
		http.StatusOK {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusOK,
			response.StatusCode,
		)
	}
}

func TestAPI_Ready_ShouldReturnUP(
	t *testing.T,
) {

	// Arrange

	handler :=
		NewHandler(
			nil,
			NewAnalysisMetrics(),
		)

	router :=
		NewRouter(
			handler,
			NewLogger(),
			NewHTTPMetrics(),
			NewAnalysisMetrics(),
		)

	server :=
		httptest.NewServer(router)

	defer server.Close()

	// Act

	response, err :=
		server.Client().Get(
			server.URL + "/ready",
		)

	if err != nil {
		t.Fatalf(
			"request failed: %v",
			err,
		)
	}

	defer response.Body.Close()

	// Assert

	if response.StatusCode !=
		http.StatusOK {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusOK,
			response.StatusCode,
		)
	}
}

func buildAPIHistory(
	now time.Time,
	base float64,
	memory bool,
) []domain.MetricSample {

	result :=
		make(
			[]domain.MetricSample,
			0,
			576,
		)

	values :=
		[]float64{
			0.80,
			0.85,
			0.90,
			0.95,
			1.00,
		}

	for i := 0; i < 576; i++ {

		timestamp :=
			now.Add(
				-time.Duration(
					576-i,
				) * 5 * time.Minute,
			)

		value :=
			base *
				values[i%len(values)]

		result =
			append(
				result,
				domain.MetricSample{
					Timestamp: timestamp,
					Value:     value,
				},
			)
	}

	return result
}

// postDemoNamespaceAnalysis exercises the real configured router and validates
// its successful JSON response before callers assert scenario-specific fields.
func postDemoNamespaceAnalysis(t *testing.T, engine AnalysisService, scope domain.AnalysisContext) analysis.AnalysisReport {
	t.Helper()
	router := NewRouter(NewHandlerWithContext(engine, nil, scope), NewLogger(), NewHTTPMetrics(), NewAnalysisMetrics())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/analyze", strings.NewReader(`{"namespace":"demo"}`)))
	if response.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s", response.Code, response.Body.String())
	}
	var report analysis.AnalysisReport
	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	return report
}

// Regression: the namespace-only manual API must choose the configured provider
// instead of silently falling back to Kubernetes in the registry.
func TestAPI_Analyze_ResolvesConfiguredCloudProvider(t *testing.T) {
	scope := domain.AnalysisContext{Provider: domain.CloudProviderAWS, Environment: "production", AccountID: "test-account", Region: "us-east-1", ClusterName: "test-cluster"}
	registry := providerregistry.NewRegistry()
	registry.RegisterMetricsProvider(scope.Provider, func(got domain.AnalysisContext) (metrics.Provider, metrics.HistoricalProvider, error) {
		if got != scope {
			t.Errorf("metrics provider scope = %+v; want %+v", got, scope)
		}
		return providers.NewMockProvider(nil), providers.NewMockHistoricalProvider(nil), nil
	})
	registry.RegisterPricingProvider(scope.Provider, func(got domain.AnalysisContext) (pricing.Provider, error) {
		if got != scope {
			t.Errorf("pricing provider scope = %+v; want %+v", got, scope)
		}
		return pricing.NewStaticProvider(pricing.ResourcePricing{CPUPerCoreHour: 0.04, MemoryPerGBHour: 0.005}), nil
	})
	engine := analysis.NewEngineWithRegistry(registry, nil, optimizer.DefaultOptimizationPolicy(), resolver.NewResolver(), cost.NewCalculator(730))
	report := postDemoNamespaceAnalysis(t, engine, scope)
	if report.Context != scope {
		t.Fatalf("report scope = %+v; want %+v", report.Context, scope)
	}
}

// The production route must expose the raw billing period independently of
// the comparable monthly run rate, without requiring any live cloud service.
type periodBillingMock struct{}

func (periodBillingMock) GetCost(_ context.Context, _ billing.CostQuery) (billing.CostReport, error) {
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	return billing.CostReport{Provider: domain.CloudProviderAWS, Start: start, End: start.Add(24 * time.Hour), Currency: "USD", TotalUSD: 24, Estimated: true, Scope: billing.ScopeCluster}, nil
}

// The billing contract has no namespace filter. A matching monthly number is
// not evidence of a scope match; a differing number is not a namespace variance.
func TestAPIAnalyzeDoesNotCompareNamespaceModelWithCloudBill(t *testing.T) {
	for _, tc := range []struct {
		name      string
		cpuPrice  float64
		wantModel float64
	}{
		{"different totals", 0.25, 182.50},
		{"equal totals", 1, 730},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scope := domain.AnalysisContext{Provider: domain.CloudProviderAWS, Environment: "test"}
			registry := providerregistry.NewRegistry()
			registry.RegisterMetricsProvider(scope.Provider, func(domain.AnalysisContext) (metrics.Provider, metrics.HistoricalProvider, error) {
				return providers.NewMockProvider([]domain.WorkloadMetrics{
					{Namespace: "demo", Name: "api", Replicas: 1, CPURequestMillicores: 1000},
					{Namespace: "other", Name: "worker", Replicas: 1, CPURequestMillicores: 3000},
				}), nil, nil
			})
			registry.RegisterPricingProvider(scope.Provider, func(domain.AnalysisContext) (pricing.Provider, error) {
				return pricing.NewStaticProvider(pricing.ResourcePricing{CPUPerCoreHour: tc.cpuPrice}), nil
			})
			registry.RegisterBillingProvider(scope.Provider, func(domain.AnalysisContext) (billing.Provider, error) {
				return periodBillingMock{}, nil
			})
			engine := analysis.NewEngineWithRegistry(registry, nil, optimizer.DefaultOptimizationPolicy(), nil, cost.NewCalculator(730))
			router := NewRouter(NewHandlerWithContext(engine, nil, scope), NewLogger(), NewHTTPMetrics(), NewAnalysisMetrics())
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/analyze", strings.NewReader(`{"namespace":"demo"}`)))
			if response.Code != http.StatusOK {
				t.Fatalf("HTTP %d: %s", response.Code, response.Body.String())
			}
			var report struct {
				Namespace string
				Workloads []analysis.WorkloadAnalysis
				Billing   *billing.CostReport
				Summary   map[string]any
			}
			if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
				t.Fatal(err)
			}
			if report.Namespace != "demo" || len(report.Workloads) != 1 || report.Billing == nil || report.Billing.TotalUSD != 24 || !report.Billing.Estimated || report.Billing.End.Sub(report.Billing.Start) != 24*time.Hour ||
				report.Summary["actualCloudCostUsd"] != float64(24) || report.Summary["monthlyizedCloudCostUsd"] != float64(730) ||
				report.Summary["currentMonthlyCostUsd"] != tc.wantModel {
				t.Fatalf("scope or monetary evidence changed: %+v", report)
			}
			if value, exists := report.Summary["costVarianceUsd"]; !exists || value != nil {
				t.Errorf("namespace variance unavailable: expected JSON null; got %v (present=%t)", value, exists)
			}
		})
	}
}
