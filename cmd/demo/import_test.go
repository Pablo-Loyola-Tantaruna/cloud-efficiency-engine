package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func importFixture(t *testing.T) []byte {
	t.Helper()
	var data bytes.Buffer
	if err := run(context.Background(), &data, false); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestImportExistingAnalysis(t *testing.T) {
	data := importFixture(t)
	var output bytes.Buffer
	if err := renderImportedHTML(bytes.NewReader(data), &output); err != nil {
		t.Fatal(err)
	}
	page := output.String()
	for _, expected := range []string{
		"Imported, unverified input", "source timestamp", "Billing, attribution, and cluster-level recommendations are not displayed",
		"$109.50", "$78.93", "72.08%", "577", "Reported actionable flag", "reported optimizable",
	} {
		if !strings.Contains(page, expected) {
			t.Errorf("missing %q", expected)
		}
	}
	if strings.Contains(page, "Synthetic data and illustrative prices only") || strings.Contains(page, "with trusted optimization evidence") {
		t.Fatal("imported report mislabeled as synthetic")
	}
}

func TestImportRejectsMalformedOrAmbiguousReports(t *testing.T) {
	data := importFixture(t)
	cases := map[string][]byte{
		"empty":          nil,
		"array":          []byte("[]"),
		"null":           []byte("null"),
		"empty object":   []byte("{}"),
		"extra object":   append(bytes.Clone(data), []byte("{}")...),
		"trailing junk":  append(bytes.Clone(data), []byte("x")...),
		"duplicate":      append([]byte(`{"summary":null,`), bytes.TrimSpace(data)[1:]...),
		"case alias":     append([]byte(`{"SUMMARY":null,`), bytes.TrimSpace(data)[1:]...),
		"unknown":        append([]byte(`{"bogus":true,`), bytes.TrimSpace(data)[1:]...),
		"invalid utf8":   {0xff},
		"excess bytes":   bytes.Repeat([]byte(" "), maxImportBytes+1),
		"excess nesting": []byte(strings.Repeat("[", maxImportDepth+1) + strings.Repeat("]", maxImportDepth+1)),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			var output bytes.Buffer
			if err := renderImportedHTML(bytes.NewReader(data), &output); err == nil || output.Len() != 0 {
				t.Fatalf("expected failure before stdout: %v (%d bytes)", err, output.Len())
			}
		})
	}
}

