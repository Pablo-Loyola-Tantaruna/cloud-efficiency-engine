package analysis

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"cloud-efficiency-engine/internal/billing"
	"cloud-efficiency-engine/internal/cost"
	"cloud-efficiency-engine/internal/domain"
)

func TestScopedReportAttributesPerReplicaRequests(t *testing.T) {
	const gib int64 = 1024 * 1024 * 1024
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	bill := &billing.CostReport{Scope: billing.ScopeCluster, Provider: domain.CloudProviderAWS, Start: start, End: start.Add(730 * time.Hour), Currency: "USD", TotalUSD: 400}
	engine := &Engine{costAttributor: cost.NewCostAttributor()}
	ctx := domain.AnalysisContext{Provider: domain.CloudProviderAWS}
	for _, aggregated := range []bool{false, true} {
		name := "per replica"
		if aggregated {
			name = "already aggregated"
		}
		t.Run(name, func(t *testing.T) {
			workload := domain.WorkloadMetrics{Name: "api", Namespace: "payments", Replicas: 3, ResourceMetricsAreTotals: aggregated, CPURequestMillicores: 1000, MemoryRequestBytes: 4 * gib}
			if aggregated {
				workload.CPURequestMillicores *= 3
				workload.MemoryRequestBytes *= 3
			}
			attribution, err := engine.calculateAttribution(context.Background(), ctx, []domain.WorkloadMetrics{workload}, bill, &attributionCapacityProviderMock{})
			if err != nil {
				t.Fatal(err)
			}
			report := AnalysisReport{Namespace: "payments", Context: ctx, Attribution: &attribution, Billing: bill}
			data, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			var decoded struct {
				Attribution *cost.AttributionReport `json:"attribution"`
			}
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatal(err)
			}
			if decoded.Attribution == nil || len(decoded.Attribution.Workloads) != 1 {
				t.Fatalf("missing attribution: %s", data)
			}
			allocated := decoded.Attribution.Workloads[0]
			if allocated.CPURequestMillicores != 3000 || allocated.MemoryRequestBytes != 12*gib || allocated.AllocatedCostUSD != 300 || decoded.Attribution.UnallocatedCostUSD != 100 {
				t.Fatalf("wrong attributed workload totals: %+v", decoded.Attribution)
			}
		})
	}
}
