package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cloud-efficiency-engine/internal/analysis"
	"cloud-efficiency-engine/internal/security"
	"github.com/golang-jwt/jwt/v5"
)

func TestHTTPMetricsBoundedRouteLabels(t *testing.T) {
	const secret = "synthetic-metrics-test-secret-32-bytes"
	validator, err := security.NewValidator(secret)
	if err != nil {
		t.Fatal(err)
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, security.Claims{Roles: []string{"admin"}, Tenant: "synthetic", RegisteredClaims: jwt.RegisteredClaims{Subject: "synthetic", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	engine := &mockAnalysisService{report: &analysis.AnalysisReport{}}
	hm := NewHTTPMetrics()
	am := NewAnalysisMetrics()
	finops, plans, _ := newTestFinOpsHandler()
	router := NewSecureFinOpsRouter(NewHandler(engine, am), NewLogger(), hm, am, finops, security.NewMiddleware(validator))
	send := func(method, path, body string, auth bool, want int) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if auth {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s status=%d want=%d: %s", method, path, w.Code, want, w.Body.String())
		}
	}
	for i := 0; i < 16; i++ {
		id := fmt.Sprintf("synthetic-private-id-%d", i)
		send(http.MethodGet, "/api/v1/action-plans/"+id, "", false, 401)
		send(http.MethodGet, "/api/v1/action-plans/"+id, "", true, 404)
		send(http.MethodGet, "/api/v1/executions/"+id+"/history", "", false, 401)
		send(http.MethodGet, "/api/v1/recovery/"+id, "", false, 401)
		send(http.MethodGet, "/unknown/"+id, "", false, 404)
		send("X-SYNTHETIC-"+fmt.Sprint(i), "/unknown/"+id, "", false, 404)
	}
	for i := 0; i < 2; i++ {
		plan := newTestPlan(t)
		plan.ID = fmt.Sprintf("synthetic-private-id-present-%d", i)
		plan.TenantID = "synthetic"
		plans.plans[plan.ID] = plan
		send(http.MethodGet, "/api/v1/action-plans/"+plan.ID, "", true, 200)
	}
	send(http.MethodGet, "/health", "", false, 200)
	send(http.MethodGet, "/api/v1/analyze", "", true, 405)
	send(http.MethodPost, "/api/v1/analyze", `{"namespace":"demo"}`, true, 200)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{`cee_http_requests_total{method="GET",path="/api/v1/action-plans/",status="401"} 16`, `cee_http_requests_total{method="GET",path="/api/v1/action-plans/",status="404"} 16`, `cee_http_requests_total{method="GET",path="/api/v1/action-plans/",status="200"} 2`, `cee_http_requests_total{method="GET",path="/api/v1/executions/",status="401"} 16`, `cee_http_requests_total{method="GET",path="/api/v1/recovery/",status="401"} 16`, `cee_http_requests_total{method="GET",path="unmatched",status="404"} 16`, `cee_http_requests_total{method="OTHER",path="unmatched",status="404"} 16`, `cee_http_requests_total{method="GET",path="/health",status="200"} 1`, `cee_http_requests_total{method="GET",path="/api/v1/analyze",status="405"} 1`, `cee_http_requests_total{method="POST",path="/api/v1/analyze",status="200"} 1`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s\n%s", want, body)
		}
	}
	if strings.Contains(body, "synthetic-private-id-") || strings.Contains(body, "X-SYNTHETIC-") {
		t.Fatal("unbounded identifiers/methods exposed")
	}
	if strings.Count(body, "cee_http_requests_total{") != 10 {
		t.Fatalf("unexpected metric cardinality: %s", body)
	}
}
