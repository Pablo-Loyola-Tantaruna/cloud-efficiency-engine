package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"cloud-efficiency-engine/internal/analysis"
)

const maxImportBytes = 8 * 1024 * 1024
const maxImportDepth = 64

// Read only stdin, without a live analysis or remote resources. Validate the
// input before writing any HTML. Current AnalysisReport has no version field.
func renderImportedHTML(in io.Reader, out io.Writer) error {
	data, err := io.ReadAll(io.LimitReader(in, maxImportBytes+1))
	if err != nil {
		return fmt.Errorf("read report: %w", err)
	}
	if len(data) > maxImportBytes {
		return fmt.Errorf("report exceeds 8 MiB input limit")
	}
	if !utf8.Valid(data) {
		return fmt.Errorf("report must be valid UTF-8")
	}
	report, err := decodeImportedReport(data)
	if err != nil {
		return fmt.Errorf("invalid imported report: %w", err)
	}
	return renderHTML(out, report, true)
}

func decodeImportedReport(data []byte) (analysis.AnalysisReport, error) {
	var report analysis.AnalysisReport
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := readUniqueJSON(dec, 0)
	if err != nil {
		return report, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return report, fmt.Errorf("expected a single JSON object")
	}
	if err := validateImportShape(value); err != nil {
		return report, err
	}
	typed := json.NewDecoder(bytes.NewReader(data))
	typed.DisallowUnknownFields()
	if err := typed.Decode(&report); err != nil {
		return report, err
	}
	if err := validateImportValues(report); err != nil {
		return report, err
	}
	return report, nil
}

// JSON objects with repeated (including case-variant) keys are ambiguous:
// encoding/json would decode the last value into the same field.
func readUniqueJSON(dec *json.Decoder, depth int) (any, error) {
	if depth > maxImportDepth {
		return nil, fmt.Errorf("report exceeds JSON nesting limit")
	}
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		return readUniqueObject(dec, depth)
	case json.Delim('['):
		values := []any{}
		for dec.More() {
			value, err := readUniqueJSON(dec, depth+1)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		_, err := dec.Token()
		return values, err
	default:
		return token, nil
	}
}

func readUniqueObject(dec *json.Decoder, depth int) (map[string]any, error) {
	values := map[string]any{}
	seen := map[string]bool{}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		name, ok := key.(string)
		if !ok {
			return nil, fmt.Errorf("expected JSON object field")
		}
		// Report field names are ASCII. Reject exotic case-fold aliases
		// that the typed decoder might otherwise treat as canonical fields.
		for _, r := range name {
			if r > 127 {
				return nil, fmt.Errorf("report field names must be ASCII")
			}
		}
		folded := strings.ToLower(name)
		if seen[folded] {
			return nil, fmt.Errorf("duplicate JSON object field")
		}
		seen[folded] = true
		value, err := readUniqueJSON(dec, depth+1)
		if err != nil {
			return nil, err
		}
		values[name] = value
	}
	_, err := dec.Token()
	return values, err
}

func importObject(value any, path string, required ...string) (map[string]any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s must be an object", path)
	}
	for _, field := range required {
		if object[field] == nil {
			return nil, fmt.Errorf("%s.%s is required and cannot be null", path, field)
		}
	}
	return object, nil
}

// The typed decoder accepts case-insensitive field spellings even with
// DisallowUnknownFields. Required fields must already use the actual JSON
// spelling; enforce it for displayed optional fields as well, before the
// typed decoder can fill in an unchecked value.
func validateImportOptionalFields(object map[string]any, path string, allowNull bool, fields ...string) error {
	for name, value := range object {
		for _, field := range fields {
			if !strings.EqualFold(name, field) {
				continue
			}
			if name != field {
				return fmt.Errorf("%s.%s must use its canonical JSON field name", path, field)
			}
			if !allowNull && value == nil {
				return fmt.Errorf("%s.%s cannot be null", path, field)
			}
		}
	}
	return nil
}

func importArray(value any, path string) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be an array", path)
	}
	return array, nil
}

// Explicit zero values are valid, but the typed report alone cannot tell if a
// zero resulted from a missing/null JSON field. Check every displayed required
// field before typed decoding; absent optional evidence stays unavailable.
func validateImportShape(value any) error {
	root, err := importObject(value, "report", "generatedAt", "context", "summary", "workloads")
	if err != nil {
		return err
	}
	if err := validateImportOptionalFields(root, "report", false, "namespace"); err != nil {
		return err
	}
	if _, err := importObject(root["context"], "context", "provider", "environment"); err != nil {
		return err
	}
	if _, err := importObject(root["summary"], "summary", "totalWorkloads", "optimizableWorkloads", "advisoryOnlyWorkloads", "insufficientDataWorkloads", "currentMonthlyCostUsd", "optimizedMonthlyCostUsd", "potentialSavingsUsd", "savingsPercentage"); err != nil {
		return err
	}
	workloads, err := importArray(root["workloads"], "workloads")
	if err != nil {
		return err
	}
	for index, value := range workloads {
		if err := validateImportWorkloadShape(value, fmt.Sprintf("workloads[%d]", index)); err != nil {
			return err
		}
	}
	return nil
}

