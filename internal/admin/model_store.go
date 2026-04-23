package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/internal/platform/vault"
)

// ProviderModel represents a model in the provider_models table
type ProviderModel struct {
	ID                  uuid.UUID `json:"id"`
	ProviderID          uuid.UUID `json:"provider_id"`
	ModelID             string    `json:"model_id"`
	DisplayName         string    `json:"display_name"`
	IsEnabled           bool      `json:"is_enabled"`
	MaxContextTokens    *int      `json:"max_context_tokens,omitempty"`
	CostPerInputToken   *float64  `json:"cost_per_input_token,omitempty"`
	CostPerOutputToken  *float64  `json:"cost_per_output_token,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
}

// ModelConfig represents model configuration from wizard Step 4
type ModelConfig struct {
	ModelID            string   `json:"model_id"`
	DisplayName        string   `json:"display_name"`
	IsEnabled          bool     `json:"is_enabled"`
	MaxContextTokens   *int     `json:"max_context_tokens,omitempty"`
	CostPerInputToken  *float64 `json:"cost_per_input_token,omitempty"`
	CostPerOutputToken *float64 `json:"cost_per_output_token,omitempty"`
}

// ModelConfigWire is the API-boundary representation of model config.
// Cost fields are strings to preserve decimal precision (see plan D2).
type ModelConfigWire struct {
	ModelID            string  `json:"model_id"`
	DisplayName        string  `json:"display_name"`
	IsEnabled          bool    `json:"is_enabled"`
	MaxContextTokens   *int    `json:"max_context_tokens,omitempty"`
	CostPerInputToken  *string `json:"cost_per_input_token,omitempty"`
	CostPerOutputToken *string `json:"cost_per_output_token,omitempty"`
}

// CreateProviderRequest is the full wizard payload for creating a provider
type CreateProviderRequest struct {
	Name                    string            `json:"name"`
	Type                    string            `json:"type"`
	EndpointURL             string            `json:"endpoint_url,omitempty"`
	AuthMethod              string            `json:"auth_method,omitempty"`
	Credentials             map[string]string `json:"credentials"`
	DefaultMaxContextTokens int               `json:"default_max_context_tokens"`
	Models                  []ModelConfigWire `json:"models"`
}

// ModelStore handles provider_models persistence
// ModelPool abstracts pgxpool for testing
type ModelPool interface {
	Exec(ctx context.Context, sql string, arguments ...interface{}) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...interface{}) pgx.Row
	Query(ctx context.Context, sql string, args ...interface{}) (pgx.Rows, error)
}

type ModelStore struct {
	pool ModelPool
}

// NewModelStore creates a new model store
func NewModelStore(pool *pgxpool.Pool) *ModelStore {
	return &ModelStore{pool: pool}
}

// CreateModels bulk inserts provider_models rows
func (s *ModelStore) CreateModels(ctx context.Context, providerID uuid.UUID, models []ModelConfig) error {
	for _, m := range models {
		_, err := s.pool.Exec(ctx, `
			INSERT INTO provider_models (provider_id, model_id, display_name, is_enabled, max_context_tokens, cost_per_input_token, cost_per_output_token)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (provider_id, model_id) DO NOTHING
		`, providerID, m.ModelID, m.DisplayName, m.IsEnabled, m.MaxContextTokens, m.CostPerInputToken, m.CostPerOutputToken)
		if err != nil {
			return fmt.Errorf("insert model %s: %w", m.ModelID, err)
		}
	}
	return nil
}

// ListModels returns all models for a provider
func (s *ModelStore) ListModels(ctx context.Context, providerID uuid.UUID) ([]*ProviderModel, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, provider_id, model_id, display_name, is_enabled, max_context_tokens,
		       cost_per_input_token, cost_per_output_token, created_at
		FROM provider_models WHERE provider_id = $1 ORDER BY model_id
	`, providerID)
	if err != nil {
		return nil, fmt.Errorf("list models: %w", err)
	}
	defer rows.Close()

	var models []*ProviderModel
	for rows.Next() {
		m := &ProviderModel{}
		if err := rows.Scan(&m.ID, &m.ProviderID, &m.ModelID, &m.DisplayName,
			&m.IsEnabled, &m.MaxContextTokens, &m.CostPerInputToken,
			&m.CostPerOutputToken, &m.CreatedAt); err != nil {
			return nil, err
		}
		models = append(models, m)
	}
	return models, rows.Err()
}

