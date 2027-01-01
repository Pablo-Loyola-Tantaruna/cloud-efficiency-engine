package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cloud-efficiency-engine/internal/analysis"
	"cloud-efficiency-engine/internal/domain"
)

type mockAnalysisService struct {
	report  *analysis.AnalysisReport
	err     error
	options analysis.AnalysisOptions
	calls   int
}

func (m *mockAnalysisService) Analyze(
	ctx context.Context,
	options analysis.AnalysisOptions,
) (*analysis.AnalysisReport, error) {

	m.options = options
	m.calls++
	return m.report, m.err
}

func TestHandler_Health_ShouldReturn200(
	t *testing.T,
) {

	handler :=
		NewHandler(
			nil,
			NewAnalysisMetrics(),
		)

	request :=
		httptest.NewRequest(
			http.MethodGet,
			"/health",
			nil,
		)

	recorder :=
		httptest.NewRecorder()

	handler.Health(
		recorder,
		request,
	)

	if recorder.Code != http.StatusOK {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusOK,
			recorder.Code,
		)
	}

	if !strings.Contains(
		recorder.Body.String(),
		`"status":"UP"`,
	) {

		t.Fatalf(
			"expected UP status, got %s",
			recorder.Body.String(),
		)
	}
}

func TestHandler_Ready_ShouldReturn200(
	t *testing.T,
) {

	handler :=
		NewHandler(
			nil,
			NewAnalysisMetrics(),
		)

	request :=
		httptest.NewRequest(
			http.MethodGet,
			"/ready",
			nil,
		)

	recorder :=
		httptest.NewRecorder()

	handler.Ready(
		recorder,
		request,
	)

	if recorder.Code != http.StatusOK {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusOK,
			recorder.Code,
		)
	}
}

func TestHandler_Analyze_ShouldRejectInvalidJSON(
	t *testing.T,
) {

	handler :=
		NewHandler(
			nil,
			NewAnalysisMetrics(),
		)

	request :=
		httptest.NewRequest(
			http.MethodPost,
			"/api/v1/analyze",
			strings.NewReader(
				`{"namespace":`,
			),
		)

	recorder :=
		httptest.NewRecorder()

	handler.Analyze(
		recorder,
		request,
	)

	if recorder.Code != http.StatusBadRequest {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusBadRequest,
			recorder.Code,
		)
	}

	if !strings.Contains(
		recorder.Body.String(),
		ErrCodeInvalidRequest,
	) {

		t.Fatalf(
			"expected error code %s, got %s",
			ErrCodeInvalidRequest,
			recorder.Body.String(),
		)
	}
}

func TestHandler_Analyze_ShouldRejectEmptyNamespace(
	t *testing.T,
) {

	handler :=
		NewHandler(
			nil,
			NewAnalysisMetrics(),
		)

	request :=
		httptest.NewRequest(
			http.MethodPost,
			"/api/v1/analyze",
			strings.NewReader(
				`{
					"namespace": "",
					"lookbackHours": 168,
					"stepSeconds": 300
				}`,
			),
		)

	recorder :=
		httptest.NewRecorder()

	handler.Analyze(
		recorder,
		request,
	)

	if recorder.Code != http.StatusBadRequest {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusBadRequest,
			recorder.Code,
		)
	}

	if !strings.Contains(
		recorder.Body.String(),
		"namespace must not be empty",
	) {

		t.Fatalf(
			"expected namespace validation error, got %s",
			recorder.Body.String(),
		)
	}
}

func TestHandler_Analyze_ShouldRejectWhitespaceNamespace(
	t *testing.T,
) {

	handler :=
		NewHandler(
			nil,
			NewAnalysisMetrics(),
		)

	request :=
		httptest.NewRequest(
			http.MethodPost,
			"/api/v1/analyze",
			strings.NewReader(
				`{
					"namespace": "   ",
					"lookbackHours": 168,
					"stepSeconds": 300
				}`,
			),
		)

	recorder :=
		httptest.NewRecorder()

	handler.Analyze(
		recorder,
		request,
	)

	if recorder.Code != http.StatusBadRequest {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusBadRequest,
			recorder.Code,
		)
	}
}

