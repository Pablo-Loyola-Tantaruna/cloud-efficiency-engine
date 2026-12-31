package actions

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"cloud-efficiency-engine/internal/domain"
)

func BuildActionPlan(provider domain.CloudProvider, cluster string, actions []domain.Action) (domain.ActionPlan, error) {
	cluster = strings.TrimSpace(cluster)
	if !provider.IsValid() {
		return domain.ActionPlan{}, fmt.Errorf("provider must be valid")
	}
	if cluster == "" {
		return domain.ActionPlan{}, fmt.Errorf("cluster must not be empty")
	}
	if len(actions) == 0 {
		return domain.ActionPlan{}, fmt.Errorf("at least one action is required")
	}

	validated := make([]domain.Action, len(actions))
	copy(validated, actions)
	var monthly float64
	var annual float64
	for i := range validated {
		if err := validated[i].Validate(); err != nil {
			return domain.ActionPlan{}, fmt.Errorf("action %q: %w", validated[i].ID, err)
		}
		if validated[i].Provider != provider || validated[i].Cluster != cluster {
			return domain.ActionPlan{}, fmt.Errorf("action %q does not belong to provider %q and cluster %q", validated[i].ID, provider, cluster)
		}
		monthly += validated[i].MonthlySavingsUSD
		annual += validated[i].AnnualizedSavingsUSD
	}

	plan := domain.ActionPlan{
		ID:                        actionPlanID(provider, cluster, validated),
		Provider:                  provider,
		Cluster:                   cluster,
		Status:                    domain.ActionPlanPreview,
		Actions:                   validated,
		TotalMonthlySavingsUSD:    monthly,
		TotalAnnualizedSavingsUSD: annual,
		RequiresApproval:          true,
	}
	if err := plan.Validate(); err != nil {
		return domain.ActionPlan{}, err
	}
	return plan, nil
}

func actionPlanID(provider domain.CloudProvider, cluster string, actions []domain.Action) string {
	h := sha256.New()
	_, _ = h.Write([]byte(string(provider)))
	_, _ = h.Write([]byte("\x00"))
	_, _ = h.Write([]byte(cluster))
	for _, action := range actions {
		_, _ = h.Write([]byte("\x00"))
		_, _ = h.Write([]byte(action.ID))
	}
	return "plan-" + hex.EncodeToString(h.Sum(nil))[:16]
}

// ScopedActionPlanID identifies an authenticated plan by its tenant and full
// action definitions. The versioned prefix distinguishes new plans from the
// legacy IDs based only on provider, cluster and action IDs.
func ScopedActionPlanID(plan domain.ActionPlan) (string, error) {
	if strings.TrimSpace(plan.TenantID) == "" {
		return "", fmt.Errorf("action plan tenant must not be empty")
	}
	seed, err := json.Marshal(struct {
		TenantID string
		Provider domain.CloudProvider
		Cluster  string
		Actions  []domain.Action
	}{TenantID: plan.TenantID, Provider: plan.Provider, Cluster: plan.Cluster, Actions: plan.Actions})
	if err != nil {
		return "", fmt.Errorf("encode action plan identity: %w", err)
	}
	sum := sha256.Sum256(seed)
	return "plan-v2-" + hex.EncodeToString(sum[:16]), nil
}
