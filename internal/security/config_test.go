package security

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMiddlewareFromEnvDisabledAuthenticationScope(t *testing.T) {
	for _, test := range []struct {
		environment string
		allowed     bool
	}{
		{"", false}, // Bypassing auth requires an explicit local environment.
		{"development", true},
		{"test", true},
		{"production", false},
		{"staging", false},
		{"Development", false},
		{" development ", false},
		{" ", false},
	} {
		t.Run(test.environment, func(t *testing.T) {
			t.Setenv("FINOPS_AUTH_MODE", " DISABLED ")
			t.Setenv("ANALYSIS_ENVIRONMENT", test.environment)
			// A valid secret must not turn an unsafe mode into an accepted bypass.
			t.Setenv("FINOPS_JWT_SECRET", testSecret)
			middleware, err := MiddlewareFromEnv()
			if middleware != nil || err == nil {
				t.Fatalf("expected no middleware and error, got %v, %v", middleware, err)
			}
			if errors.Is(err, ErrAuthenticationDisabled) != test.allowed {
				t.Fatalf("disabled-auth sentinel = %t, want %t (error=%v)", errors.Is(err, ErrAuthenticationDisabled), test.allowed, err)
			}
		})
	}
}

func TestMiddlewareFromEnvProductionRequiresAuthentication(t *testing.T) {
	t.Setenv("ANALYSIS_ENVIRONMENT", "production")
	t.Setenv("FINOPS_AUTH_MODE", "")
	t.Setenv("FINOPS_JWT_SECRET", testSecret)
	middleware, err := MiddlewareFromEnv()
	if err != nil || middleware == nil {
		t.Fatalf("expected JWT middleware, got %v, %v", middleware, err)
	}
	called := false
	handler := middleware.Protect(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/action-plans", nil))
	if called || response.Code != http.StatusUnauthorized {
		t.Fatalf("an unauthenticated request reached protected handler: called=%t, status=%d", called, response.Code)
	}
}
