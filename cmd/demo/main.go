// Command demo exercises the analysis API using synthetic Prometheus data.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"time"

	"cloud-efficiency-engine/internal/analysis"
	"cloud-efficiency-engine/internal/analysis/optimizer"
	"cloud-efficiency-engine/internal/analysis/resolver"
	"cloud-efficiency-engine/internal/analysis/rules"
	"cloud-efficiency-engine/internal/api"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/metrics/providers"
	"cloud-efficiency-engine/internal/pricing"
)

const (
	demoNamespace = "synthetic-demo"
	demoWorkload  = "example-api"
)

func main() {
	metrics := flag.Bool("metrics", false, "print the Prometheus exposition instead of the JSON report")
	htmlReport := flag.Bool("html", false, "print a self-contained HTML report instead of JSON")
	fromJSON := flag.Bool("from-json", false, "render an existing AnalysisReport JSON from stdin as offline HTML")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var err error
	if *fromJSON {
		if *metrics || flag.NArg() != 0 {
			err = fmt.Errorf("-from-json reads stdin and cannot be combined with -metrics or positional arguments")
		} else {
			err = renderImportedHTML(os.Stdin, os.Stdout)
		}
	} else {
		err = runDemo(ctx, os.Stdout, *metrics, *htmlReport)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// The only network listener is an ephemeral loopback fixture server. The actual
// API is exercised in-process and never binds a port or reads cloud credentials.
func run(ctx context.Context, out io.Writer, metrics bool) error {
	fixture := httptest.NewServer(http.HandlerFunc(prometheusFixture))
	defer fixture.Close()
	provider := providers.NewPrometheusProvider(fixture.URL, fixture.Client())
	engine := analysis.NewEngine(provider, provider,
		pricing.NewStaticProvider(pricing.ResourcePricing{CPUPerCoreHour: 0.04, MemoryPerGBHour: 0.005}),
		[]rules.Rule{rules.NewCPUOverprovisioningRule(), rules.NewMemoryOverprovisioningRule()},
		optimizer.DefaultOptimizationPolicy(), resolver.NewResolver(), cost.NewCalculator(730))
	analysisMetrics := api.NewAnalysisMetrics()
	router := api.NewRouter(api.NewHandler(engine, analysisMetrics),
		slog.New(slog.NewTextHandler(io.Discard, nil)), api.NewHTTPMetrics(), analysisMetrics)

	request := httptest.NewRequest(http.MethodPost, "/api/v1/analyze",
		strings.NewReader(`{"namespace":"synthetic-demo","lookbackHours":48,"stepSeconds":300}`)).WithContext(ctx)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		return fmt.Errorf("synthetic analysis failed (HTTP %d): %s", response.Code, response.Body.String())
	}
	if metrics {
		response = httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil).WithContext(ctx))
		if response.Code != http.StatusOK {
			return fmt.Errorf("metrics request failed (HTTP %d)", response.Code)
		}
	}
	_, err := io.Copy(out, response.Body)
	return err
}

func prometheusFixture(w http.ResponseWriter, r *http.Request) {
	// Constant synthetic workload totals: three pods, each requesting
	// 1000m CPU and 2 GiB memory, as in the bundled recording rules.
	values := map[string]string{
		"cpu_request_millicores": "3000",
		"cpu_usage_millicores":   "600",
		"memory_request_bytes":   "6442450944",
		"memory_usage_bytes":     "2202009600",
		"replicas":               "3",
	}
	query := r.URL.Query().Get("query")
	metric, ok := strings.CutPrefix(query, "cee_workload_")
	if !ok {
		http.Error(w, "unexpected metric", http.StatusBadRequest)
		return
	}
	metric, ok = strings.CutSuffix(metric, `{namespace="synthetic-demo"}`)
	value, found := values[metric]
	if r.Method != http.MethodGet || !ok || !found {
		http.Error(w, "unexpected query", http.StatusBadRequest)
		return
	}
	result := map[string]any{"metric": map[string]string{
		"namespace": demoNamespace, "workload": demoWorkload, "workload_kind": "Deployment",
	}}
	resultType := "vector"
	switch r.URL.Path {
	case "/api/v1/query":
		result["value"] = []any{time.Now().Unix(), value}
	case "/api/v1/query_range":
		start, startErr := strconv.ParseInt(r.URL.Query().Get("start"), 10, 64)
		end, endErr := strconv.ParseInt(r.URL.Query().Get("end"), 10, 64)
		step, stepErr := strconv.ParseInt(r.URL.Query().Get("step"), 10, 64)
		if startErr != nil || endErr != nil || stepErr != nil || start < 0 ||
			end < start || end-start > 48*3600 || step != 300 ||
			(metric != "cpu_usage_millicores" && metric != "memory_usage_bytes") {
			http.Error(w, "unexpected range query", http.StatusBadRequest)
			return
		}
		samples := make([][]any, 0, (end-start)/step+1)
		for ts := start; ts <= end; ts += step {
			samples = append(samples, []any{ts, value})
		}
		resultType = "matrix"
		result["values"] = samples
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": "success",
		"data":   map[string]any{"resultType": resultType, "result": []any{result}},
	})
}
