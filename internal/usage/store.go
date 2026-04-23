package usage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PoolInterface abstracts pgxpool for testing
type PoolInterface interface {
	Exec(ctx context.Context, sql string, arguments ...interface{}) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...interface{}) pgx.Row
	Query(ctx context.Context, sql string, args ...interface{}) (pgx.Rows, error)
}

// Store handles token_usage table persistence
type Store struct {
	pool PoolInterface
}

// ErrPricingNotConfigured is returned when a model has no pricing configuration
var ErrPricingNotConfigured = errors.New("pricing not configured")

// NewStore creates a new usage store
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// ChargebackMetadata holds immutable chargeback attribution data
type ChargebackMetadata struct {
	WorkspaceIDSnapshot *uuid.UUID
	WorkspaceName       string
	CostCenter          *string
}

// ActorMetadata holds actor principal information for audit and accounting
type ActorMetadata struct {
	PrincipalType string
	PrincipalID   string
	AuthMethod    string
}

// resolveChargebackMetadata determines workspace and cost-center attribution
func (s *Store) resolveChargebackMetadata(ctx context.Context, userID uuid.UUID, workspaceID *uuid.UUID) (ChargebackMetadata, error) {
	if workspaceID == nil {
		var costCenter *string
		err := s.pool.QueryRow(ctx, `
			SELECT NULLIF(BTRIM(default_cost_center), '')
			FROM users
			WHERE id = $1
		`, userID).Scan(&costCenter)
		if err != nil {
			return ChargebackMetadata{}, fmt.Errorf("resolve personal chargeback metadata: %w", err)
		}

		return ChargebackMetadata{
			WorkspaceIDSnapshot: nil,
			WorkspaceName:       "Personal",
			CostCenter:          costCenter,
		}, nil
	}

	var meta ChargebackMetadata
	err := s.pool.QueryRow(ctx, `
		SELECT
			ws.name,
			COALESCE(
				NULLIF(BTRIM(ws.cost_center), ''),
				NULLIF(BTRIM(u.default_cost_center), '')
			)
		FROM users u
		JOIN workspaces ws ON ws.id = $2
		WHERE u.id = $1
	`, userID, *workspaceID).Scan(&meta.WorkspaceName, &meta.CostCenter)
	if err != nil {
		return ChargebackMetadata{}, fmt.Errorf("resolve workspace chargeback metadata: %w", err)
	}

	meta.WorkspaceIDSnapshot = workspaceID
	return meta, nil
}

// Record inserts a usage record with cost calculation.
// Falls back to zero cost if pricing lookup fails (provider may return aliased model IDs).
// Use ValidatePricing for upfront rejection of unpriced models.
// Deprecated: Use RecordWithActor to include principal metadata.
func (s *Store) Record(ctx context.Context, userID uuid.UUID, workspaceID *uuid.UUID, providerName, modelID string, conversationID, messageID uuid.UUID, inputTokens, outputTokens int) error {
	// Default actor metadata for backward compatibility
	actorMeta := ActorMetadata{
		PrincipalType: "user",
		PrincipalID:   userID.String(),
		AuthMethod:    "unknown",
	}
	return s.RecordWithActor(ctx, userID, workspaceID, providerName, modelID, conversationID, messageID, inputTokens, outputTokens, actorMeta)
}

// RecordWithActor inserts a usage record with actor principal metadata.
// Falls back to zero cost if pricing lookup fails.
func (s *Store) RecordWithActor(ctx context.Context, userID uuid.UUID, workspaceID *uuid.UUID, providerName, modelID string, conversationID, messageID uuid.UUID, inputTokens, outputTokens int, actor ActorMetadata) error {
	inputRate, outputRate, providerID, err := s.LookupCostRates(ctx, providerName, modelID)
	if err != nil {
		// Model not found or aliased by provider — record with zero cost rather than dropping the row
		providerID = uuid.Nil
		inputRate = nil
		outputRate = nil
	}

	meta, err := s.resolveChargebackMetadata(ctx, userID, workspaceID)
	if err != nil {
		return err
	}

	costUSD := CalculateCost(inputTokens, outputTokens, inputRate, outputRate)

	_, err = s.pool.Exec(ctx, `
		INSERT INTO token_usage (
			user_id,
			workspace_id,
			workspace_id_snapshot,
			workspace_name,
			provider_id,
			model_id,
			conversation_id,
			message_id,
			input_tokens,
			output_tokens,
			cost_usd,
			cost_center,
			actor_principal_type,
			actor_principal_id,
			auth_method
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
	`, userID, workspaceID, meta.WorkspaceIDSnapshot, meta.WorkspaceName, providerID, modelID, conversationID, messageID, inputTokens, outputTokens, costUSD, meta.CostCenter, actor.PrincipalType, actor.PrincipalID, actor.AuthMethod)
	if err != nil {
		return fmt.Errorf("record usage: %w", err)
	}
	return nil
}

