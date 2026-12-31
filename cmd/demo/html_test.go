package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"cloud-efficiency-engine/internal/analysis"
	"cloud-efficiency-engine/internal/domain"
)

func TestDemoHTML(t *testing.T) {
	var encoded, output bytes.Buffer
	if err := runDemo(context.Background(), &encoded, false, false); err != nil {
		t.Fatal(err)
	}
	var report analysis.AnalysisReport
	if err := json.Unmarshal(encoded.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Workloads) != 1 || report.Workloads[0].History == nil || report.Summary.CurrentMonthlyCostUSD != 109.50 || report.Summary.PotentialSavingsUSD <= 0 {
		t.Fatalf("unexpected fixture: %+v", report.Summary)
	}
	if err := runDemo(context.Background(), &output, false, true); err != nil {
		t.Fatal(err)
	}
	page := output.String()
	workload := report.Workloads[0]
	expected := []string{
		"<!DOCTYPE html>", "Synthetic data", "not actual cloud bills", "No actions were executed", "partial workload inventory",
		report.Namespace, workload.Workload.Name, workload.Status,
		fmt.Sprintf("$%.2f", report.Summary.CurrentMonthlyCostUSD),
		fmt.Sprintf("$%.2f", report.Summary.OptimizedMonthlyCostUSD),
		fmt.Sprintf("$%.2f (%.2f%%)", report.Summary.PotentialSavingsUSD, report.Summary.SavingsPercentage),
		"Workload totals across observed pods", "3000 / 600", "6442450944 / 2202009600",
		fmt.Sprintf("CPU: %d; memory: %d", len(workload.History.CPUUsageMillicores), len(workload.History.MemoryUsageBytes)),
	}
	for _, rec := range workload.Recommendations {
		expected = append(expected, rec.Rule, string(rec.Confidence)+" / "+string(rec.Severity), fmt.Sprintf("$%.2f", rec.MonthlySavingsUSD))
	}
	for _, want := range expected {
		if !strings.Contains(page, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, unwanted := range []string{"<script", "src=", "href=", "@import", "url("} {
		if strings.Contains(page, unwanted) {
			t.Errorf("unexpected external resource or code: %q", unwanted)
		}
	}
	// The inline stylesheet is authorized only by its exact hash.
	_, style, ok := strings.Cut(page, "<style>")
	css, _, closed := strings.Cut(style, "</style>")
	hash := sha256.Sum256([]byte(css))
	if !ok || !closed || !strings.Contains(page, "sha256-"+base64.StdEncoding.EncodeToString(hash[:])) {
		t.Error("stylesheet CSP hash does not match rendered CSS")
	}
}

func TestDemoHTMLFlags(t *testing.T) {
	var output bytes.Buffer
	if err := runDemo(context.Background(), &output, true, true); err == nil || output.Len() != 0 {
		t.Fatalf("conflicting flags should fail without stdout: %v (%d bytes)", err, output.Len())
	}
	if err := runDemo(context.Background(), &output, true, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "\ncee_analysis_total 1\n") {
		t.Fatal("metrics format no longer exposes analysis counter")
	}
}

func TestDemoHTMLEscapesAndHandlesMissingEvidence(t *testing.T) {
	hostile := "<script>alert(1)</script>&"
	report := analysis.AnalysisReport{
		Namespace: hostile,
		Workloads: []analysis.WorkloadAnalysis{{
			Workload:        domain.WorkloadMetrics{Name: hostile},
			Recommendations: []domain.Recommendation{{Rule: hostile, Description: hostile}},
		}},
	}
	var output bytes.Buffer
	if err := renderDemoHTML(&output, report); err != nil {
		t.Fatal(err)
	}
	page := output.String()
	if strings.Contains(page, hostile) || strings.Contains(page, "<script>") || !strings.Contains(page, "&lt;script&gt;alert(1)&lt;/script&gt;&amp;") {
		t.Fatal("report text was not safely escaped")
	}
	if strings.Count(page, "<dd>Not available</dd>") != 2 {
		t.Fatal("missing cost and history were not explicitly reported")
	}
}
