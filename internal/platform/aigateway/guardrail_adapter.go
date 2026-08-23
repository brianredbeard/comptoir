package aigateway

import (
	"context"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/usage"
)

// guardrailLister is the subset of usage.GuardrailStore the adapter needs.
// Kept as an interface so the adapter is unit-testable without a database.
type guardrailLister interface {
	ListEnabled(ctx context.Context, workspaceID uuid.UUID) ([]*usage.Guardrail, error)
}

// GuardrailStoreAdapter adapts a usage.GuardrailStore to the GuardrailReader
// interface the GuardrailStage depends on, mapping usage.Guardrail rows to the
// stage-local GuardrailRule type (which is decoupled to avoid an import cycle).
type GuardrailStoreAdapter struct {
	store guardrailLister
}

// NewGuardrailStoreAdapter wraps a guardrail store for use by the guardrail stage.
func NewGuardrailStoreAdapter(store guardrailLister) *GuardrailStoreAdapter {
	return &GuardrailStoreAdapter{store: store}
}

// ListEnabled returns the workspace's enabled guardrails as stage rules.
func (a *GuardrailStoreAdapter) ListEnabled(ctx context.Context, workspaceID uuid.UUID) ([]*GuardrailRule, error) {
	rows, err := a.store.ListEnabled(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	rules := make([]*GuardrailRule, 0, len(rows))
	for _, g := range rows {
		rules = append(rules, &GuardrailRule{
			ID:       g.ID,
			Name:     g.Name,
			RuleType: g.RuleType,
			Config:   g.Config,
			Action:   g.Action,
			Priority: g.Priority,
		})
	}
	return rules, nil
}