func validateImportWorkloadShape(value any, path string) error {
	workload, err := importObject(value, path, "workload", "status", "recommendations")
	if err != nil {
		return err
	}
	if err := validateImportOptionalFields(workload, path, true, "cost", "history"); err != nil {
		return err
	}
	metrics, err := importObject(workload["workload"], path+".workload", "namespace", "name", "type", "replicas", "cpuRequestMillicores", "cpuUsageMillicores", "memoryRequestBytes", "memoryUsageBytes")
	if err != nil {
		return err
	}
	if err := validateImportOptionalFields(metrics, path+".workload", false, "resourceMetricsAreTotals"); err != nil {
		return err
	}
	if workload["history"] != nil {
		if err := validateImportHistory(workload["history"], path+".history"); err != nil {
			return err
		}
	}
	if workload["cost"] != nil {
		if _, err := importObject(workload["cost"], path+".cost", "currentMonthlyCostUsd", "potentialSavingsUsd"); err != nil {
			return err
		}
	}
	recommendations, err := importArray(workload["recommendations"], path+".recommendations")
	if err != nil {
		return err
	}
	for index, value := range recommendations {
		recPath := fmt.Sprintf("%s.recommendations[%d]", path, index)
		rec, err := importObject(value, recPath, "rule", "workload", "description", "severity", "confidence", "actionable")
		if err != nil {
			return err
		}
		if err := validateImportOptionalFields(rec, recPath, false, "monthlySavingsUsd", "savingsSource"); err != nil {
			return err
		}
	}
	return nil
}

func validateImportHistory(value any, path string) error {
	history, err := importObject(value, path, "namespace", "name")
	if err != nil {
		return err
	}
	for _, field := range []string{"cpuUsageMillicores", "memoryUsageBytes"} {
		samples, exists := history[field]
		if !exists {
			return fmt.Errorf("%s.%s is required", path, field)
		}
		if samples == nil { // nil slices encode as null in current reports.
			continue
		}
		array, err := importArray(samples, path+"."+field)
		if err != nil {
			return err
		}
		for _, sample := range array {
			if _, err := importObject(sample, path+"."+field+" sample", "timestamp", "value"); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateImportValues(report analysis.AnalysisReport) error {
	s := report.Summary
	if report.GeneratedAt.IsZero() || strings.TrimSpace(string(report.Context.Provider)) == "" {
		return fmt.Errorf("generatedAt and provider must be present")
	}
	if s.TotalWorkloads != len(report.Workloads) || s.OptimizableWorkloads < 0 || s.OptimizableWorkloads > s.TotalWorkloads ||
		s.AdvisoryOnlyWorkloads < 0 || s.AdvisoryOnlyWorkloads > s.TotalWorkloads-s.OptimizableWorkloads ||
		s.InsufficientDataWorkloads < 0 || s.InsufficientDataWorkloads > s.TotalWorkloads {
		return fmt.Errorf("summary workload counts are inconsistent")
	}
	if s.CurrentMonthlyCostUSD < 0 || s.OptimizedMonthlyCostUSD < 0 || s.PotentialSavingsUSD < 0 || s.PotentialSavingsUSD > s.CurrentMonthlyCostUSD ||
		s.SavingsPercentage < 0 || s.SavingsPercentage > 100 {
		return fmt.Errorf("summary modeled costs or savings percentage out of range")
	}
	for index, entry := range report.Workloads {
		w := entry.Workload
		if strings.TrimSpace(w.Name) == "" || strings.TrimSpace(string(w.Type)) == "" ||
			(report.Namespace != "" && w.Namespace != report.Namespace) || w.Replicas < 0 ||
			w.CPURequestMillicores < 0 || w.CPUUsageMillicores < 0 || w.MemoryRequestBytes < 0 || w.MemoryUsageBytes < 0 {
			return fmt.Errorf("workloads[%d] contains invalid or out-of-scope metrics", index)
		}
		if entry.Status != analysis.WorkloadAnalysisStatusAnalyzed && entry.Status != analysis.WorkloadAnalysisStatusInsufficientData {
			return fmt.Errorf("workloads[%d] has an unsupported status", index)
		}
		if entry.Cost != nil && (entry.Cost.CurrentMonthlyCostUSD < 0 || entry.Cost.PotentialSavingsUSD < 0 || entry.Cost.PotentialSavingsUSD > entry.Cost.CurrentMonthlyCostUSD) {
			return fmt.Errorf("workloads[%d] contains invalid modeled costs", index)
		}
		for _, rec := range entry.Recommendations {
			if strings.TrimSpace(rec.Rule) == "" || strings.TrimSpace(string(rec.Confidence)) == "" ||
				strings.TrimSpace(string(rec.Severity)) == "" || rec.MonthlySavingsUSD < 0 {
				return fmt.Errorf("workloads[%d] contains invalid recommendation details", index)
			}
		}
	}
	return nil
}