func TestHandler_Analyze_ShouldRejectLookbackBelowMinimum(
	t *testing.T,
) {

	handler :=
		NewHandler(
			nil,
			NewAnalysisMetrics(),
		)

	request :=
		httptest.NewRequest(
			http.MethodPost,
			"/api/v1/analyze",
			strings.NewReader(
				`{
					"namespace": "cloud-efficiency-engine",
					"lookbackHours": -1,
					"stepSeconds": 300
				}`,
			),
		)

	recorder :=
		httptest.NewRecorder()

	handler.Analyze(
		recorder,
		request,
	)

	if recorder.Code != http.StatusBadRequest {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusBadRequest,
			recorder.Code,
		)
	}
}

func TestHandler_Analyze_ShouldRejectLookbackAboveMaximum(
	t *testing.T,
) {

	handler :=
		NewHandler(
			nil,
			NewAnalysisMetrics(),
		)

	request :=
		httptest.NewRequest(
			http.MethodPost,
			"/api/v1/analyze",
			strings.NewReader(
				`{
					"namespace": "cloud-efficiency-engine",
					"lookbackHours": 721,
					"stepSeconds": 300
				}`,
			),
		)

	recorder :=
		httptest.NewRecorder()

	handler.Analyze(
		recorder,
		request,
	)

	if recorder.Code != http.StatusBadRequest {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusBadRequest,
			recorder.Code,
		)
	}
}

func TestHandler_Analyze_ShouldRejectStepBelowMinimum(
	t *testing.T,
) {

	handler :=
		NewHandler(
			nil,
			NewAnalysisMetrics(),
		)

	request :=
		httptest.NewRequest(
			http.MethodPost,
			"/api/v1/analyze",
			strings.NewReader(
				`{
					"namespace": "cloud-efficiency-engine",
					"lookbackHours": 168,
					"stepSeconds": 14
				}`,
			),
		)

	recorder :=
		httptest.NewRecorder()

	handler.Analyze(
		recorder,
		request,
	)

	if recorder.Code != http.StatusBadRequest {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusBadRequest,
			recorder.Code,
		)
	}
}

func TestHandler_Analyze_ShouldRejectStepAboveMaximum(
	t *testing.T,
) {

	handler :=
		NewHandler(
			nil,
			NewAnalysisMetrics(),
		)

	request :=
		httptest.NewRequest(
			http.MethodPost,
			"/api/v1/analyze",
			strings.NewReader(
				`{
					"namespace": "cloud-efficiency-engine",
					"lookbackHours": 168,
					"stepSeconds": 3601
				}`,
			),
		)

	recorder :=
		httptest.NewRecorder()

	handler.Analyze(
		recorder,
		request,
	)

	if recorder.Code != http.StatusBadRequest {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusBadRequest,
			recorder.Code,
		)
	}
}

func TestHandler_Analyze_ShouldRejectUnsupportedMethod(
	t *testing.T,
) {

	handler :=
		NewHandler(
			nil,
			NewAnalysisMetrics(),
		)

	request :=
		httptest.NewRequest(
			http.MethodGet,
			"/api/v1/analyze",
			nil,
		)

	recorder :=
		httptest.NewRecorder()

	handler.Analyze(
		recorder,
		request,
	)

	if recorder.Code !=
		http.StatusMethodNotAllowed {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusMethodNotAllowed,
			recorder.Code,
		)
	}
}

func TestHandler_Analyze_ShouldReturn500WhenEngineFails(
	t *testing.T,
) {

	service :=
		&mockAnalysisService{
			err: context.Canceled,
		}

	analysisMetrics :=
		NewAnalysisMetrics()

	handler :=
		NewHandler(
			service,
			analysisMetrics,
		)

	request :=
		httptest.NewRequest(
			http.MethodPost,
			"/api/v1/analyze",
			strings.NewReader(
				`{
					"namespace": "cloud-efficiency-engine",
					"lookbackHours": 168,
					"stepSeconds": 300
				}`,
			),
		)

	recorder :=
		httptest.NewRecorder()

	handler.Analyze(
		recorder,
		request,
	)

	if recorder.Code !=
		http.StatusInternalServerError {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusInternalServerError,
			recorder.Code,
		)
	}

	if !strings.Contains(
		recorder.Body.String(),
		ErrCodeAnalysisFailed,
	) {

		t.Fatalf(
			"expected error code %s, got %s",
			ErrCodeAnalysisFailed,
			recorder.Body.String(),
		)
	}
}

