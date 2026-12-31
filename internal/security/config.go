package security

import (
	"errors"
	"os"
	"strings"
)

var ErrAuthenticationDisabled = errors.New("authentication explicitly disabled")

func MiddlewareFromEnv() (*Middleware, error) {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("FINOPS_AUTH_MODE")))
	if mode == "disabled" {
		// Never use the generic analysis environment default to authorize an
		// authentication bypass. An operator must explicitly choose a local
		// environment, and startup must reject every other value.
		environment := os.Getenv("ANALYSIS_ENVIRONMENT")
		if environment != "development" && environment != "test" {
			return nil, errors.New("FINOPS_AUTH_MODE=disabled requires explicit ANALYSIS_ENVIRONMENT=development or test")
		}
		return nil, ErrAuthenticationDisabled
	}
	secret := strings.TrimSpace(os.Getenv("FINOPS_JWT_SECRET"))
	validator, err := NewValidator(secret)
	if err != nil {
		return nil, err
	}
	return NewMiddleware(validator), nil
}
