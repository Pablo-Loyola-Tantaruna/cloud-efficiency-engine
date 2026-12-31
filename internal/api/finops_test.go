package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"cloud-efficiency-engine/internal/analysis/actions"
	"cloud-efficiency-engine/internal/domain"
	"cloud-efficiency-engine/internal/security"
)

type fakeActionPlanRepository struct{ plans map[string]domain.ActionPlan }

func newFakeActionPlanRepository() *fakeActionPlanRepository {
	return &fakeActionPlanRepository{plans: make(map[string]domain.ActionPlan)}
}
func (r *fakeActionPlanRepository) GetActionPlanByID(id string) (domain.ActionPlan, bool, error) {
	p, ok := r.plans[id]
	return p, ok, nil
}
func (r *fakeActionPlanRepository) CreateActionPlanIfAbsent(plan domain.ActionPlan) (bool, error) {
	if _, ok := r.plans[plan.ID]; ok {
		return false, nil
	}
	r.plans[plan.ID] = plan
	return true, nil
}
func (r *fakeActionPlanRepository) UpdateActionPlan(plan domain.ActionPlan) error {
	r.plans[plan.ID] = plan
	return nil
}

type fakeApprovalRepository struct {
	approvals map[string]domain.ActionApproval
}

func newFakeApprovalRepository() *fakeApprovalRepository {
	return &fakeApprovalRepository{approvals: make(map[string]domain.ActionApproval)}
}
func (r *fakeApprovalRepository) GetApprovalByPlanID(planID string) (domain.ActionApproval, bool, error) {
	a, ok := r.approvals[planID]
	return a, ok, nil
}
func (r *fakeApprovalRepository) SaveApproval(approval domain.ActionApproval) error {
	r.approvals[approval.PlanID] = approval
	return nil
}

func newTestAction() domain.Action {
	return domain.Action{ID: "action-1", Type: domain.ActionReduceNodeGroup, Provider: domain.CloudProviderAWS, Cluster: "cluster-1", NodeGroup: "workers", CurrentValue: 8, DesiredValue: 6, MonthlySavingsUSD: 100, AnnualizedSavingsUSD: 1200, Risk: domain.ActionRiskMedium, RequiresApproval: true}
}

