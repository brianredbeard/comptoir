package aigateway

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/usage"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// UsageAdapter implements both runtime.BudgetChecker and runtime.UsageRecorder
// by wrapping a usage.Store.
type UsageAdapter struct {
	store             *usage.Store
	multiScopeEnabled bool // Phase 8: feature flag for multi-dimensional budget enforcement
}

// UsageAdapterOption configures a UsageAdapter.
type UsageAdapterOption func(*UsageAdapter)

// WithMultiScopeBudgets enables multi-dimensional budget enforcement (Phase 8).
func WithMultiScopeBudgets(enabled bool) UsageAdapterOption {
	return func(a *UsageAdapter) {
		a.multiScopeEnabled = enabled
	}
}

// NewUsageAdapter creates a usage adapter with default options.
func NewUsageAdapter(store *usage.Store) *UsageAdapter {
	return &UsageAdapter{
		store:             store,
		multiScopeEnabled: false, // Default: off
	}
}

// NewUsageAdapterWithOptions creates a usage adapter with custom options.
func NewUsageAdapterWithOptions(store *usage.Store, opts ...UsageAdapterOption) *UsageAdapter {
	a := &UsageAdapter{
		store:             store,
		multiScopeEnabled: false,
	}
	for _, opt := range opts {
		opt(a)
	}
	return a
}

// ValidatePricing checks if a model has pricing configured.
func (a *UsageAdapter) ValidatePricing(ctx context.Context, model string) error {
	return a.store.ValidatePricing(ctx, model)
}

