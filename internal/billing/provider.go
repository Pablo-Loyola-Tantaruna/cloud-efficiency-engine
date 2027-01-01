package billing

import (
	"context"
	"time"

	"cloud-efficiency-engine/internal/domain"
)

type CostQuery struct {
	Start time.Time

	End time.Time

	Service string
}

type CostPeriod struct {
	Start time.Time `json:"start"`

	End time.Time `json:"end"`

	Service string `json:"service"`

	AmountUSD float64 `json:"amountUsd"`

	Unit string `json:"unit"`

	Estimated bool `json:"estimated"`
}

// CostScope describes the scope of the billing query, not an authorization boundary.
type CostScope string

const (
	ScopeCredentialVisible CostScope = "CREDENTIAL_VISIBLE"
	ScopeAccount           CostScope = "ACCOUNT"
	ScopeProject           CostScope = "PROJECT"
	// ScopeCluster requires evidence that the amount covers the analyzed cluster only.
	ScopeCluster CostScope = "CLUSTER"
)

type CostReport struct {
	// Missing or unrecognized scope does not establish cluster cost.
	Scope CostScope `json:"scope,omitempty"`

	Provider domain.CloudProvider `json:"provider"`

	Start time.Time `json:"start"`

	End time.Time `json:"end"`

	Currency string `json:"currency"`

	TotalUSD float64 `json:"totalUsd"`

	Estimated bool `json:"estimated"`

	Periods []CostPeriod `json:"periods"`
}

type Provider interface {
	GetCost(
		ctx context.Context,
		query CostQuery,
	) (CostReport, error)
}

type ContextAwareProvider interface {
	GetCostWithContext(
		ctx context.Context,
		analysisContext domain.AnalysisContext,
		query CostQuery,
	) (CostReport, error)
}