// ListEnabledModels returns enabled models across all enabled providers
func (s *ModelStore) ListEnabledModels(ctx context.Context) ([]*EnabledModel, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT pm.model_id, pm.display_name, pm.max_context_tokens, mp.name as provider_name,
		       mp.default_max_context_tokens
		FROM provider_models pm
		JOIN model_providers mp ON pm.provider_id = mp.id
		WHERE pm.is_enabled = true AND mp.is_enabled = true
		ORDER BY mp.name, pm.model_id
	`)
	if err != nil {
		return nil, fmt.Errorf("list enabled models: %w", err)
	}
	defer rows.Close()

	var models []*EnabledModel
	for rows.Next() {
		m := &EnabledModel{}
		if err := rows.Scan(&m.ModelID, &m.DisplayName, &m.MaxContextTokens,
			&m.ProviderName, &m.DefaultMaxContextTokens); err != nil {
			return nil, err
		}
		models = append(models, m)
	}
	return models, rows.Err()
}

// EnabledModel represents a model visible to users in the model picker
type EnabledModel struct {
	ModelID                 string `json:"model_id"`
	DisplayName             string `json:"display_name"`
	MaxContextTokens        *int   `json:"max_context_tokens,omitempty"`
	ProviderName            string `json:"provider_name"`
	DefaultMaxContextTokens *int   `json:"default_max_context_tokens,omitempty"`
}

// GetModelLimit returns the effective context limit for a model
func (s *ModelStore) GetModelLimit(ctx context.Context, providerName, modelID string) (int, error) {
	var modelLimit *int
	var providerDefault *int
	err := s.pool.QueryRow(ctx, `
		SELECT pm.max_context_tokens, mp.default_max_context_tokens
		FROM provider_models pm
		JOIN model_providers mp ON pm.provider_id = mp.id
		WHERE mp.name = $1 AND pm.model_id = $2 AND pm.is_enabled = true
	`, providerName, modelID).Scan(&modelLimit, &providerDefault)
	if err != nil {
		return 0, fmt.Errorf("get model limit: %w", err)
	}

	if modelLimit != nil {
		return *modelLimit, nil
	}
	if providerDefault != nil {
		return *providerDefault, nil
	}
	return 32768, nil // fallback default
}

// RefreshModels adds newly discovered models, preserving existing configuration.
// Internal providers (vllm, ramalama) default to enabled; external providers default to disabled.
func (s *ModelStore) RefreshModels(ctx context.Context, providerID uuid.UUID, discovered []ModelConfig, providerType ...string) (int, error) {
	// Internal providers auto-enable new models
	defaultEnabled := false
	if len(providerType) > 0 {
		ptype := providerType[0]
		if ptype == "vllm" || ptype == "ramalama" {
			defaultEnabled = true
		}
	}

	added := 0
	for _, d := range discovered {
		tag, err := s.pool.Exec(ctx, `
			INSERT INTO provider_models (provider_id, model_id, display_name, is_enabled)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (provider_id, model_id) DO NOTHING
		`, providerID, d.ModelID, d.DisplayName, defaultEnabled)
		if err != nil {
			return added, fmt.Errorf("refresh model %s: %w", d.ModelID, err)
		}
		if tag.RowsAffected() > 0 {
			added++
		}
	}
	return added, nil
}

// GetModel returns a single provider model by provider ID and model ID.
// Returns (nil, nil) when no matching row exists.
func (s *ModelStore) GetModel(ctx context.Context, providerID uuid.UUID, modelID string) (*ProviderModel, error) {
	m := &ProviderModel{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, provider_id, model_id, display_name, is_enabled, max_context_tokens,
		       cost_per_input_token, cost_per_output_token, created_at
		FROM provider_models WHERE provider_id = $1 AND model_id = $2
	`, providerID, modelID).Scan(&m.ID, &m.ProviderID, &m.ModelID, &m.DisplayName,
		&m.IsEnabled, &m.MaxContextTokens, &m.CostPerInputToken,
		&m.CostPerOutputToken, &m.CreatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get model: %w", err)
	}
	return m, nil
}

// UpdateModel updates an existing model's configuration including cost fields
func (s *ModelStore) UpdateModel(ctx context.Context, providerID uuid.UUID, modelID string, displayName string, maxContextTokens *int, isEnabled bool, costPerInputToken *float64, costPerOutputToken *float64) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE provider_models
		SET display_name=$3, max_context_tokens=$4, is_enabled=$5,
		    cost_per_input_token=$6, cost_per_output_token=$7
		WHERE provider_id=$1 AND model_id=$2
	`, providerID, modelID, displayName, maxContextTokens, isEnabled, costPerInputToken, costPerOutputToken)
	if err != nil {
		return fmt.Errorf("update model: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("model not found")
	}
	return nil
}

// StoreCredentials saves provider credentials to Vault (preferred) or encrypted DB fallback.
// Returns the vault path if stored in Vault, or empty string if stored in DB.
// VaultClient parameter must implement both SetSecret and GetSecret (defined in handler.go).
func StoreCredentials(ctx context.Context, vaultClient interface{ SetSecret(string, map[string]interface{}) error }, providerName string, credentials map[string]string) (vaultPath string, encrypted []byte, err error) {
	credJSON, err := json.Marshal(credentials)
	if err != nil {
		return "", nil, fmt.Errorf("marshal credentials: %w", err)
	}

	// Try Vault first
	if vaultClient != nil {
		vaultPath = fmt.Sprintf("secret/data/chatplatform/providers/%s", providerName)
		data := make(map[string]interface{}, len(credentials))
		for k, v := range credentials {
			data[k] = v
		}
		if err := vaultClient.SetSecret(vaultPath, data); err == nil {
			return vaultPath, nil, nil
		}
		// Vault failed, fall through to encrypted DB
	}

	// Fallback: encrypt and store in DB
	encrypted, err = vault.Encrypt(credJSON)
	if err != nil {
		return "", nil, fmt.Errorf("encrypt credentials: %w", err)
	}
	return "", encrypted, nil
}
