package api

import (
	"strings"

	"cloud-efficiency-engine/internal/domain"
)

type AnalyzeRequest struct {
	Namespace string `json:"namespace"`

	Provider string `json:"provider"`

	Environment string `json:"environment"`

	AccountID string `json:"accountId,omitempty"`

	Region string `json:"region,omitempty"`

	ClusterName string `json:"clusterName,omitempty"`

	LookbackHours int `json:"lookbackHours"`

	StepSeconds int `json:"stepSeconds"`
}

// scopeMismatch prevents caller-supplied cloud routing outside the configured deployment.
func (r AnalyzeRequest) scopeMismatch(scope domain.AnalysisContext) string {
	fields := []struct{ name, requested, configured string }{
		{"provider", r.Provider, string(scope.Provider)},
		{"environment", r.Environment, scope.Environment},
		{"accountId", r.AccountID, scope.AccountID},
		{"region", r.Region, scope.Region},
		{"clusterName", r.ClusterName, scope.ClusterName},
	}
	for _, field := range fields {
		if requested := strings.TrimSpace(field.requested); requested != "" && requested != field.configured {
			return field.name
		}
	}
	return ""
}