// ValidatePricing checks if a model has pricing configured
func (s *Store) ValidatePricing(ctx context.Context, fullModelID string) error {
	providerName := ""
	modelID := fullModelID

	parts := strings.SplitN(fullModelID, "/", 2)
	if len(parts) == 2 && parts[0] != "models" {
		providerName = parts[0]
		modelID = parts[1]
	}

	inputRate, outputRate, _, err := s.LookupCostRates(ctx, providerName, modelID)
	if err != nil {
		return ErrPricingNotConfigured
	}
	if inputRate == nil || outputRate == nil {
		return ErrPricingNotConfigured
	}
	return nil
}

// LookupCostRates returns cost rates for a provider/model pair.
// Returns nil pointers if rates are not configured (cost is $0).
// If providerName is empty or lookup by name fails, falls back to model_id-only lookup.
func (s *Store) LookupCostRates(ctx context.Context, providerName, modelID string) (inputRate *float64, outputRate *float64, providerID uuid.UUID, err error) {
	if providerName != "" {
		err = s.pool.QueryRow(ctx, `
			SELECT pm.cost_per_input_token, pm.cost_per_output_token, mp.id
			FROM provider_models pm
			JOIN model_providers mp ON pm.provider_id = mp.id
			WHERE mp.name = $1 AND pm.model_id = $2
		`, providerName, modelID).Scan(&inputRate, &outputRate, &providerID)
		if err == nil {
			return inputRate, outputRate, providerID, nil
		}
	}

	// Fallback: look up by model_id alone (model_ids are unique across providers)
	err = s.pool.QueryRow(ctx, `
		SELECT pm.cost_per_input_token, pm.cost_per_output_token, mp.id
		FROM provider_models pm
		JOIN model_providers mp ON pm.provider_id = mp.id
		WHERE pm.model_id = $1
	`, modelID).Scan(&inputRate, &outputRate, &providerID)
	if err != nil {
		return nil, nil, uuid.Nil, fmt.Errorf("lookup cost rates: %w", err)
	}
	return inputRate, outputRate, providerID, nil
}

// CalculateCost computes cost from tokens and rates. Nil rates = $0.
func CalculateCost(inputTokens, outputTokens int, inputRate, outputRate *float64) float64 {
	cost := 0.0
	if inputRate != nil {
		cost += float64(inputTokens) * (*inputRate)
	}
	if outputRate != nil {
		cost += float64(outputTokens) * (*outputRate)
	}
	return cost
}

// SplitModelID splits "provider_name/model_id" format
func SplitModelID(fullModelID string) (providerName, modelID string, err error) {
	parts := strings.SplitN(fullModelID, "/", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid model ID format: %s (expected provider/model)", fullModelID)
	}
	return parts[0], parts[1], nil
}

// ListAllUserBudgets returns all users with budget configuration and current spend
func (s *Store) ListAllUserBudgets(ctx context.Context) ([]BudgetUserInfo, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.email, u.display_name, u.monthly_budget_usd, u.budget_reset_day,
		       u.default_cost_center, COALESCE(SUM(tu.cost_usd), 0) as current_spend
		FROM users u
		LEFT JOIN token_usage tu ON tu.user_id = u.id
		  AND tu.created_at >= (
		    CASE
		      WHEN EXTRACT(DAY FROM NOW()) >= u.budget_reset_day
		      THEN DATE_TRUNC('month', NOW()) + (u.budget_reset_day - 1 || ' days')::interval
		      ELSE DATE_TRUNC('month', NOW()) - INTERVAL '1 month' + (u.budget_reset_day - 1 || ' days')::interval
		    END
		  )
		GROUP BY u.id, u.email, u.display_name, u.monthly_budget_usd, u.budget_reset_day, u.default_cost_center
		ORDER BY u.email
	`)
	if err != nil {
		return nil, fmt.Errorf("list user budgets: %w", err)
	}
	defer rows.Close()

	var users []BudgetUserInfo
	for rows.Next() {
		var u BudgetUserInfo
		if err := rows.Scan(&u.UserID, &u.Email, &u.DisplayName, &u.MonthlyBudget, &u.BudgetResetDay, &u.DefaultCostCenter, &u.CurrentSpend); err != nil {
			return nil, fmt.Errorf("scan user budget: %w", err)
		}

		// Calculate percent and status
		if u.MonthlyBudget != nil && *u.MonthlyBudget > 0 {
			u.PercentUsed = u.CurrentSpend / *u.MonthlyBudget
			if u.PercentUsed >= 1.0 {
				u.Status = "exceeded"
			} else if u.PercentUsed >= 0.8 {
				u.Status = "warning"
			} else {
				u.Status = "ok"
			}
		} else {
			u.PercentUsed = 0
			u.Status = "ok"
		}

		users = append(users, u)
	}
	return users, rows.Err()
}

// SetUserBudget updates a user's monthly budget configuration
func (s *Store) SetUserBudget(ctx context.Context, userID uuid.UUID, budget *float64, resetDay int) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE users
		SET monthly_budget_usd = $1, budget_reset_day = $2
		WHERE id = $3
	`, budget, resetDay, userID)
	if err != nil {
		return fmt.Errorf("set user budget: %w", err)
	}
	return nil
}

