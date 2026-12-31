package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cloud-efficiency-engine/internal/domain"
)

func TestFinOpsHandler_ActionPlanTargetsMustNotOverlap(t *testing.T) {
	t.Parallel()

	node := newTestAction()
	workload := node
	workload.Type = domain.ActionRightsizeWorkloadCPU
	workload.NodeGroup = ""
	workload.Workload = "payments/api"
	workload.WorkloadType = domain.WorkloadDeployment
	workload.Container = "app"
	implicit := workload
	implicit.Container = " "
	memory := workload
	memory.Type = domain.ActionRightsizeWorkloadMemory

	for _, tc := range []struct {
		name  string
		first domain.Action
		edit  func(*domain.Action)
		allow bool
	}{
		{"same node group", node, func(*domain.Action) {}, false},
		{"conflicting node group", node, func(a *domain.Action) { a.DesiredValue = 4 }, false},
		{"different node group", node, func(a *domain.Action) { a.NodeGroup = "batch" }, true},
		{"same CPU target", workload, func(*domain.Action) {}, false},
		{"same CPU target slash alias", workload, func(a *domain.Action) {
			a.Workload = "/payments/api/"
			a.Container = " app "
		}, false},
		{"explicit then implicit container", workload, func(a *domain.Action) { a.Container = "" }, false},
		{"implicit then explicit container", implicit, func(a *domain.Action) { a.Container = "app" }, false},
		{"both implicit containers", implicit, func(a *domain.Action) { a.Container = "" }, false},
		{"same memory target", memory, func(*domain.Action) {}, false},
		{"different explicit containers", workload, func(a *domain.Action) { a.Container = "sidecar" }, true},
		{"different resource dimensions", workload, func(a *domain.Action) { a.Type = domain.ActionRightsizeWorkloadMemory }, true},
		{"different workload types", workload, func(a *domain.Action) { a.WorkloadType = domain.WorkloadStatefulSet }, true},
		{"different namespaces", workload, func(a *domain.Action) { a.Workload = "batch/api" }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler, plans, _ := newTestFinOpsHandler()
			mux := http.NewServeMux()
			handler.Register(mux)
			first := tc.first
			second := first
			second.ID = "action-2"
			tc.edit(&second)
			payload := map[string]any{"provider": "aws", "cluster": "cluster-1", "actions": []domain.Action{first, second}}
			body, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/action-plans", bytes.NewReader(body)))
			if tc.allow {
				if rec.Code != http.StatusCreated || len(plans.plans) != 1 {
					t.Fatalf("distinct targets must be accepted: %d %s", rec.Code, rec.Body.String())
				}
				for _, p := range plans.plans {
					if p.TotalMonthlySavingsUSD != 200 || p.TotalAnnualizedSavingsUSD != 2400 {
						t.Fatalf("unexpected savings: %+v", p)
					}
				}
				return
			}
			if rec.Code != http.StatusBadRequest || len(plans.plans) != 0 {
				t.Fatalf("overlapping targets must not be persisted: status %d, plans %d; %s", rec.Code, len(plans.plans), rec.Body.String())
			}
			var response ErrorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if response.Code != ErrCodeInvalidRequest || !strings.Contains(response.Message, "overlapping action target") {
				t.Fatalf("unexpected error: %+v", response)
			}
		})
	}
}

func TestFinOpsHandler_DryRunRejectsStoredOverlappingTargets(t *testing.T) {
	t.Parallel()
	handler, plans, _ := newTestFinOpsHandler()
	mux := http.NewServeMux()
	handler.Register(mux)
	plan := newTestPlan(t)
	plan.Status = domain.ActionPlanReadyToApply
	second := plan.Actions[0]
	second.ID = "action-2"
	plan.Actions = append(plan.Actions, second)
	plan.TotalMonthlySavingsUSD *= 2
	plan.TotalAnnualizedSavingsUSD *= 2
	plans.plans[plan.ID] = plan
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/action-plans/"+plan.ID+"/dry-run", nil))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "overlapping action target") {
		t.Fatalf("stored overlapping targets must not yield a dry-run: %d %s", rec.Code, rec.Body.String())
	}
}
