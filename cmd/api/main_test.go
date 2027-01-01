package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Run the actual startup path in a clean child environment. The invalid pool
// limit prevents any database access regardless of the authorization mode.
func TestStartupAuthBeforePersistence(t *testing.T) {
	if os.Getenv("CEE_TEST_STARTUP_HELPER") == "1" {
		main()
		return
	}

	for _, tc := range []struct {
		name, mode, environment, secret string
		wantSecurity                    bool
	}{
		{"disabled-production", "disabled", "production", "", true},
		{"disabled-staging", "disabled", "staging", "", true},
		{"disabled-unset", "disabled", "", "", true},
		{"jwt-missing-secret", "", "production", "", true},
		{"disabled-development", "disabled", "development", "", false},
		{"disabled-test", "disabled", "test", "", false},
		{"valid-jwt", "", "production", "synthetic-test-secret-not-for-real-use-123", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStartupAuthBeforePersistence$")
			cmd.Env = []string{
				"CEE_TEST_STARTUP_HELPER=1",
				"FINOPS_AUTH_MODE=" + tc.mode,
				"ANALYSIS_ENVIRONMENT=" + tc.environment,
				"FINOPS_JWT_SECRET=" + tc.secret,
				"DATABASE_URL=postgres://synthetic.invalid/db",
				"DB_MAX_CONNS=not-a-number",
			}
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("startup subprocess: %v; output: %s", err, out)
			}
			securityFailed := strings.Contains(string(out), "security_initialization_failed")
			persistenceFailed := strings.Contains(string(out), "persistence_initialization_failed")
			if securityFailed != tc.wantSecurity || persistenceFailed == tc.wantSecurity {
				t.Fatalf("incorrect startup failure precedence: %s", out)
			}
		})
	}
}

func TestStartupRejectsInvalidScheduledHistory(t *testing.T) {
	if os.Getenv("CEE_TEST_HISTORY_HELPER") == "1" {
		main()
		return
	}
	for _, tc := range []struct {
		name, hours, step string
		invalid           bool
	}{
		{"invalid lookback", "bad", "300", true},
		{"zero step", "48", "0", true},
		{"excess resolution", "720", "15", true},
		{"custom valid", "48", "60", false},
		{"defaults", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStartupRejectsInvalidScheduledHistory$")
			cmd.Env = []string{
				"CEE_TEST_HISTORY_HELPER=1",
				"FINOPS_AUTH_MODE=disabled", "ANALYSIS_ENVIRONMENT=development",
				"DATABASE_URL=postgres://synthetic.invalid/db", "DB_MAX_CONNS=not-a-number",
				"ANALYSIS_LOOKBACK_HOURS=" + tc.hours, "ANALYSIS_STEP_SECONDS=" + tc.step,
			}
			output, err := cmd.CombinedOutput()
			text := string(output)
			if tc.invalid {
				if err == nil || !strings.Contains(text, "analysis_history_configuration_failed") ||
					strings.Contains(text, "persistence_initialization_failed") {
					t.Fatalf("invalid history must stop before persistence: %v, %s", err, text)
				}
			} else if err != nil || !strings.Contains(text, "persistence_initialization_failed") ||
				strings.Contains(text, "analysis_history_configuration_failed") {
				t.Fatalf("valid history should reach persistence sentinel: %v, %s", err, text)
			}
		})
	}
}
