// Command preflight checks deployment settings offline, without cloud credentials or SDKs.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"cloud-efficiency-engine/internal/analysisconfig"
	"cloud-efficiency-engine/internal/domain"
)

type check struct {
	Setting string `json:"setting"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

type report struct {
	Valid  bool    `json:"valid"`
	Checks []check `json:"checks"`
}

func main() {
	valid, err := run(os.Getenv, os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "could not write preflight report")
		os.Exit(2)
	}
	if !valid {
		os.Exit(1)
	}
}

func run(lookup func(string) string, out io.Writer) (bool, error) {
	result := inspect(lookup)
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(result); err != nil {
		return false, err
	}
	return result.Valid, nil
}

// inspect deliberately reads only the non-secret settings listed below. Neither
// a supplied value nor an underlying parser error is returned in the report.
func inspect(lookup func(string) string) report {
	result := report{Valid: true, Checks: []check{}}
	add := func(setting, status, message string) {
		result.Checks = append(result.Checks, check{setting, status, message})
		if status == "error" {
			result.Valid = false
		}
	}
	get := func(name, fallback string) string {
		if value := lookup(name); value != "" {
			return value
		}
		return fallback
	}
	provider := domain.CloudProvider(get("CLOUD_PROVIDER", "kubernetes"))
	if !provider.IsValid() {
		add("CLOUD_PROVIDER", "error", "must be kubernetes, aws, azure, or gcp")
	} else {
		add("CLOUD_PROVIDER", "ok", "supported provider")
	}
	environment := get("ANALYSIS_ENVIRONMENT", "development")
	if strings.TrimSpace(environment) != environment || environment == "" {
		add("ANALYSIS_ENVIRONMENT", "error", "must not contain surrounding whitespace")
	} else {
		add("ANALYSIS_ENVIRONMENT", "ok", "environment is set")
	}
	// Require the complete explicit provider scope for cloud readiness. Some
	// adapters accept a partial scope, but that can select broader resources.
	for _, setting := range []string{"CLOUD_ACCOUNT_ID", "CLOUD_REGION", "CLOUD_CLUSTER_NAME"} {
		value := lookup(setting)
		switch {
		case value != strings.TrimSpace(value):
			add(setting, "error", "must not contain surrounding whitespace")
		case value == "" && provider.IsValid() && provider != domain.CloudProviderKubernetes:
			add(setting, "error", "explicit cloud scope is required for this preflight")
		case value == "":
			add(setting, "warning", "not set; no explicit scope confirmation")
		default:
			add(setting, "ok", "explicit value is set")
		}
	}

	namespace := get("ANALYSIS_NAMESPACE", "cloud-efficiency-engine")
	if len(namespace) > 63 || !namespaceLabel.MatchString(namespace) {
		add("ANALYSIS_NAMESPACE", "error", "must be a valid Kubernetes DNS label")
	} else {
		add("ANALYSIS_NAMESPACE", "ok", "valid namespace label")
	}

	prometheus := get("PROMETHEUS_URL", "http://localhost:9090")
	if !safePrometheusURL(prometheus) {
		add("PROMETHEUS_URL", "error", "must be an absolute HTTP(S) base URL without embedded credentials, query, or fragment")
	} else {
		add("PROMETHEUS_URL", "ok", "URL shape is valid; reachability not tested")
	}

	interval := get("ANALYSIS_INTERVAL", "15m")
	if parsed, err := time.ParseDuration(interval); err != nil || parsed <= 0 {
		add("ANALYSIS_INTERVAL", "error", "must be a positive Go duration")
	} else {
		add("ANALYSIS_INTERVAL", "ok", "positive analysis interval")
	}

	if _, err := analysisconfig.HistoryFromEnv(lookup); err != nil {
		add("ANALYSIS_HISTORY", "error", err.Error())
	} else {
		add("ANALYSIS_HISTORY", "ok", "valid scheduled history window and resolution")
	}

	authMode := strings.ToLower(strings.TrimSpace(lookup("FINOPS_AUTH_MODE")))
	switch {
	case authMode == "disabled" && lookup("ANALYSIS_ENVIRONMENT") != "development" && lookup("ANALYSIS_ENVIRONMENT") != "test":
		add("FINOPS_AUTH_MODE", "error", "disabled authentication requires explicit ANALYSIS_ENVIRONMENT=development or test")
	case authMode == "disabled":
		add("FINOPS_AUTH_MODE", "warning", "authentication disabled; never use for shared deployments")
	default:
		add("FINOPS_AUTH_MODE", "warning", "authentication expected; signing configuration and tokens not inspected")
	}
	add("TENANT_ISOLATION", "warning", "not verified: action-plan isolation is enforced at runtime; deployment scope is not tenant-aware routing")
	return result
}

var namespaceLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

func safePrometheusURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") &&
		u.Hostname() != "" && u.User == nil && !u.ForceQuery && u.RawQuery == "" &&
		u.Fragment == "" && !strings.Contains(value, "#") && value == strings.TrimSpace(value)
}
