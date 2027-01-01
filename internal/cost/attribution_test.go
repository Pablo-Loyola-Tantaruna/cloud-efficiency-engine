package cost

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"cloud-efficiency-engine/internal/domain"
)

func TestCostAttributor_ShouldAllocateClusterCost(
	t *testing.T,
) {

	attributor :=
		NewCostAttributor()

	workloads :=
		[]domain.WorkloadMetrics{
			{
				Namespace: "payments",

				Name: "api",

				Replicas: 1,

				CPURequestMillicores: 1000,

				MemoryRequestBytes: 4 * 1024 * 1024 * 1024,
			},
		}

	report, err :=
		attributor.Attribute(
			workloads,
			ClusterCapacity{
				CPUCapacityMillicores: 4000,

				MemoryCapacityBytes: 16 * 1024 * 1024 * 1024,

				MonthlyCostUSD: 400,
			},
		)

	if err != nil {

		t.Fatalf(
			"expected no error, got %v",
			err,
		)
	}

	if len(report.Workloads) != 1 {

		t.Fatalf(
			"expected 1 workload, got %d",
			len(report.Workloads),
		)
	}

	allocation :=
		report.Workloads[0]

	if allocation.Workload !=
		"payments/api" {

		t.Fatalf(
			"unexpected workload: %s",
			allocation.Workload,
		)
	}

	if allocation.CPUAllocationPercentage !=
		25 {

		t.Fatalf(
			"expected CPU allocation 25%%, got %f",
			allocation.CPUAllocationPercentage,
		)
	}

	if allocation.MemoryAllocationPercentage !=
		25 {

		t.Fatalf(
			"expected memory allocation 25%%, got %f",
			allocation.MemoryAllocationPercentage,
		)
	}

	if allocation.MonthlyCostUSD !=
		100 {

		t.Fatalf(
			"expected monthly cost 100, got %f",
			allocation.MonthlyCostUSD,
		)
	}
}

func TestCostAttributor_ShouldCalculateUnallocatedCost(
	t *testing.T,
) {

	attributor :=
		NewCostAttributor()

	workloads :=
		[]domain.WorkloadMetrics{
			{
				Namespace: "payments",

				Name: "api",

				Replicas: 1,

				CPURequestMillicores: 500,

				MemoryRequestBytes: 2 * 1024 * 1024 * 1024,
			},
		}

	report, err :=
		attributor.Attribute(
			workloads,
			ClusterCapacity{
				CPUCapacityMillicores: 4000,

				MemoryCapacityBytes: 16 * 1024 * 1024 * 1024,

				MonthlyCostUSD: 400,
			},
		)

	if err != nil {

		t.Fatalf(
			"expected no error, got %v",
			err,
		)
	}

	if report.AllocatedCostUSD !=
		50 {

		t.Fatalf(
			"expected allocated cost 50, got %f",
			report.AllocatedCostUSD,
		)
	}

	if report.UnallocatedCostUSD !=
		350 {

		t.Fatalf(
			"expected unallocated cost 350, got %f",
			report.UnallocatedCostUSD,
		)
	}
}

func TestNewCostAttributorWithWeights_ShouldRejectInvalidWeights(
	t *testing.T,
) {

	_, err :=
		NewCostAttributorWithWeights(
			AllocationWeights{
				CPU:    0.8,
				Memory: 0.8,
			},
		)

	if err == nil {

		t.Fatal(
			"expected error",
		)
	}
}

func TestNewCostAttributorWithWeights_ShouldAcceptValidWeights(
	t *testing.T,
) {

	attributor, err :=
		NewCostAttributorWithWeights(
			AllocationWeights{
				CPU:    0.7,
				Memory: 0.3,
			},
		)

	if err != nil {

		t.Fatalf(
			"expected no error, got %v",
			err,
		)
	}

	if attributor == nil {

		t.Fatal(
			"expected attributor",
		)
	}
}

func TestCostAttributor_ShouldRejectInvalidCluster(
	t *testing.T,
) {

	attributor :=
		NewCostAttributor()

	_, err :=
		attributor.Attribute(
			nil,
			ClusterCapacity{
				CPUCapacityMillicores: 0,

				MemoryCapacityBytes: 1024,

				MonthlyCostUSD: 100,
			},
		)

	if err == nil {

		t.Fatal(
			"expected error",
		)
	}
}

