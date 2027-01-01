package cost

import (
	"math"
	"testing"

	"cloud-efficiency-engine/internal/domain"
)

func TestCostAttributionUsesTotalWorkloadRequests(t *testing.T) {
	const gib int64 = 1024 * 1024 * 1024
	cluster := ClusterCapacity{CPUCapacityMillicores: 4000, MemoryCapacityBytes: 16 * gib, MonthlyCostUSD: 400}
	tests := []struct {
		name                             string
		replicas                         int
		totals                           bool
		cpu, memory, wantCPU, wantMemory int64
		wantCost                         float64
	}{
		{"three per replica", 3, false, 1000, 4 * gib, 3000, 12 * gib, 300},
		{"already aggregated", 3, true, 3000, 12 * gib, 3000, 12 * gib, 300},
		{"aggregate zero desired", 0, true, 3000, 12 * gib, 3000, 12 * gib, 300},
		{"one replica", 1, false, 1000, 4 * gib, 1000, 4 * gib, 100},
		{"scaled to zero", 0, false, 1000, 4 * gib, 0, 0, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			workload := domain.WorkloadMetrics{Name: "api", Namespace: "payments", Replicas: tc.replicas, ResourceMetricsAreTotals: tc.totals, CPURequestMillicores: tc.cpu, MemoryRequestBytes: tc.memory}
			report, err := NewCostAttributor().Attribute([]domain.WorkloadMetrics{workload}, cluster)
			if err != nil || len(report.Workloads) != 1 {
				t.Fatalf("allocation failed: %+v, %v", report, err)
			}
			allocation := report.Workloads[0]
			if allocation.CPURequestMillicores != tc.wantCPU || allocation.MemoryRequestBytes != tc.wantMemory || allocation.CPUAllocationPercentage != tc.wantCost/4 || allocation.MemoryAllocationPercentage != tc.wantCost/4 || allocation.MonthlyCostUSD != tc.wantCost || allocation.AllocatedCostUSD != tc.wantCost || report.AllocatedCostUSD != tc.wantCost || report.UnallocatedCostUSD != 400-tc.wantCost {
				t.Fatalf("expected %dm / %d bytes, $%.2f allocated and $%.2f unallocated; got %+v, totals %.2f/%.2f", tc.wantCPU, tc.wantMemory, tc.wantCost, 400-tc.wantCost, allocation, report.AllocatedCostUSD, report.UnallocatedCostUSD)
			}
		})
	}
}

func TestCostAttributionRejectsInvalidReplicaTotals(t *testing.T) {
	cluster := ClusterCapacity{CPUCapacityMillicores: 4000, MemoryCapacityBytes: 16 * 1024 * 1024 * 1024, MonthlyCostUSD: 400}
	for _, workload := range []domain.WorkloadMetrics{
		{Name: "cpu", Replicas: 2, CPURequestMillicores: math.MaxInt64, MemoryRequestBytes: 1},
		{Name: "memory", Replicas: 2, CPURequestMillicores: 1, MemoryRequestBytes: math.MaxInt64},
		{Name: "negative replicas", Replicas: -1, CPURequestMillicores: 1, MemoryRequestBytes: 1},
		{Name: "CPU underflow", Replicas: 2, CPURequestMillicores: math.MinInt64, MemoryRequestBytes: 1},
		{Name: "memory underflow", Replicas: 2, CPURequestMillicores: 1, MemoryRequestBytes: math.MinInt64},
	} {
		t.Run(workload.Name, func(t *testing.T) {
			report, err := NewCostAttributor().Attribute([]domain.WorkloadMetrics{{Name: "valid", Replicas: 1, CPURequestMillicores: 1, MemoryRequestBytes: 1}, workload}, cluster)
			if err == nil || len(report.Workloads) != 0 {
				t.Fatalf("expected no partial attribution for invalid totals, got %+v, %v", report, err)
			}
		})
	}
}
