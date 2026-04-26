package aigateway

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/redhat/chatplatform/internal/usage"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// UsageAdapter implements both runtime.BudgetChecker and runtime.UsageRecorder
// by wrapping a usage.Store.
type UsageAdapter struct {
	store *usage.Store
}

// NewUsageAdapter creates a usage adapter.
func NewUsageAdapter(store *usage.Store) *UsageAdapter {
	return &UsageAdapter{store: store}
}

// ValidatePricing checks if a model has pricing configured.
func (a *UsageAdapter) ValidatePricing(ctx context.Context, model string) error {
	return a.store.ValidatePricing(ctx, model)
}

// CheckBudget checks if the principal has budget remaining.
// For non-user principals (service accounts), returns BudgetResult{Exceeded: false}
// because service-account budget enforcement is deferred to Phase 8.
func (a *UsageAdapter) CheckBudget(ctx context.Context, principal core.Principal) (core.BudgetResult, error) {
	// Service accounts have no user budget rows — skip budget check for now
	if principal.SubjectType != core.SubjectTypeUser {
		return core.BudgetResult{Exceeded: false}, nil
	}

	// Check for active override first
	overrideAmount, err := a.store.GetActiveOverrideAmount(ctx, principal.ID)
	if err != nil {
		slog.Warn("failed to check budget override", "user_id", principal.ID, "error", err)
		// Continue with base budget check on error
	}

	budget, _, currentSpend, err := a.store.GetUserBudget(ctx, principal.ID)
	if err != nil {
		slog.Warn("failed to check user budget", "user_id", principal.ID, "error", err)
		return core.BudgetResult{Exceeded: false}, nil
	}

	// Use override if active, else use base budget
	effectiveBudget := budget
	if overrideAmount != nil {
		effectiveBudget = overrideAmount
	}

	if effectiveBudget == nil {
		return core.BudgetResult{Exceeded: false}, nil
	}
	if *effectiveBudget <= 0.0 {
		return core.BudgetResult{Exceeded: false}, nil
	}

	threshold := currentSpend / *effectiveBudget

	if threshold >= 1.0 {
		return core.BudgetResult{Exceeded: true}, nil
	}
	if threshold >= 0.8 {
		warning := fmt.Sprintf("Approaching monthly budget limit (%.0f%% used)", threshold*100)
		return core.BudgetResult{Exceeded: false, Warning: warning}, nil
	}
	return core.BudgetResult{Exceeded: false}, nil
}

// Record records token usage.
// For user principals, delegates to store.RecordWithActor with actor metadata.
// For service-account principals, logs usage (DB persistence deferred to Phase 8).
func (a *UsageAdapter) Record(ctx context.Context, principal core.Principal, event *core.UsageEvent) error {
	// Service accounts: log usage but don't persist to DB
	// store.RecordWithActor would fail because resolveChargebackMetadata queries the users table
	if principal.SubjectType != core.SubjectTypeUser {
		slog.Info("service account usage (not persisted)",
			"principal_id", principal.ID,
			"provider", event.ProviderName,
			"model", event.ModelID,
			"input_tokens", event.InputTokens,
			"output_tokens", event.OutputTokens,
		)
		return nil
	}

	// User principals: persist to DB with actor metadata
	actor := usage.ActorMetadata{
		PrincipalType: string(principal.SubjectType),
		PrincipalID:   principal.ID.String(),
		AuthMethod:    string(principal.AuthMethod),
	}

	return a.store.RecordWithActor(
		ctx,
		event.UserID,
		event.WorkspaceID,
		event.ProviderName,
		event.ModelID,
		event.ConversationID,
		event.MessageID,
		event.InputTokens,
		event.OutputTokens,
		actor,
	)
}