func newTestPlan(t *testing.T) domain.ActionPlan {
	t.Helper()
	plan, err := actions.BuildActionPlan(domain.CloudProviderAWS, "cluster-1", []domain.Action{newTestAction()})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func newTestFinOpsHandler() (*FinOpsHandler, *fakeActionPlanRepository, *fakeApprovalRepository) {
	plans := newFakeActionPlanRepository()
	approvals := newFakeApprovalRepository()
	return NewFinOpsHandler(plans, approvals, nil, nil, nil, nil, nil, nil), plans, approvals
}

func TestFinOpsHandler_ShouldCreatePlan(t *testing.T) {
	t.Parallel()
	handler, plans, _ := newTestFinOpsHandler()
	mux := http.NewServeMux()
	handler.Register(mux)
	payload := map[string]any{"provider": "aws", "cluster": "cluster-1", "actions": []domain.Action{newTestAction()}}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/action-plans", bytes.NewReader(body)).WithContext(context.Background())
	mux.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if len(plans.plans) != 1 {
		t.Fatalf("expected one persisted plan, got %d", len(plans.plans))
	}
}

func TestFinOpsHandler_ShouldMovePlanThroughApprovalLifecycle(t *testing.T) {
	t.Parallel()
	handler, plans, approvals := newTestFinOpsHandler()
	mux := http.NewServeMux()
	handler.Register(mux)
	plan := newTestPlan(t)
	plans.plans[plan.ID] = plan

	submitRecorder := httptest.NewRecorder()
	mux.ServeHTTP(submitRecorder, httptest.NewRequest(http.MethodPost, "/api/v1/action-plans/"+plan.ID+"/submit", nil))
	if submitRecorder.Code != http.StatusOK {
		t.Fatalf("expected submit 200, got %d: %s", submitRecorder.Code, submitRecorder.Body.String())
	}
	if plans.plans[plan.ID].Status != domain.ActionPlanPendingApproval {
		t.Fatalf("expected PENDING_APPROVAL, got %s", plans.plans[plan.ID].Status)
	}

	approveRecorder := httptest.NewRecorder()
	mux.ServeHTTP(approveRecorder, httptest.NewRequest(http.MethodPost, "/api/v1/action-plans/"+plan.ID+"/approve", bytes.NewBufferString(`{"approvedBy":"tester","comment":"approved for test"}`)))
	if approveRecorder.Code != http.StatusOK {
		t.Fatalf("expected approve 200, got %d: %s", approveRecorder.Code, approveRecorder.Body.String())
	}
	if plans.plans[plan.ID].Status != domain.ActionPlanReadyToApply {
		t.Fatalf("expected READY_TO_APPLY, got %s", plans.plans[plan.ID].Status)
	}
	if len(approvals.approvals) != 1 {
		t.Fatalf("expected approval to persist")
	}
}

func TestFinOpsHandler_ShouldGenerateDryRunOnlyWhenReady(t *testing.T) {
	t.Parallel()
	handler, plans, _ := newTestFinOpsHandler()
	mux := http.NewServeMux()
	handler.Register(mux)
	plan := newTestPlan(t)
	plan.Status = domain.ActionPlanReadyToApply
	plans.plans[plan.ID] = plan

	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/action-plans/"+plan.ID+"/dry-run", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected dry-run 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestFinOpsHandler_ShouldRejectExecuteWhenRuntimeNotConfigured(t *testing.T) {
	t.Parallel()
	handler, plans, _ := newTestFinOpsHandler()
	mux := http.NewServeMux()
	handler.Register(mux)
	plan := newTestPlan(t)
	plan.Status = domain.ActionPlanReadyToApply
	plans.plans[plan.ID] = plan

	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/action-plans/"+plan.ID+"/execute", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestFinOpsHandler_ActionPlanRequiresUniqueActionIDs(t *testing.T) {
	t.Parallel()
	first := newTestAction()
	conflicting := first
	conflicting.DesiredValue = 4
	conflicting.MonthlySavingsUSD = 200
	conflicting.AnnualizedSavingsUSD = 2400
	distinct := conflicting
	distinct.ID = "action-2"
	distinct.NodeGroup = "other-workers"

	for _, tc := range []struct {
		name          string
		second        domain.Action
		wantStatus    int
		wantPersisted int
	}{
		{"identical duplicate", first, http.StatusBadRequest, 0},
		{"conflicting duplicate", conflicting, http.StatusBadRequest, 0},
		{"distinct actions", distinct, http.StatusCreated, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler, plans, _ := newTestFinOpsHandler()
			mux := http.NewServeMux()
			handler.Register(mux)
			payload := map[string]any{"provider": "aws", "cluster": "cluster-1", "actions": []domain.Action{first, tc.second}}
			body, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/action-plans", bytes.NewReader(body)))
			if recorder.Code != tc.wantStatus || len(plans.plans) != tc.wantPersisted {
				t.Fatalf("status %d, persisted %d; want %d, %d: %s", recorder.Code, len(plans.plans), tc.wantStatus, tc.wantPersisted, recorder.Body.String())
			}
			if tc.wantStatus == http.StatusBadRequest {
				var response ErrorResponse
				if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				if response.Code != ErrCodeInvalidRequest || response.Message != `duplicate action id "action-1"` {
					t.Fatalf("unexpected error: %+v", response)
				}
			} else {
				for _, plan := range plans.plans {
					if plan.TotalMonthlySavingsUSD != 300 || plan.TotalAnnualizedSavingsUSD != 3600 || len(plan.Actions) != 2 {
						t.Fatalf("incorrect distinct-action plan: %+v", plan)
					}
				}
			}
		})
	}
}

