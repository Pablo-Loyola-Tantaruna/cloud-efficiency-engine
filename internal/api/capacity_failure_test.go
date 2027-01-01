package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cloud-efficiency-engine/internal/cost"
)

func TestAPIAnalyzeCapacityFailureMessagesAreSafe(t *testing.T) {
	const cpuMessage = "observed CPU requests exceed cluster capacity; check pending or rollout workloads and capacity inventory before retrying"
	const memoryMessage = "observed memory requests exceed cluster capacity; check pending or rollout workloads and capacity inventory before retrying"
	const requestID = "synthetic-capacity-request"
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"CPU", cost.ErrCPUCapacityMismatch, cpuMessage},
		{"memory", cost.ErrMemoryCapacityMismatch, memoryMessage},
		{"wrapped CPU", fmt.Errorf("synthetic-secret: %w", cost.ErrCPUCapacityMismatch), cpuMessage},
		{"wrapped memory", fmt.Errorf("synthetic-secret: %w", cost.ErrMemoryCapacityMismatch), memoryMessage},
		{"same text not sentinel", errors.New(cost.ErrCPUCapacityMismatch.Error()), "analysis failed"},
		{"arbitrary provider", errors.New("synthetic-secret provider error"), "analysis failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			engine := &mockAnalysisService{err: tc.err}
			am := NewAnalysisMetrics()
			router := NewRouter(NewHandler(engine, am), NewLogger(), NewHTTPMetrics(), am)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/analyze", strings.NewReader(`{"namespace":"demo"}`))
			req.Header.Set("X-Request-ID", requestID)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			var got ErrorResponse
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if w.Code != http.StatusInternalServerError || got.Code != ErrCodeAnalysisFailed || got.Message != tc.want || got.RequestID != requestID || w.Header().Get("X-Request-ID") != requestID {
				t.Fatalf("unexpected failure response: %d %#v headers %v", w.Code, got, w.Header())
			}
			if engine.calls != 1 || strings.Contains(w.Body.String(), "synthetic-secret") {
				t.Fatalf("unexpected engine behavior or leaked error: %s", w.Body.String())
			}
			metrics := httptest.NewRecorder()
			am.WriteMetrics(metrics)
			body := metrics.Body.String()
			if !strings.Contains(body, "cee_analysis_errors_total 1\n") || !strings.Contains(body, "cee_analysis_total 0\n") {
				t.Fatalf("unexpected counters: %s", body)
			}
		})
	}
}