func mutateImport(t *testing.T, fixture []byte, modify func(map[string]any)) []byte {
	t.Helper()
	var report map[string]any
	if err := json.Unmarshal(fixture, &report); err != nil {
		t.Fatal(err)
	}
	modify(report)
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func firstImportWorkload(report map[string]any) map[string]any {
	return report["workloads"].([]any)[0].(map[string]any)
}

func TestImportRejectsMissingAndInvalidDisplayedFields(t *testing.T) {
	fixture := importFixture(t)
	for name, change := range map[string]func(map[string]any){
		"missing summary":   func(r map[string]any) { delete(r, "summary") },
		"missing workloads": func(r map[string]any) { delete(r, "workloads") },
		"null workloads":    func(r map[string]any) { r["workloads"] = nil },
		"bad counts":        func(r map[string]any) { r["summary"].(map[string]any)["totalWorkloads"] = 2 },
		"missing cost":      func(r map[string]any) { delete(r["summary"].(map[string]any), "currentMonthlyCostUsd") },
		"null cost":         func(r map[string]any) { r["summary"].(map[string]any)["potentialSavingsUsd"] = nil },
		"bad timestamp":     func(r map[string]any) { r["generatedAt"] = "invalid" },
		"negative usage":    func(r map[string]any) { firstImportWorkload(r)["workload"].(map[string]any)["cpuUsageMillicores"] = -1 },
		"missing usage": func(r map[string]any) {
			delete(firstImportWorkload(r)["workload"].(map[string]any), "cpuUsageMillicores")
		},
		"scope mismatch":        func(r map[string]any) { r["namespace"] = "other" },
		"missing workload cost": func(r map[string]any) { delete(firstImportWorkload(r)["cost"].(map[string]any), "potentialSavingsUsd") },
		"missing samples":       func(r map[string]any) { delete(firstImportWorkload(r)["history"].(map[string]any), "memoryUsageBytes") },
		"null sample": func(r map[string]any) {
			firstImportWorkload(r)["history"].(map[string]any)["memoryUsageBytes"] = []any{nil}
		},
		"missing actionable": func(r map[string]any) {
			delete(firstImportWorkload(r)["recommendations"].([]any)[0].(map[string]any), "actionable")
		},
	} {
		t.Run(name, func(t *testing.T) {
			data := mutateImport(t, fixture, change)
			var output bytes.Buffer
			if err := renderImportedHTML(bytes.NewReader(data), &output); err == nil || output.Len() != 0 {
				t.Fatalf("expected failure before stdout: %v (%d bytes)", err, output.Len())
			}
		})
	}
}

func TestImportEscapesAndPreservesOptionalEvidence(t *testing.T) {
	data := mutateImport(t, importFixture(t), func(r map[string]any) {
		workload := firstImportWorkload(r)
		workload["workload"].(map[string]any)["name"] = "<script>alert(1)</script>&"
		delete(workload, "history")
		delete(workload, "cost")
		delete(workload["recommendations"].([]any)[0].(map[string]any), "monthlySavingsUsd")
	})
	var output bytes.Buffer
	if err := renderImportedHTML(bytes.NewReader(data), &output); err != nil {
		t.Fatal(err)
	}
	page := output.String()
	if strings.Contains(page, "<script>") || !strings.Contains(page, "&lt;script&gt;alert(1)&lt;/script&gt;&amp;") ||
		strings.Count(page, "<dd>Not available</dd>") != 2 || !strings.Contains(page, "No nonzero impact reported") {
		t.Fatal("missing escaped text or explicit unavailable evidence")
	}
}

func TestImportAcceptsEmptyInventoryWithExplicitZeros(t *testing.T) {
	data := []byte(`{"generatedAt":"2026-01-01T00:00:00Z","context":{"provider":"kubernetes","environment":"test"},"summary":{"totalWorkloads":0,"optimizableWorkloads":0,"advisoryOnlyWorkloads":0,"insufficientDataWorkloads":0,"currentMonthlyCostUsd":0,"optimizedMonthlyCostUsd":0,"potentialSavingsUsd":0,"savingsPercentage":0},"workloads":[]}`)
	var output bytes.Buffer
	if err := renderImportedHTML(bytes.NewReader(data), &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "No workloads reported") {
		t.Fatal("empty inventory not explicitly displayed")
	}
}

func TestImportRejectsAliasAndNullForDisplayedOptionalFields(t *testing.T) {
	fixture := importFixture(t)
	for name, modify := range map[string]func(map[string]any){
		"cost alias": func(r map[string]any) {
			w := firstImportWorkload(r)
			delete(w, "cost")
			w["Cost"] = map[string]any{}
		},
		"history alias": func(r map[string]any) {
			w := firstImportWorkload(r)
			delete(w, "history")
			w["History"] = map[string]any{}
		},
		"namespace alias": func(r map[string]any) {
			r["Namespace"] = r["namespace"]
			delete(r, "namespace")
		},
		"namespace null": func(r map[string]any) { r["namespace"] = nil },
		"totals alias": func(r map[string]any) {
			m := firstImportWorkload(r)["workload"].(map[string]any)
			delete(m, "resourceMetricsAreTotals")
			m["ResourceMetricsAreTotals"] = true
		},
		"savings alias": func(r map[string]any) {
			rec := firstImportWorkload(r)["recommendations"].([]any)[0].(map[string]any)
			delete(rec, "monthlySavingsUsd")
			rec["MonthlySavingsUsd"] = 7
		},
		"savings null": func(r map[string]any) {
			rec := firstImportWorkload(r)["recommendations"].([]any)[0].(map[string]any)
			rec["monthlySavingsUsd"] = nil
		},
		"source alias": func(r map[string]any) {
			rec := firstImportWorkload(r)["recommendations"].([]any)[0].(map[string]any)
			delete(rec, "savingsSource")
			rec["SavingsSource"] = "ESTIMATED"
		},
		"source null": func(r map[string]any) {
			rec := firstImportWorkload(r)["recommendations"].([]any)[0].(map[string]any)
			rec["savingsSource"] = nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			data := mutateImport(t, fixture, modify)
			var output bytes.Buffer
			if err := renderImportedHTML(bytes.NewReader(data), &output); err == nil || output.Len() != 0 {
				t.Fatalf("expected failure before stdout: %v (%d bytes)", err, output.Len())
			}
		})
	}
}

func TestImportAcceptsOmittedScopeAndExplicitZeroImpact(t *testing.T) {
	data := mutateImport(t, importFixture(t), func(r map[string]any) {
		delete(r, "namespace")
		w := firstImportWorkload(r)
		w["history"] = nil
		w["cost"] = nil
		delete(w["workload"].(map[string]any), "resourceMetricsAreTotals")
		rec := w["recommendations"].([]any)[0].(map[string]any)
		rec["monthlySavingsUsd"] = 0
		delete(rec, "savingsSource")
	})
	var output bytes.Buffer
	if err := renderImportedHTML(bytes.NewReader(data), &output); err != nil {
		t.Fatal(err)
	}
	page := output.String()
	if !strings.Contains(page, "No namespace filter reported") ||
		!strings.Contains(page, "No nonzero impact reported") ||
		strings.Count(page, "<dd>Not available</dd>") != 2 {
		t.Fatal("missing explicit absent evidence labels")
	}
}
