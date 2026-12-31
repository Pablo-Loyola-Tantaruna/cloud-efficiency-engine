package domain

import (
	"fmt"
	"strings"
)

type ActionPlanStatus string

const (
	ActionPlanPreview         ActionPlanStatus = "PREVIEW"
	ActionPlanPendingApproval ActionPlanStatus = "PENDING_APPROVAL"
	ActionPlanApproved        ActionPlanStatus = "APPROVED"
	ActionPlanReadyToApply    ActionPlanStatus = "READY_TO_APPLY"
	ActionPlanApplied         ActionPlanStatus = "APPLIED"
	ActionPlanFailed          ActionPlanStatus = "FAILED"
)

type ActionPlan struct {
	ID                        string           `json:"id"`
	TenantID                  string           `json:"tenantId"`
	Provider                  CloudProvider    `json:"provider"`
	Cluster                   string           `json:"cluster"`
	Status                    ActionPlanStatus `json:"status"`
	Actions                   []Action         `json:"actions"`
	TotalMonthlySavingsUSD    float64          `json:"totalMonthlySavingsUsd"`
	TotalAnnualizedSavingsUSD float64          `json:"totalAnnualizedSavingsUsd"`
	RequiresApproval          bool             `json:"requiresApproval"`
}

func (p ActionPlan) Validate() error {
	if p.ID == "" {
		return fmt.Errorf("action plan id must not be empty")
	}
	if !p.Provider.IsValid() {
		return fmt.Errorf("action plan provider must be valid")
	}
	if p.Cluster == "" {
		return fmt.Errorf("action plan cluster must not be empty")
	}
	if p.Status == "" {
		return fmt.Errorf("action plan status must not be empty")
	}
	if !validActionPlanStatus(p.Status) {
		return fmt.Errorf("unsupported action plan status %q", p.Status)
	}
	if len(p.Actions) == 0 {
		return fmt.Errorf("action plan must contain at least one action")
	}
	if err := validateActionTargets(p.Actions); err != nil {
		return err
	}
	if p.TotalMonthlySavingsUSD <= 0 || p.TotalAnnualizedSavingsUSD <= 0 {
		return fmt.Errorf("action plan savings must be greater than zero")
	}
	if !p.RequiresApproval {
		return fmt.Errorf("action plan requires explicit approval")
	}
	return nil
}

func validateActionTargets(actions []Action) error {
	// IDs select actions and define execution idempotency within a plan.
	// Repeating an ID would make that selection ambiguous and inflate savings.
	seenIDs := make(map[string]struct{}, len(actions))
	seenTargets := make(map[actionTarget]map[string]struct{}, len(actions))
	for _, action := range actions {
		if err := action.Validate(); err != nil {
			return fmt.Errorf("invalid action %q: %w", action.ID, err)
		}
		if _, exists := seenIDs[action.ID]; exists {
			return fmt.Errorf("duplicate action id %q", action.ID)
		}
		seenIDs[action.ID] = struct{}{}
		target, container, known := actionResourceTarget(action)
		if !known {
			continue
		}
		containers := seenTargets[target]
		// An implicit container may refer to the same sole container as an
		// explicit name. Do not sum those estimates or permit competing changes.
		_, exact := containers[container]
		_, implicit := containers[""]
		if exact || implicit || (container == "" && len(containers) > 0) {
			return fmt.Errorf("overlapping action target for action %q", action.ID)
		}
		if containers == nil {
			containers = make(map[string]struct{})
			seenTargets[target] = containers
		}
		containers[container] = struct{}{}
	}
	return nil
}

// The type identifies the resource dimension changed by the action. CPU and
// memory requests for the same container are independent dimensions.
type actionTarget struct {
	provider     CloudProvider
	cluster      string
	actionType   ActionType
	resource     string
	workloadType WorkloadType
}

func actionResourceTarget(action Action) (actionTarget, string, bool) {
	target := actionTarget{provider: action.Provider, cluster: action.Cluster, actionType: action.Type}
	switch action.Type {
	case ActionReduceNodeGroup:
		target.resource = action.NodeGroup
		return target, "", true
	case ActionRightsizeWorkloadCPU, ActionRightsizeWorkloadMemory:
		// Match the reference and container normalization used by the
		// Kubernetes executor without changing the persisted action identity.
		target.resource = strings.Trim(action.Workload, "/")
		target.workloadType = action.WorkloadType
		return target, strings.TrimSpace(action.Container), true
	default:
		return actionTarget{}, "", false
	}
}

func validActionPlanStatus(status ActionPlanStatus) bool {
	switch status {
	case ActionPlanPreview, ActionPlanPendingApproval, ActionPlanApproved,
		ActionPlanReadyToApply, ActionPlanApplied, ActionPlanFailed:
		return true
	default:
		return false
	}
}

func CanTransitionActionPlan(from, to ActionPlanStatus) bool {
	switch from {
	case ActionPlanPreview:
		return to == ActionPlanPendingApproval
	case ActionPlanPendingApproval:
		return to == ActionPlanApproved || to == ActionPlanFailed
	case ActionPlanApproved:
		return to == ActionPlanReadyToApply || to == ActionPlanFailed
	case ActionPlanReadyToApply:
		return to == ActionPlanApplied || to == ActionPlanFailed
	case ActionPlanApplied, ActionPlanFailed:
		return false
	default:
		return false
	}
}