func TestHandler_Analyze_ShouldReturn200(
	t *testing.T,
) {

	service :=
		&mockAnalysisService{
			report: &analysis.AnalysisReport{},
		}

	analysisMetrics :=
		NewAnalysisMetrics()

	handler :=
		NewHandler(
			service,
			analysisMetrics,
		)

	request :=
		httptest.NewRequest(
			http.MethodPost,
			"/api/v1/analyze",
			strings.NewReader(
				`{
					"namespace": "cloud-efficiency-engine",
					"lookbackHours": 168,
					"stepSeconds": 300
				}`,
			),
		)

	recorder :=
		httptest.NewRecorder()

	handler.Analyze(
		recorder,
		request,
	)

	if recorder.Code != http.StatusOK {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusOK,
			recorder.Code,
		)
	}

	if !strings.Contains(
		recorder.Header().Get("Content-Type"),
		"application/json",
	) {

		t.Fatal(
			"expected application/json content type",
		)
	}
}

func TestRequestIDMiddleware_ShouldGenerateRequestID(
	t *testing.T,
) {

	next :=
		http.HandlerFunc(
			func(
				w http.ResponseWriter,
				r *http.Request,
			) {

				requestID :=
					requestIDFromContext(
						r.Context(),
					)

				if requestID == "" {

					t.Fatal(
						"expected request ID in context",
					)
				}

				w.WriteHeader(
					http.StatusOK,
				)
			},
		)

	handler :=
		requestIDMiddleware(next)

	request :=
		httptest.NewRequest(
			http.MethodGet,
			"/health",
			nil,
		)

	recorder :=
		httptest.NewRecorder()

	handler.ServeHTTP(
		recorder,
		request,
	)

	if recorder.Code != http.StatusOK {

		t.Fatalf(
			"expected status %d, got %d",
			http.StatusOK,
			recorder.Code,
		)
	}

	requestID :=
		recorder.Header().Get(
			"X-Request-ID",
		)

	if requestID == "" {

		t.Fatal(
			"expected X-Request-ID response header",
		)
	}
}

func TestRequestIDMiddleware_ShouldPreserveExistingRequestID(
	t *testing.T,
) {

	expectedRequestID :=
		"test-request-123"

	next :=
		http.HandlerFunc(
			func(
				w http.ResponseWriter,
				r *http.Request,
			) {

				actualRequestID :=
					requestIDFromContext(
						r.Context(),
					)

				if actualRequestID !=
					expectedRequestID {

					t.Fatalf(
						"expected request ID %s, got %s",
						expectedRequestID,
						actualRequestID,
					)
				}

				w.WriteHeader(
					http.StatusOK,
				)
			},
		)

	handler :=
		requestIDMiddleware(next)

	request :=
		httptest.NewRequest(
			http.MethodGet,
			"/health",
			nil,
		)

	request.Header.Set(
		"X-Request-ID",
		expectedRequestID,
	)

	recorder :=
		httptest.NewRecorder()

	handler.ServeHTTP(
		recorder,
		request,
	)

	if recorder.Header().Get(
		"X-Request-ID",
	) != expectedRequestID {

		t.Fatalf(
			"expected response request ID %s, got %s",
			expectedRequestID,
			recorder.Header().Get(
				"X-Request-ID",
			),
		)
	}
}

