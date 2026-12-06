package usage

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// BudgetConfig represents a budget configuration from the budgets table.
type BudgetConfig struct {
	ID                 uuid.UUID
	ScopeType          string
	ScopeID            uuid.UUID
	PeriodType         string
	LimitUSD           float64
	ResetDay           int
	OverBudgetBehavior string
	Enabled            bool
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// GetBudget retrieves a single budget configuration by scope type and ID.
// Returns nil if no budget is configured for this scope.
func (s *Store) GetBudget(ctx context.Context, scopeType string, scopeID uuid.UUID) (*BudgetConfig, error) {
	var b BudgetConfig
	err := s.pool.QueryRow(ctx, `
		SELECT id, scope_type, scope_id, period_type, limit_usd, reset_day,
		       over_budget_behavior, enabled, created_at, updated_at
		FROM budgets
		WHERE scope_type = $1 AND scope_id = $2
	`, scopeType, scopeID).Scan(
		&b.ID, &b.ScopeType, &b.ScopeID, &b.PeriodType, &b.LimitUSD, &b.ResetDay,
		&b.OverBudgetBehavior, &b.Enabled, &b.CreatedAt, &b.UpdatedAt,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get budget for %s:%s: %w", scopeType, scopeID, err)
	}
	return &b, nil
}

// GetBudgetsForRequest retrieves all budgets for a list of (scope_type, scope_id) pairs.
// Returns a map keyed by "scope_type:scope_id" for fast lookup.
func (s *Store) GetBudgetsForRequest(ctx context.Context, scopes []ScopeKey) (map[string]*BudgetConfig, error) {
	if len(scopes) == 0 {
		return map[string]*BudgetConfig{}, nil
	}

	// Build bulk query with UNNEST for efficient batch lookup
	scopeTypes := make([]string, len(scopes))
	scopeIDs := make([]uuid.UUID, len(scopes))
	for i, s := range scopes {
		scopeTypes[i] = s.ScopeType
		scopeIDs[i] = s.ScopeID
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, scope_type, scope_id, period_type, limit_usd, reset_day,
		       over_budget_behavior, enabled, created_at, updated_at
		FROM budgets
		WHERE (scope_type, scope_id) IN (
			SELECT unnest($1::text[]), unnest($2::uuid[])
		)
	`, scopeTypes, scopeIDs)
	if err != nil {
		return nil, fmt.Errorf("get budgets for request: %w", err)
	}
	defer rows.Close()

	result := make(map[string]*BudgetConfig)
	for rows.Next() {
		var b BudgetConfig
		if err := rows.Scan(
			&b.ID, &b.ScopeType, &b.ScopeID, &b.PeriodType, &b.LimitUSD, &b.ResetDay,
			&b.OverBudgetBehavior, &b.Enabled, &b.CreatedAt, &b.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan budget: %w", err)
		}
		key := b.ScopeType + ":" + b.ScopeID.String()
		result[key] = &b
	}

	return result, rows.Err()
}

// ScopeKey identifies a budget scope.
type ScopeKey struct {
	ScopeType string
	ScopeID   uuid.UUID
}

// GetScopeSpend aggregates current-period spend for a given scope.
// Returns total USD spent from periodStart to now.
// Each scope type uses a different WHERE clause based on how spend is tracked in token_usage.
func (s *Store) GetScopeSpend(ctx context.Context, scopeType string, scopeID uuid.UUID, periodStart time.Time) (float64, error) {
	var query string

	switch scopeType {
	case "user":
		query = `
			SELECT COALESCE(SUM(cost_usd), 0)
			FROM token_usage
			WHERE user_id = $1 AND actor_principal_type = 'user' AND created_at >= $2
		`
	case "workspace":
		query = `
			SELECT COALESCE(SUM(cost_usd), 0)
			FROM token_usage
			WHERE workspace_id = $1 AND created_at >= $2
		`
	case "service_account":
		query = `
			SELECT COALESCE(SUM(cost_usd), 0)
			FROM token_usage
			WHERE actor_principal_type = 'service_account' AND actor_principal_id = $1::text AND created_at >= $2
		`
	case "integration_key":
		query = `
			SELECT COALESCE(SUM(cost_usd), 0)
			FROM token_usage
			WHERE integration_key_id = $1 AND created_at >= $2
		`
	case "provider":
		query = `
			SELECT COALESCE(SUM(cost_usd), 0)
			FROM token_usage
			WHERE provider_id = $1 AND created_at >= $2
		`
	case "deployment":
		query = `
			SELECT COALESCE(SUM(cost_usd), 0)
			FROM token_usage
			WHERE deployment_id = $1 AND created_at >= $2
		`
	default:
		return 0, fmt.Errorf("unsupported scope type: %s", scopeType)
	}

	var spend float64
	err := s.pool.QueryRow(ctx, query, scopeID, periodStart).Scan(&spend)
	if err != nil {
		return 0, fmt.Errorf("get %s scope spend: %w", scopeType, err)
	}
	return spend, nil
}

// CheckWorkspaceBudget evaluates the active workspace budget for a request.
// It is used by the native chat path, which does not go through the gateway
// BudgetAuthzStage. Returns exceeded, a warning at 80%, and an error; callers
// must fail closed on error.
func (s *Store) CheckWorkspaceBudget(ctx context.Context, workspaceID uuid.UUID) (bool, string, error) {
	budget, err := s.GetBudget(ctx, "workspace", workspaceID)
	if err != nil {
		return false, "", err
	}
	if budget == nil || !budget.Enabled || budget.LimitUSD <= 0 {
		return false, "", nil
	}
	periodStart, _ := CalculateBudgetPeriodTyped(time.Now(), budget.PeriodType, budget.ResetDay)
	spend, err := s.GetScopeSpend(ctx, "workspace", workspaceID, periodStart)
	if err != nil {
		return false, "", err
	}
	if spend >= budget.LimitUSD {
		return true, "", nil
	}
	if spend/budget.LimitUSD >= 0.8 {
		return false, fmt.Sprintf("Approaching workspace budget limit (%.0f%% used)", (spend/budget.LimitUSD)*100), nil
	}
	return false, "", nil
}
