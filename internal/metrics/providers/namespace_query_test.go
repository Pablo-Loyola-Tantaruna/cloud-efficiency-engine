package providers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWorkloadMetricQueryNamespaceLiteral(t *testing.T) {
	for _, tc := range []struct{ name, value, want string }{
		{"plain", "demo-1", `metric{namespace="demo-1"}`},
		{"quote", `demo"test`, `metric{namespace="demo\"test"}`},
		{"backslash", `demo\test`, `metric{namespace="demo\\test"}`},
		{"newline", "demo\ntest", `metric{namespace="demo\ntest"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := workloadMetricQuery("metric", tc.value); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPrometheusNamespaceLiteralInHTTPQueries(t *testing.T) {
	const ns = `demo"back\slash`
	const suffix = `{namespace="demo\"back\\slash"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query().Get("query")
		if !strings.HasSuffix(query, suffix) {
			t.Errorf("%s: malformed query %q, want literal suffix %q", r.URL.Path, query, suffix)
		}
		w.Header().Set("Content-Type", "application/json")
		kind := "vector"
		if r.URL.Path == "/api/v1/query_range" {
			kind = "matrix"
		}
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"`+kind+`","result":[]}}`)
	}))
	defer server.Close()
	p := NewPrometheusProvider(server.URL, server.Client())
	if _, err := p.GetWorkloads(context.Background(), ns); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	if _, err := p.GetWorkloadHistory(context.Background(), ns, now, now.Add(time.Hour), time.Minute); err != nil {
		t.Fatal(err)
	}
}
