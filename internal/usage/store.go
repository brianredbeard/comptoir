package usage

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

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

// NewStore creates a new usage store
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Record inserts a usage record with cost calculation
func (s *Store) Record(ctx context.Context, userID uuid.UUID, workspaceID *uuid.UUID, providerName, modelID string, conversationID, messageID uuid.UUID, inputTokens, outputTokens int, costCenter string) error {
	// Look up provider ID and cost rates
	inputRate, outputRate, providerID, err := s.LookupCostRates(ctx, providerName, modelID)
	if err != nil {
		// Model not found or not configured - log warning but record with zero cost
		slog.Warn("cost rates not found for model", "provider", providerName, "model", modelID, "error", err)
		providerID = uuid.Nil
		inputRate = nil
		outputRate = nil
	}

	// Calculate cost
	costUSD := CalculateCost(inputTokens, outputTokens, inputRate, outputRate)

	// Log warning if usage is zero (provider might not be returning tokens)
	if inputTokens == 0 && outputTokens == 0 {
		slog.Warn("recording zero token usage", "provider", providerName, "model", modelID, "message_id", messageID)
	}

	// Insert record
	_, err = s.pool.Exec(ctx, `
		INSERT INTO token_usage (user_id, workspace_id, provider_id, model_id, conversation_id, message_id,
		                         input_tokens, output_tokens, cost_usd, cost_center)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`, userID, workspaceID, providerID, modelID, conversationID, messageID, inputTokens, outputTokens, costUSD, costCenter)
	if err != nil {
		return fmt.Errorf("record usage: %w", err)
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
