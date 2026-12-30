package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"cloud-efficiency-engine/internal/analysis"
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
