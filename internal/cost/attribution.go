package cost

import (
	"errors"
	"fmt"
	"math"
	"time"

	"cloud-efficiency-engine/internal/domain"
)

// ErrCPUCapacityMismatch indicates observed positive CPU demand exceeds cluster capacity.
var ErrCPUCapacityMismatch = errors.New("observed CPU requests exceed cluster capacity; cost attribution is unavailable")

// ErrMemoryCapacityMismatch indicates observed positive memory demand exceeds cluster capacity.
var ErrMemoryCapacityMismatch = errors.New("observed memory requests exceed cluster capacity; cost attribution is unavailable")

type ClusterCapacity struct {
	CPUCapacityMillicores int64 `json:"cpuCapacityMillicores"`

	MemoryCapacityBytes int64 `json:"memoryCapacityBytes"`

	NodeCount int64 `json:"nodeCount"`

	MonthlyCostUSD float64 `json:"monthlyCostUsd"`

	PricingSource PricingSource `json:"pricingSource,omitempty"`

	NodeGroups []NodeGroupCapacity `json:"nodeGroups,omitempty"`
}

type NodeGroupCapacity struct {
	Name string `json:"name"`

	MachineType string `json:"machineType,omitempty"`

	CPUCapacityMillicores int64 `json:"cpuCapacityMillicores"`

	MemoryCapacityBytes int64 `json:"memoryCapacityBytes"`

	NodeCount int64 `json:"nodeCount"`

	MonthlyCostUSD float64 `json:"monthlyCostUsd"`

	HourlyCostUSD float64 `json:"hourlyCostUsd,omitempty"`

	PricingSource PricingSource `json:"pricingSource,omitempty"`
}

type AllocationWeights struct {
	CPU float64

	Memory float64
}

type WorkloadCostAllocation struct {
	Workload string `json:"workload"`

	Namespace string `json:"namespace"`

	// Requests are totals across the workload, regardless of source units.
	CPURequestMillicores int64 `json:"cpuRequestMillicores"`

	MemoryRequestBytes int64 `json:"memoryRequestBytes"`

	CPUAllocationPercentage float64 `json:"cpuAllocationPercentage"`

	MemoryAllocationPercentage float64 `json:"memoryAllocationPercentage"`

	AllocatedCostUSD float64 `json:"allocatedCostUsd"`

	MonthlyCostUSD float64 `json:"monthlyCostUsd"`
}

// AttributionCostBasis identifies whether the monetary allocation has cluster-specific evidence.
type AttributionCostBasis string

const (
	CostBasisUnavailable    AttributionCostBasis = "UNAVAILABLE"
	CostBasisClusterPrice   AttributionCostBasis = "CLUSTER_PRICE"
	CostBasisClusterBilling AttributionCostBasis = "CLUSTER_BILLING"
)

type AttributionReport struct {
	// UNAVAILABLE means numeric monetary fields are placeholders, not observed zero costs.
	CostBasis AttributionCostBasis `json:"costBasis,omitempty"`

	GeneratedAt time.Time `json:"generatedAt"`

	Cluster ClusterCapacity `json:"cluster"`

	Workloads []WorkloadCostAllocation `json:"workloads"`

	AllocatedCostUSD float64 `json:"allocatedCostUsd"`

	UnallocatedCostUSD float64 `json:"unallocatedCostUsd"`
}

func (report AttributionReport) HasKnownCostBasis() bool {
	return report.CostBasis == CostBasisClusterPrice || report.CostBasis == CostBasisClusterBilling
}

type CostAttributor struct {
	weights AllocationWeights
}

func NewCostAttributor() *CostAttributor {

	return &CostAttributor{
		weights: AllocationWeights{
			CPU:    0.5,
			Memory: 0.5,
		},
	}
}

func NewCostAttributorWithWeights(
	weights AllocationWeights,
) (*CostAttributor, error) {

	if weights.CPU < 0 ||
		weights.Memory < 0 {

		return nil,
			fmt.Errorf(
				"allocation weights must not be negative",
			)
	}

	if math.Abs(
		(weights.CPU+
			weights.Memory)-
			1,
	) > 0.000001 {

		return nil,
			fmt.Errorf(
				"allocation weights must sum to 1",
			)
	}

	return &CostAttributor{
		weights: weights,
	}, nil
}