// BudgetUserInfo represents a user with budget configuration
type BudgetUserInfo struct {
	UserID            uuid.UUID `json:"user_id"`
	Email             string    `json:"email"`
	DisplayName       string    `json:"display_name"`
	MonthlyBudget     *float64  `json:"monthly_budget_usd,omitempty"`
	BudgetResetDay    int       `json:"budget_reset_day"`
	DefaultCostCenter *string   `json:"default_cost_center,omitempty"`
	CurrentSpend      float64   `json:"current_spend"`
	PercentUsed       float64   `json:"percent_used"`
	Status            string    `json:"status"` // "ok", "warning", "exceeded"
}

// BudgetOverride represents a temporary budget increase
type BudgetOverride struct {
	ID          uuid.UUID  `json:"id"`
	UserID      uuid.UUID  `json:"user_id"`
	OverrideUSD float64    `json:"override_usd"`
	ExpiresAt   time.Time  `json:"expires_at"`
	GrantedBy   *uuid.UUID `json:"granted_by,omitempty"`
	Reason      string     `json:"reason"`
	CreatedAt   time.Time  `json:"created_at"`
}

// CreateOverride inserts a new budget override
func (s *Store) CreateOverride(ctx context.Context, userID uuid.UUID, overrideUSD float64, expiresAt time.Time, grantedBy *uuid.UUID, reason string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO budget_overrides (user_id, override_usd, expires_at, granted_by, reason)
		VALUES ($1, $2, $3, $4, $5)
	`, userID, overrideUSD, expiresAt, grantedBy, reason)
	if err != nil {
		return fmt.Errorf("create budget override: %w", err)
	}
	return nil
}

// GetActiveOverride returns the most recent non-expired override for a user
func (s *Store) GetActiveOverride(ctx context.Context, userID uuid.UUID) (*BudgetOverride, error) {
	var override BudgetOverride
	err := s.pool.QueryRow(ctx, `
		SELECT override_usd, expires_at
		FROM budget_overrides
		WHERE user_id = $1 AND expires_at > NOW()
		ORDER BY created_at DESC
		LIMIT 1
	`, userID).Scan(&override.OverrideUSD, &override.ExpiresAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get active override: %w", err)
	}
	override.UserID = userID
	return &override, nil
}

// ListOverrides returns all overrides for a user (active and expired)
func (s *Store) ListOverrides(ctx context.Context, userID uuid.UUID) ([]BudgetOverride, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, override_usd, expires_at, granted_by, reason, created_at
		FROM budget_overrides
		WHERE user_id = $1
		ORDER BY created_at DESC
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("list overrides: %w", err)
	}
	defer rows.Close()

	var overrides []BudgetOverride
	for rows.Next() {
		var o BudgetOverride
		if err := rows.Scan(&o.ID, &o.UserID, &o.OverrideUSD, &o.ExpiresAt, &o.GrantedBy, &o.Reason, &o.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan override: %w", err)
		}
		overrides = append(overrides, o)
	}
	return overrides, rows.Err()
}

// GetActiveOverrideAmount returns the override amount for an active override (interface compatibility for chat package)
func (s *Store) GetActiveOverrideAmount(ctx context.Context, userID uuid.UUID) (*float64, error) {
	override, err := s.GetActiveOverride(ctx, userID)
	if err != nil {
		return nil, err
	}
	if override == nil {
		return nil, nil
	}
	return &override.OverrideUSD, nil
}