func TestCostAttributorRejectsObservedDemandBeyondCapacity(t *testing.T) {
	const gib int64 = 1024 * 1024 * 1024
	cluster := ClusterCapacity{CPUCapacityMillicores: 4000, MemoryCapacityBytes: 16 * gib, MonthlyCostUSD: 400}
	demand := func(name string, cpu, mem int64) domain.WorkloadMetrics {
		return domain.WorkloadMetrics{Namespace: "demo", Name: name, ResourceMetricsAreTotals: true, CPURequestMillicores: cpu, MemoryRequestBytes: mem}
	}
	maxCluster := cluster
	maxCluster.CPUCapacityMillicores = math.MaxInt64
	maxMemoryCluster := cluster
	maxMemoryCluster.MemoryCapacityBytes = math.MaxInt64
	cases := []struct {
		name      string
		cluster   ClusterCapacity
		workloads []domain.WorkloadMetrics
		weights   AllocationWeights
		want      string
	}{
		{"both resources", cluster, []domain.WorkloadMetrics{demand("a", 3000, 12*gib), demand("b", 3000, 12*gib)}, AllocationWeights{CPU: .5, Memory: .5}, "CPU"},
		{"CPU only", cluster, []domain.WorkloadMetrics{demand("a", 2500, 2*gib), demand("b", 2000, 2*gib)}, AllocationWeights{CPU: .5, Memory: .5}, "CPU"},
		{"memory only", cluster, []domain.WorkloadMetrics{demand("a", 1000, 10*gib), demand("b", 1000, 8*gib)}, AllocationWeights{CPU: .5, Memory: .5}, "memory"},
		{"negative cannot offset", cluster, []domain.WorkloadMetrics{demand("negative", -2000, -8*gib), demand("a", 3000, 12*gib), demand("b", 3000, 12*gib)}, AllocationWeights{CPU: .5, Memory: .5}, "CPU"},
		{"zero CPU weight", cluster, []domain.WorkloadMetrics{demand("a", 4001, 1*gib)}, AllocationWeights{CPU: 0, Memory: 1}, "CPU"},
		{"zero memory weight", cluster, []domain.WorkloadMetrics{demand("a", 1, 17*gib)}, AllocationWeights{CPU: 1, Memory: 0}, "memory"},
		{"CPU integer overflow", maxCluster, []domain.WorkloadMetrics{demand("a", math.MaxInt64-1, 1), demand("b", 2, 1)}, AllocationWeights{CPU: .5, Memory: .5}, "CPU"},
		{"memory integer overflow", maxMemoryCluster, []domain.WorkloadMetrics{demand("a", 1, math.MaxInt64-1), demand("b", 1, 2)}, AllocationWeights{CPU: .5, Memory: .5}, "memory"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			attributor, err := NewCostAttributorWithWeights(tc.weights)
			if err != nil {
				t.Fatal(err)
			}
			report, err := attributor.Attribute(tc.workloads, tc.cluster)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !reflect.DeepEqual(report, AttributionReport{}) {
				t.Fatalf("expected capacity mismatch and no report, got %#v, %v", report, err)
			}
		})
	}
}
func TestCostAttributorAcceptsExactCapacity(t *testing.T) {
	const gib int64 = 1024 * 1024 * 1024
	report, err := NewCostAttributor().Attribute([]domain.WorkloadMetrics{{Name: "a", Replicas: 1, CPURequestMillicores: 2000, MemoryRequestBytes: 8 * gib}, {Name: "b", Replicas: 1, CPURequestMillicores: 2000, MemoryRequestBytes: 8 * gib}}, ClusterCapacity{CPUCapacityMillicores: 4000, MemoryCapacityBytes: 16 * gib, MonthlyCostUSD: 400})
	if err != nil || len(report.Workloads) != 2 || report.AllocatedCostUSD != 400 || report.UnallocatedCostUSD != 0 {
		t.Fatalf("exact capacity: %#v / %v", report, err)
	}
}
