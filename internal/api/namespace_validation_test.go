package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cloud-efficiency-engine/internal/analysis"
)

func TestAnalyzeNamespaceValidation(t *testing.T) {
	maxName := strings.Repeat("a", 63)
	for _, tc := range []struct {
		name      string
		namespace string
		valid     bool
	}{
		{"valid", "demo-1", true},
		{"trimmed", " demo-1 ", true},
		{"boundary", maxName, true},
		{"underscore", "demo_test", false},
		{"quote", `demo"test`, false},
		{"backslash", `demo\test`, false},
		{"leading-hyphen", "-demo", false},
		{"trailing-hyphen", "demo-", false},
		{"uppercase", "Demo", false},
		{"dot", "demo.test", false},
		{"overlong", maxName + "a", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := &mockAnalysisService{report: &analysis.AnalysisReport{}}
			router := NewRouter(NewHandler(engine, nil), NewLogger(), NewHTTPMetrics(), NewAnalysisMetrics())
			request, err := json.Marshal(map[string]string{"namespace": tc.namespace})
			if err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/analyze", bytes.NewReader(request)))
			if tc.valid {
				if w.Code != http.StatusOK || engine.calls != 1 || engine.options.Namespace != strings.TrimSpace(tc.namespace) {
					t.Fatalf("valid namespace: status=%d calls=%d namespace=%q", w.Code, engine.calls, engine.options.Namespace)
				}
				return
			}
			if w.Code != http.StatusBadRequest || engine.calls != 0 || !strings.Contains(w.Body.String(), ErrCodeInvalidRequest) {
				t.Fatalf("invalid namespace reached analysis: status=%d calls=%d body=%s", w.Code, engine.calls, w.Body.String())
			}
		})
	}
}