func (a *CostAttributor) Attribute(
	workloads []domain.WorkloadMetrics,
	cluster ClusterCapacity,
) (AttributionReport, error) {

	if cluster.CPUCapacityMillicores <= 0 {

		return AttributionReport{},
			fmt.Errorf(
				"cluster CPU capacity must be greater than zero",
			)
	}

	if cluster.MemoryCapacityBytes <= 0 {

		return AttributionReport{},
			fmt.Errorf(
				"cluster memory capacity must be greater than zero",
			)
	}

	if cluster.MonthlyCostUSD < 0 || math.IsNaN(cluster.MonthlyCostUSD) || math.IsInf(cluster.MonthlyCostUSD, 0) {

		return AttributionReport{},
			fmt.Errorf(
				"cluster monthly cost must be finite and nonnegative",
			)
	}

	report :=
		AttributionReport{
			GeneratedAt: time.Now().UTC(),

			Cluster: cluster,

			Workloads: make(
				[]WorkloadCostAllocation,
				0,
				len(workloads),
			),
		}

	report.CostBasis = CostBasisUnavailable
	if cluster.MonthlyCostUSD > 0 {
		report.CostBasis = CostBasisClusterPrice
	}
	var observedCPU, observedMemory int64
	for _, workload := range workloads {
		cpuRequest, memoryRequest, err := TotalWorkloadRequests(workload)
		if err != nil {
			return AttributionReport{}, err
		}

		// Negative inputs already allocate zero; they cannot offset positive
		// demand or hide a mismatch between the inventory and capacity.
		cpuDemand := max(int64(0), cpuRequest)
		memoryDemand := max(int64(0), memoryRequest)
		if cpuDemand > cluster.CPUCapacityMillicores-observedCPU {
			return AttributionReport{}, ErrCPUCapacityMismatch
		}
		if memoryDemand > cluster.MemoryCapacityBytes-observedMemory {
			return AttributionReport{}, ErrMemoryCapacityMismatch
		}
		observedCPU += cpuDemand
		observedMemory += memoryDemand

		cpuPercentage :=
			allocationPercentage(
				cpuRequest,
				cluster.CPUCapacityMillicores,
			)

		memoryPercentage :=
			allocationPercentage(
				memoryRequest,
				cluster.MemoryCapacityBytes,
			)

		cpuCost :=
			cluster.MonthlyCostUSD *
				(cpuPercentage / 100)

		memoryCost :=
			cluster.MonthlyCostUSD *
				(memoryPercentage / 100)

		allocatedCost :=
			a.weights.CPU*cpuCost +
				a.weights.Memory*memoryCost

		allocation :=
			WorkloadCostAllocation{
				Workload: workloadKey(
					workload,
				),

				Namespace: workload.Namespace,

				CPURequestMillicores: cpuRequest,

				MemoryRequestBytes: memoryRequest,

				CPUAllocationPercentage: round(
					cpuPercentage,
				),

				MemoryAllocationPercentage: round(
					memoryPercentage,
				),

				AllocatedCostUSD: round(
					allocatedCost,
				),

				MonthlyCostUSD: round(
					allocatedCost,
				),
			}

		report.Workloads =
			append(
				report.Workloads,
				allocation,
			)

		report.AllocatedCostUSD +=
			allocatedCost
	}

	report.AllocatedCostUSD =
		round(
			report.AllocatedCostUSD,
		)

	report.UnallocatedCostUSD =
		round(
			math.Max(
				0,
				cluster.MonthlyCostUSD-
					report.AllocatedCostUSD,
			),
		)

	return report, nil
}

// TotalWorkloadRequests matches the cost calculator's per-replica versus observed-total contract.
// A per-replica request with zero replicas consumes no cluster capacity.
func TotalWorkloadRequests(workload domain.WorkloadMetrics) (int64, int64, error) {
	multiplier := int64(resourceQuantityMultiplier(workload))
	if multiplier < 0 {
		return 0, 0, fmt.Errorf("workload %q replica count must not be negative", workloadKey(workload))
	}
	if multiplier == 0 {
		return 0, 0, nil
	}
	cpu, memory := workload.CPURequestMillicores, workload.MemoryRequestBytes
	if cpu > math.MaxInt64/multiplier || cpu < math.MinInt64/multiplier || memory > math.MaxInt64/multiplier || memory < math.MinInt64/multiplier {
		return 0, 0, fmt.Errorf("workload %q total resource requests exceed int64", workloadKey(workload))
	}
	return cpu * multiplier, memory * multiplier, nil
}

func allocationPercentage(
	value int64,
	capacity int64,
) float64 {

	if value <= 0 ||
		capacity <= 0 {

		return 0
	}

	return float64(value) /
		float64(capacity) *
		100
}
