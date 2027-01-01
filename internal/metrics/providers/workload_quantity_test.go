package providers

import (
	"strconv"
	"testing"
)

func quantityResult(value string) prometheusResult {
	return prometheusResult{
		Metric: map[string]string{"namespace": "demo", "workload": "api"},
		Value:  []any{float64(1700000000), value},
	}
}

func TestMergeRejectsInvalidInstantQuantity(t *testing.T) {
	for idx, name := range []string{"CPU request", "CPU usage", "memory request", "memory usage", "replicas"} {
		t.Run(name, func(t *testing.T) {
			values := []string{"-1", "-0.5", "NaN", "+Inf", "-Inf", "1e20", "9223372036854775808"}
			if idx == 4 {
				values = append(values, "1.5", "0.5")
				if strconv.IntSize == 32 {
					values = append(values, "2147483648")
				}
			}
			for _, value := range values {
				t.Run(value, func(t *testing.T) {
					var inputs [5][]prometheusResult
					inputs[idx] = []prometheusResult{quantityResult(value)}
					got, err := mergeMetrics(inputs[0], inputs[1], inputs[2], inputs[3], inputs[4])
					if err == nil || got != nil {
						t.Errorf("invalid quantity accepted: %v, err=%v", got, err)
					}
				})
			}
		})
	}
}

func TestMergePreservesValidResourceQuantity(t *testing.T) {
	got, err := mergeMetrics(
		[]prometheusResult{quantityResult("1000.75")},
		[]prometheusResult{quantityResult("0.25")},
		[]prometheusResult{quantityResult("9223372036854774784")},
		[]prometheusResult{quantityResult("0")},
		[]prometheusResult{quantityResult("0")},
	)
	if err != nil || len(got) != 1 {
		t.Fatalf("valid quantity rejected: %v, err=%v", got, err)
	}
	w := got[0]
	if w.CPURequestMillicores != 1000 || w.CPUUsageMillicores != 0 ||
		w.MemoryRequestBytes != 9223372036854774784 || w.MemoryUsageBytes != 0 ||
		w.Replicas != 0 {
		t.Fatalf("unexpected quantities: %+v", w)
	}
}

func TestGenericPrometheusValueRetainsSignedFloat(t *testing.T) {
	got, err := parsePrometheusValue(quantityResult("-2.5").Value)
	if err != nil || got != -2.5 {
		t.Fatalf("generic scalar parser changed: %v, %v", got, err)
	}
}
