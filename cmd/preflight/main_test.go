package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestProviderScope(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"local defaults", nil, true},
		{"unknown provider", map[string]string{"CLOUD_PROVIDER": "bogus"}, false},
		{"AWS missing scope", map[string]string{"CLOUD_PROVIDER": "aws"}, false},
		{"Azure missing region", map[string]string{"CLOUD_PROVIDER": "azure", "CLOUD_ACCOUNT_ID": "demo", "CLOUD_CLUSTER_NAME": "cluster"}, false},
		{"GCP missing cluster", map[string]string{"CLOUD_PROVIDER": "gcp", "CLOUD_ACCOUNT_ID": "demo", "CLOUD_REGION": "location"}, false},
		{"AWS scoped", scoped("aws"), true},
		{"Azure scoped", scoped("azure"), true},
		{"GCP scoped", scoped("gcp"), true},
		{"scope whitespace", map[string]string{"CLOUD_ACCOUNT_ID": " "}, false},
		{"invalid namespace", map[string]string{"ANALYSIS_NAMESPACE": "two_namespaces"}, false},
		{"long namespace", map[string]string{"ANALYSIS_NAMESPACE": strings.Repeat("a", 64)}, false},
		{"invalid environment", map[string]string{"ANALYSIS_ENVIRONMENT": " "}, false},
		{"invalid interval", map[string]string{"ANALYSIS_INTERVAL": "0s"}, false},
		{"invalid URL", map[string]string{"PROMETHEUS_URL": "ftp://example.invalid"}, false},
		{"URL credentials", map[string]string{"PROMETHEUS_URL": "https://user:password@example.invalid"}, false},
		{"URL query", map[string]string{"PROMETHEUS_URL": "http://localhost:9090?x=y"}, false},
		{"URL fragment", map[string]string{"PROMETHEUS_URL": "http://localhost:9090#"}, false},
		{"HTTPS base path", map[string]string{"PROMETHEUS_URL": "https://example.invalid/prometheus"}, true},
		{"local disabled auth", map[string]string{"FINOPS_AUTH_MODE": "disabled", "ANALYSIS_ENVIRONMENT": "development"}, true},
		{"test disabled auth", map[string]string{"FINOPS_AUTH_MODE": " DISABLED ", "ANALYSIS_ENVIRONMENT": "test"}, true},
		{"unset environment with disabled auth", map[string]string{"FINOPS_AUTH_MODE": "disabled"}, false},
		{"staging disabled auth", map[string]string{"FINOPS_AUTH_MODE": "disabled", "ANALYSIS_ENVIRONMENT": "staging"}, false},
		{"ambiguous environment with disabled auth", map[string]string{"FINOPS_AUTH_MODE": "disabled", "ANALYSIS_ENVIRONMENT": " Development "}, false},
		{"shared disabled auth", map[string]string{"FINOPS_AUTH_MODE": "disabled", "ANALYSIS_ENVIRONMENT": "production"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := inspect(func(name string) string { return tc.env[name] })
			if result.Valid != tc.want {
				t.Fatalf("valid = %t, want %t: %+v", result.Valid, tc.want, result.Checks)
			}
			foundTenant := false
			for _, check := range result.Checks {
				if check.Setting == "TENANT_ISOLATION" && check.Status == "warning" {
					foundTenant = true
				}
			}
			if !foundTenant {
				t.Fatal("tenant isolation must always be reported as unverified")
			}
		})
	}
}

func TestReportDoesNotReadSecretsOrEchoValues(t *testing.T) {
	allowed := map[string]string{
		"CLOUD_PROVIDER": "aws", "ANALYSIS_ENVIRONMENT": "development",
		"CLOUD_ACCOUNT_ID": "private-account-marker", "CLOUD_REGION": "private-region-marker",
		"CLOUD_CLUSTER_NAME": "private-cluster-marker", "ANALYSIS_NAMESPACE": "private-namespace-marker",
		"PROMETHEUS_URL":    "https://user:private-password-marker@example.invalid",
		"ANALYSIS_INTERVAL": "private-bad-duration-marker", "FINOPS_AUTH_MODE": "",
		"ANALYSIS_LOOKBACK_HOURS": "private-bad-history-marker", "ANALYSIS_STEP_SECONDS": "",
	}
	var output bytes.Buffer
	valid, err := run(func(name string) string {
		value, ok := allowed[name]
		if !ok {
			t.Fatalf("unexpected setting read: %s", name)
		}
		return value
	}, &output)
	if err != nil {
		t.Fatal(err)
	}
	if valid || strings.Contains(output.String(), "private-") {
		t.Fatalf("expected invalid report without supplied values: %s", output.String())
	}
	var decoded report
	if err := json.Unmarshal(output.Bytes(), &decoded); err != nil || decoded.Valid {
		t.Fatalf("expected valid JSON reporting failure: %s", output.String())
	}
}

func scoped(provider string) map[string]string {
	return map[string]string{
		"CLOUD_PROVIDER": provider, "CLOUD_ACCOUNT_ID": "synthetic-account",
		"CLOUD_REGION": "synthetic-region", "CLOUD_CLUSTER_NAME": "synthetic-cluster",
	}
}

func TestScheduledHistoryConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name, hours, step string
		valid             bool
	}{
		{"defaults", "", "", true},
		{"custom", "48", "60", true},
		{"boundary", "55", "18", true},
		{"fractional boundary", "657", "215", true},
		{"malformed", "not-an-integer", "300", false},
		{"zero", "0", "300", false},
		{"negative step", "48", "-1", false},
		{"excess resolution", "720", "15", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := inspect(func(name string) string {
				switch name {
				case "ANALYSIS_LOOKBACK_HOURS":
					return tc.hours
				case "ANALYSIS_STEP_SECONDS":
					return tc.step
				default:
					return ""
				}
			})
			if result.Valid != tc.valid {
				t.Fatalf("valid=%t, want %t: %+v", result.Valid, tc.valid, result.Checks)
			}
			found := false
			for _, check := range result.Checks {
				if check.Setting == "ANALYSIS_HISTORY" {
					found = true
					if (check.Status == "ok") != tc.valid {
						t.Fatalf("unexpected history status: %+v", check)
					}
				}
			}
			if !found {
				t.Fatal("missing analysis history check")
			}
		})
	}
}
