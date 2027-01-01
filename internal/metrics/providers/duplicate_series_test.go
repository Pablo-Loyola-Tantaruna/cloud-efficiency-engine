package providers

import (
	"strings"
	"testing"
)

func TestMergeRejectsDuplicateWorkloadSeries(t *testing.T) {
	names := []string{"CPU request", "CPU usage", "memory request", "memory usage", "replicas"}
	for i, name := range names {
		t.Run(name, func(t *testing.T) {
			first := prometheusResult{Metric: map[string]string{"namespace": "demo", "workload": "api", "source": "a"}, Value: []any{float64(1700000000), "100"}}
			second := prometheusResult{Metric: map[string]string{"namespace": "demo", "workload": "api", "source": "b"}, Value: []any{float64(1700000000), "200"}}
			for _, rows := range [][]prometheusResult{{first, second}, {second, first}} {
				var inputs [5][]prometheusResult
				inputs[i] = rows
				got, err := mergeMetrics(inputs[0], inputs[1], inputs[2], inputs[3], inputs[4])
				if err == nil || !strings.Contains(err.Error(), name) || got != nil {
					t.Errorf("expected duplicate %s rejected; got %v, %v", name, got, err)
				}
			}
		})
	}
}

func TestMergeHistoricalRejectsDuplicateWorkloadSeries(t *testing.T) {
	for i, name := range []string{"CPU history", "memory history"} {
		t.Run(name, func(t *testing.T) {
			first := prometheusRangeResult{Metric: map[string]string{"namespace": "demo", "workload": "api", "source": "a"}, Values: [][]any{{float64(1700000000), "100"}}}
			second := prometheusRangeResult{Metric: map[string]string{"namespace": "demo", "workload": "api", "source": "b"}, Values: [][]any{{float64(1700000000), "200"}}}
			for _, rows := range [][]prometheusRangeResult{{first, second}, {second, first}} {
				var inputs [2][]prometheusRangeResult
				inputs[i] = rows
				got, err := mergeHistoricalMetrics(inputs[0], inputs[1])
				if err == nil || !strings.Contains(err.Error(), name) || got != nil {
					t.Errorf("expected duplicate %s rejected; got %v, %v", name, got, err)
				}
			}
		})
	}
}

func TestMergeAllowsDistinctWorkloadIdentities(t *testing.T) {
	labels := []map[string]string{
		{"namespace": "demo", "workload": "api"},
		{"namespace": "other", "workload": "api"},
		{"namespace": "demo", "workload": "worker"},
	}
	var instant []prometheusResult
	var historical []prometheusRangeResult
	for _, label := range labels {
		instant = append(instant, prometheusResult{Metric: label, Value: []any{float64(1700000000), "100"}})
		historical = append(historical, prometheusRangeResult{Metric: label, Values: [][]any{{float64(1700000000), "100"}}})
	}
	metrics, err := mergeMetrics(instant, instant, instant, instant, instant)
	if err != nil || len(metrics) != 3 {
		t.Fatalf("distinct workloads should merge across metrics: %v, %v", metrics, err)
	}
	history, err := mergeHistoricalMetrics(historical, historical)
	if err != nil || len(history) != 3 {
		t.Fatalf("distinct workloads should merge across history: %v, %v", history, err)
	}
}