func TestAPI_Analyze_UsesConfiguredScope(t *testing.T) {
	scope := domain.AnalysisContext{Provider: domain.CloudProviderAWS, Environment: "production", AccountID: "example-account", Region: "us-east-1", ClusterName: "payments"}
	tests := []struct {
		name, body string
		wantStatus int
	}{
		{"namespace only uses deployment", `{"namespace":"demo"}`, http.StatusOK},
		{"matching explicit scope", `{"namespace":"demo","provider":"aws","environment":"production","accountId":"example-account","region":"us-east-1","clusterName":"payments"}`, http.StatusOK},
		{"provider mismatch", `{"namespace":"demo","provider":"azure"}`, http.StatusBadRequest},
		{"invalid provider", `{"namespace":"demo","provider":"invalid"}`, http.StatusBadRequest},
		{"account mismatch", `{"namespace":"demo","accountId":"elsewhere"}`, http.StatusBadRequest},
		{"region mismatch", `{"namespace":"demo","region":"us-west-2"}`, http.StatusBadRequest},
		{"cluster mismatch", `{"namespace":"demo","clusterName":"elsewhere"}`, http.StatusBadRequest},
		{"environment mismatch", `{"namespace":"demo","environment":"staging"}`, http.StatusBadRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			engine := &mockAnalysisService{report: &analysis.AnalysisReport{Context: scope}}
			router := NewRouter(NewHandlerWithContext(engine, nil, scope), NewLogger(), NewHTTPMetrics(), NewAnalysisMetrics())
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/analyze", strings.NewReader(tc.body)))
			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d; want %d: %s", w.Code, tc.wantStatus, w.Body.String())
			}
			if tc.wantStatus == http.StatusOK {
				if engine.calls != 1 || engine.options.Context != scope || engine.options.Namespace != "demo" {
					t.Fatalf("wrong engine call: %+v", engine)
				}
			} else if engine.calls != 0 || !strings.Contains(w.Body.String(), ErrCodeInvalidRequest) {
				t.Fatalf("invalid scope reached engine or wrong response: %+v, %s", engine, w.Body.String())
			}
		})
	}
}

func TestAPI_Analyze_DefaultScope(t *testing.T) {
	engine := &mockAnalysisService{report: &analysis.AnalysisReport{}}
	handler := NewHandler(engine, nil)
	w := httptest.NewRecorder()
	handler.Analyze(w, httptest.NewRequest(http.MethodPost, "/api/v1/analyze", strings.NewReader(`{"namespace":"demo"}`)))
	want := domain.NormalizeAnalysisContext(domain.AnalysisContext{})
	if w.Code != http.StatusOK || engine.calls != 1 || engine.options.Context != want {
		t.Fatalf("want default scope %+v, got %+v with HTTP %d", want, engine.options.Context, w.Code)
	}
}

func TestAPI_Analyze_HistoricalResolutionLimit(t *testing.T) {
	tests := []struct {
		name, body  string
		hours, step int
		allowed     bool
	}{
		{"defaults", `{"namespace":"demo"}`, 168, 300, true},
		{"maximum accepted interval count", `{"namespace":"demo","lookbackHours":55,"stepSeconds":18}`, 55, 18, true},
		{"floor division boundary", `{"namespace":"demo","lookbackHours":657,"stepSeconds":215}`, 657, 215, true},
		{"one interval over limit", `{"namespace":"demo","lookbackHours":327,"stepSeconds":107}`, 327, 107, false},
		{"maximum window at min step", `{"namespace":"demo","lookbackHours":720,"stepSeconds":15}`, 720, 15, false},
		{"maximum window at default step", `{"namespace":"demo","lookbackHours":720,"stepSeconds":300}`, 720, 300, true},
		{"default window at min step", `{"namespace":"demo","stepSeconds":15}`, 168, 15, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			engine := &mockAnalysisService{report: &analysis.AnalysisReport{}}
			router := NewRouter(NewHandler(engine, nil), NewLogger(), NewHTTPMetrics(), NewAnalysisMetrics())
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/analyze", strings.NewReader(tc.body)))
			if !tc.allowed {
				if w.Code != http.StatusBadRequest || engine.calls != 0 ||
					!strings.Contains(w.Body.String(), ErrCodeInvalidRequest) ||
					!strings.Contains(w.Body.String(), "increase stepSeconds or reduce lookbackHours") {
					t.Fatalf("expected helpful rejection before engine invocation, got %d (%d calls): %s",
						w.Code, engine.calls, w.Body.String())
				}
				return
			}
			if w.Code != http.StatusOK || engine.calls != 1 {
				t.Fatalf("expected accepted request, got %d (%d calls): %s", w.Code, engine.calls, w.Body.String())
			}
			if engine.options.End.Sub(engine.options.Start) != time.Duration(tc.hours)*time.Hour ||
				engine.options.Step != time.Duration(tc.step)*time.Second {
				t.Fatalf("validated history was changed: %+v", engine.options)
			}
		})
	}
}