func TestFinOpsHandler_DryRunRejectsStoredDuplicateActionIDs(t *testing.T) {
	t.Parallel()
	handler, plans, _ := newTestFinOpsHandler()
	mux := http.NewServeMux()
	handler.Register(mux)
	plan := newTestPlan(t)
	plan.Status = domain.ActionPlanReadyToApply
	plan.Actions = append(plan.Actions, plan.Actions[0])
	plan.TotalMonthlySavingsUSD *= 2
	plan.TotalAnnualizedSavingsUSD *= 2
	plans.plans[plan.ID] = plan
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/action-plans/"+plan.ID+"/dry-run", nil))
	if recorder.Code != http.StatusConflict {
		t.Fatalf("expected stored duplicate action IDs to prevent dry-run, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

type testPlanCreation struct {
	Created bool              `json:"created"`
	Plan    domain.ActionPlan `json:"plan"`
}

func postTestPlan(t *testing.T, mux *http.ServeMux, tenant string, action domain.Action, wantStatus int) testPlanCreation {
	t.Helper()
	payload := map[string]any{"provider": "aws", "cluster": "cluster-1", "actions": []domain.Action{action}}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/action-plans", bytes.NewReader(body))
	if tenant != "" {
		request = request.WithContext(security.WithPrincipal(request.Context(), security.Principal{Subject: "operator", Tenant: tenant}))
	}
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	if recorder.Code != wantStatus {
		t.Fatalf("expected status %d, got %d: %s", wantStatus, recorder.Code, recorder.Body.String())
	}
	var response testPlanCreation
	if wantStatus == http.StatusCreated {
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
	}
	return response
}

func assertTestPlanVisibility(t *testing.T, mux *http.ServeMux, tenant, planID string, wantStatus int) {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/action-plans/"+planID, nil)
	request = request.WithContext(security.WithPrincipal(request.Context(), security.Principal{Subject: "operator", Tenant: tenant}))
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	if recorder.Code != wantStatus {
		t.Fatalf("GET plan %q as tenant %q: expected %d, got %d: %s", planID, tenant, wantStatus, recorder.Code, recorder.Body.String())
	}
}

func TestFinOpsHandler_IdenticalPlansForDifferentTenantsAreIndependent(t *testing.T) {
	t.Parallel()
	handler, plans, _ := newTestFinOpsHandler()
	mux := http.NewServeMux()
	handler.Register(mux)
	first := postTestPlan(t, mux, "tenant-a", newTestAction(), http.StatusCreated)
	second := postTestPlan(t, mux, "tenant-b", newTestAction(), http.StatusCreated)
	if !first.Created || !second.Created || first.Plan.ID == second.Plan.ID || len(plans.plans) != 2 {
		t.Errorf("expected independent persisted plans: first=%+v second=%+v persisted=%d", first, second, len(plans.plans))
	}
	assertTestPlanVisibility(t, mux, "tenant-a", first.Plan.ID, http.StatusOK)
	assertTestPlanVisibility(t, mux, "tenant-b", second.Plan.ID, http.StatusOK)
	assertTestPlanVisibility(t, mux, "tenant-a", second.Plan.ID, http.StatusNotFound)
	assertTestPlanVisibility(t, mux, "tenant-b", first.Plan.ID, http.StatusNotFound)
}

func TestFinOpsHandler_RetryReturnsPersistedStateAndChangedPayloadNeedsApproval(t *testing.T) {
	t.Parallel()
	handler, plans, _ := newTestFinOpsHandler()
	mux := http.NewServeMux()
	handler.Register(mux)
	initial := postTestPlan(t, mux, "tenant-a", newTestAction(), http.StatusCreated)
	stored := plans.plans[initial.Plan.ID]
	stored.Status = domain.ActionPlanReadyToApply
	plans.plans[stored.ID] = stored

	retry := postTestPlan(t, mux, "tenant-a", newTestAction(), http.StatusCreated)
	if retry.Created || retry.Plan.ID != stored.ID || retry.Plan.Status != domain.ActionPlanReadyToApply {
		t.Errorf("retry must return persisted state and ID: %+v", retry)
	}

	changed := newTestAction()
	changed.DesiredValue = 4
	changed.MonthlySavingsUSD = 200
	changed.AnnualizedSavingsUSD = 2400
	fresh := postTestPlan(t, mux, "tenant-a", changed, http.StatusCreated)
	if !fresh.Created || fresh.Plan.ID == stored.ID || fresh.Plan.Status != domain.ActionPlanPreview || len(plans.plans) != 2 {
		t.Fatalf("changed action with original action ID must require new approval: %+v", fresh)
	}
	if plans.plans[stored.ID].Actions[0].DesiredValue != newTestAction().DesiredValue || fresh.Plan.Actions[0].DesiredValue != changed.DesiredValue {
		t.Fatal("original stored plan or new payload altered")
	}
}

func TestFinOpsHandler_ExistingLegacyPlanRemainsScopedAndReusable(t *testing.T) {
	t.Parallel()
	handler, plans, _ := newTestFinOpsHandler()
	mux := http.NewServeMux()
	handler.Register(mux)
	legacy := newTestPlan(t)
	legacy.TenantID = "tenant-a"
	legacy.Status = domain.ActionPlanReadyToApply
	plans.plans[legacy.ID] = legacy

	retry := postTestPlan(t, mux, "tenant-a", newTestAction(), http.StatusCreated)
	if retry.Created || retry.Plan.ID != legacy.ID || retry.Plan.Status != legacy.Status {
		t.Errorf("must reuse exact legacy plan owned by same tenant: %+v", retry)
	}
	other := postTestPlan(t, mux, "tenant-b", newTestAction(), http.StatusCreated)
	if !other.Created || other.Plan.ID == legacy.ID || other.Plan.TenantID != "tenant-b" || other.Plan.Status != domain.ActionPlanPreview {
		t.Errorf("must not return or reuse legacy plan belonging to another tenant: %+v", other)
	}
	if plans.plans[legacy.ID].TenantID != "tenant-a" || plans.plans[legacy.ID].Status != legacy.Status {
		t.Fatal("legacy plan changed")
	}
	assertTestPlanVisibility(t, mux, "tenant-a", legacy.ID, http.StatusOK)
	assertTestPlanVisibility(t, mux, "tenant-b", legacy.ID, http.StatusNotFound)
	assertTestPlanVisibility(t, mux, "tenant-b", other.Plan.ID, http.StatusOK)

	changed := newTestAction()
	changed.DesiredValue = 4
	fresh := postTestPlan(t, mux, "tenant-a", changed, http.StatusCreated)
	if !fresh.Created || fresh.Plan.ID == legacy.ID || fresh.Plan.Status != domain.ActionPlanPreview || len(plans.plans) != 3 {
		t.Fatalf("changed legacy payload requires separate preview: %+v", fresh)
	}
	// The unauthenticated legacy creation path cannot disclose an existing
	// tenant-owned plan just because both share the old ID calculation.
	postTestPlan(t, mux, "", newTestAction(), http.StatusConflict)
}

func TestFinOpsHandler_UnauthenticatedLegacyIDAndRetryRemainCompatible(t *testing.T) {
	t.Parallel()
	handler, plans, _ := newTestFinOpsHandler()
	mux := http.NewServeMux()
	handler.Register(mux)
	legacy := newTestPlan(t)
	first := postTestPlan(t, mux, "", newTestAction(), http.StatusCreated)
	if !first.Created || first.Plan.ID != legacy.ID || first.Plan.TenantID != "" {
		t.Fatalf("expected original unauthenticated ID and no tenant: %+v", first)
	}
	legacy.Status = domain.ActionPlanReadyToApply
	plans.plans[legacy.ID] = legacy
	retry := postTestPlan(t, mux, "", newTestAction(), http.StatusCreated)
	if retry.Created || retry.Plan.ID != legacy.ID || retry.Plan.Status != legacy.Status || len(plans.plans) != 1 {
		t.Fatalf("expected existing unauthenticated plan state: %+v", retry)
	}
	changed := newTestAction()
	changed.DesiredValue = 4
	postTestPlan(t, mux, "", changed, http.StatusConflict)
	if len(plans.plans) != 1 || plans.plans[legacy.ID].Actions[0] != newTestAction() {
		t.Fatal("conflicting unauthenticated payload changed the original plan")
	}
}