// CheckBudget checks if the principal has budget remaining (single-scope, user-only).
// Deprecated: Use CheckBudgetMulti for multi-scope budget enforcement.
// Phase 8: Kept for backward compatibility when BUDGET_MULTI_SCOPE_ENABLED=false.
func (a *UsageAdapter) CheckBudget(ctx context.Context, principal core.Principal) (core.BudgetResult, error) {
	// Service accounts have no user budget rows — skip budget check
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

// CheckBudgetMulti checks budgets across all applicable scopes.
// Phase 8: Multi-dimensional budget enforcement.
// When multiScopeEnabled=false, falls back to CheckBudget (user-only).
// Evaluation order: workspace → integration_key → user → service_account.
// Returns first exceeded scope (or most severe warning).
func (a *UsageAdapter) CheckBudgetMulti(ctx context.Context, principal core.Principal, gatewayCtx core.GatewayContext) (core.BudgetResult, error) {
	// Feature flag: fall back to single-scope user budget when disabled
	if !a.multiScopeEnabled {
		return a.CheckBudget(ctx, principal)
	}

	// Determine applicable scopes from principal and gatewayCtx
	var scopes []usage.ScopeKey

	// Workspace scope (if present)
	if gatewayCtx.WorkspaceID != nil {
		scopes = append(scopes, usage.ScopeKey{
			ScopeType: "workspace",
			ScopeID:   *gatewayCtx.WorkspaceID,
		})
	}

	// Integration key scope (if present)
	if gatewayCtx.IntegrationKeyID != nil {
		scopes = append(scopes, usage.ScopeKey{
			ScopeType: "integration_key",
			ScopeID:   *gatewayCtx.IntegrationKeyID,
		})
	}

	// User scope (always present for users)
	if principal.SubjectType == core.SubjectTypeUser {
		scopes = append(scopes, usage.ScopeKey{
			ScopeType: "user",
			ScopeID:   principal.ID,
		})
	}

	// Service account scope (always present for SAs)
	if principal.SubjectType == core.SubjectTypeServiceAccount {
		scopes = append(scopes, usage.ScopeKey{
			ScopeType: "service_account",
			ScopeID:   principal.ID,
		})
	}

	if len(scopes) == 0 {
		// No budgets to check
		return core.BudgetResult{Exceeded: false}, nil
	}

	// Batch-fetch budgets
	budgets, err := a.store.GetBudgetsForRequest(ctx, scopes)
	if err != nil {
		slog.Warn("failed to get budgets for request", "error", err)
		return core.BudgetResult{Exceeded: false}, nil
	}

	// Task 11: Fallback to users.monthly_budget_usd for user scope when no unified budget exists
	// This ensures backward compatibility during migration from old budget columns
	if principal.SubjectType == core.SubjectTypeUser {
		userBudgetKey := "user:" + principal.ID.String()
		if _, exists := budgets[userBudgetKey]; !exists {
			// User has no budget in unified table — check legacy users.monthly_budget_usd column
			legacyBudget, resetDay, _, err := a.store.GetUserBudget(ctx, principal.ID)
			if err != nil {
				slog.Warn("failed to get legacy user budget", "user_id", principal.ID, "error", err)
			} else if legacyBudget != nil && *legacyBudget > 0 {
				// Add legacy budget to the map so evaluation logic processes it
				if budgets == nil {
					budgets = make(map[string]*usage.BudgetConfig)
				}
				budgets[userBudgetKey] = &usage.BudgetConfig{
					ID:                 uuid.Nil, // No ID in legacy mode
					ScopeType:          "user",
					ScopeID:            principal.ID,
					PeriodType:         "monthly",
					LimitUSD:           *legacyBudget,
					ResetDay:           resetDay,
					OverBudgetBehavior: "fail", // User budgets always fail (no fallback)
					Enabled:            true,
					CreatedAt:          time.Time{},
					UpdatedAt:          time.Time{},
				}
			}
		}
	}

	if len(budgets) == 0 {
		// No budgets configured (neither unified nor legacy)
		return core.BudgetResult{Exceeded: false}, nil
	}

	// Check each budget in evaluation order
	var scopeResults []core.ScopeResult
	var firstExceeded *core.ScopeResult
	var mostSevereWarning string

	// Evaluation order: workspace → integration_key → user → service_account
	evalOrder := []string{"workspace", "integration_key", "user", "service_account"}

	for _, scopeType := range evalOrder {
		for _, scope := range scopes {
			if scope.ScopeType != scopeType {
				continue
			}

			budgetKey := scope.ScopeType + ":" + scope.ScopeID.String()
			budget, exists := budgets[budgetKey]
			if !exists || !budget.Enabled {
				continue
			}

			// Calculate period boundaries
			periodStart, _ := usage.CalculateBudgetPeriodTyped(
				time.Now(),
				budget.PeriodType,
				budget.ResetDay,
			)

			// Get current spend for this scope
			spend, err := a.store.GetScopeSpend(ctx, scope.ScopeType, scope.ScopeID, periodStart)
			if err != nil {
				slog.Warn("failed to get scope spend", "scope_type", scope.ScopeType, "scope_id", scope.ScopeID, "error", err)
				continue
			}

			// Check threshold
			exceeded := spend >= budget.LimitUSD
			threshold := 0.0
			if budget.LimitUSD > 0 {
				threshold = spend / budget.LimitUSD
			}

			warning := ""
			if !exceeded && threshold >= 0.8 {
				warning = fmt.Sprintf("Approaching %s budget limit (%.0f%% used)", scope.ScopeType, threshold*100)
			}

			scopeResult := core.ScopeResult{
				ScopeType:    scope.ScopeType,
				ScopeID:      scope.ScopeID.String(),
				LimitUSD:     budget.LimitUSD,
				CurrentSpend: spend,
				Exceeded:     exceeded,
				Warning:      warning,
			}

			scopeResults = append(scopeResults, scopeResult)

			// Track first exceeded scope
			if exceeded && firstExceeded == nil {
				firstExceeded = &scopeResult
			}

			// Track most severe warning
			if warning != "" && mostSevereWarning == "" {
				mostSevereWarning = warning
			}
		}
	}

	// Build result
	if firstExceeded != nil {
		return core.BudgetResult{
			Exceeded:      true,
			ExceededScope: firstExceeded.ScopeType,
			Warning:       "",
			ScopeResults:  scopeResults,
		}, nil
	}

	return core.BudgetResult{
		Exceeded:      false,
		ExceededScope: "",
		Warning:       mostSevereWarning,
		ScopeResults:  scopeResults,
	}, nil
}

// Record records token usage.
// Phase 8: Now persists usage for ALL principal types (users and service accounts).
// Service account rows use user_id=NULL and actor_principal_type/actor_principal_id for identity.
func (a *UsageAdapter) Record(ctx context.Context, principal core.Principal, event *core.UsageEvent) error {
	// Build actor metadata
	actor := usage.ActorMetadata{
		PrincipalType: string(principal.SubjectType),
		PrincipalID:   principal.ID.String(),
		AuthMethod:    string(principal.AuthMethod),
	}

	// Phase 8B: build route metadata if available
	var routeMetadata *usage.RouteMetadata
	if event.DeploymentID != "" {
		routeMetadata = &usage.RouteMetadata{
			DeploymentID: event.DeploymentID,
			FallbackUsed: event.FallbackUsed,
			RetryCount:   event.RetryCount,
			Degraded:     event.Degraded,
		}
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
		event.ProviderOfferingID,
		event.ModelFamilyID,
		routeMetadata,          // Phase 8B
		event.IntegrationKeyID, // Phase 8
		event.ChargebackTags,   // Phase 8
	)
}
