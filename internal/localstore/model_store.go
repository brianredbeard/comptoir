package localstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/admin"
)

// ModelStore implements admin.ModelStoreInterface using SQLite
type ModelStore struct {
	db *sql.DB
}

func NewModelStore(db *sql.DB) *ModelStore {
	return &ModelStore{db: db}
}

func (s *ModelStore) CreateModels(ctx context.Context, providerID uuid.UUID, models []admin.ModelConfig) error {
	for _, m := range models {
		id := uuid.New()
		_, err := s.db.ExecContext(ctx, `
			INSERT INTO provider_models (id, provider_id, model_id, display_name, is_enabled, max_context_tokens, cost_per_input_token, cost_per_output_token, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (provider_id, model_id) DO NOTHING
		`, id, providerID, m.ModelID, m.DisplayName, m.IsEnabled, m.MaxContextTokens, m.CostPerInputToken, m.CostPerOutputToken, time.Now())
		if err != nil {
			return fmt.Errorf("insert model %s: %w", m.ModelID, err)
		}
	}
	return nil
}

func (s *ModelStore) ListModels(ctx context.Context, providerID uuid.UUID) ([]*admin.ProviderModel, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, provider_id, model_id, display_name, is_enabled, max_context_tokens,
		       cost_per_input_token, cost_per_output_token, created_at
		FROM provider_models WHERE provider_id = ? ORDER BY model_id
	`, providerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var models []*admin.ProviderModel
	for rows.Next() {
		m := &admin.ProviderModel{}
		if err := rows.Scan(&m.ID, &m.ProviderID, &m.ModelID, &m.DisplayName, &m.IsEnabled, &m.MaxContextTokens, &m.CostPerInputToken, &m.CostPerOutputToken, &m.CreatedAt); err != nil {
			return nil, err
		}
		models = append(models, m)
	}
	return models, rows.Err()
}

func (s *ModelStore) GetModel(ctx context.Context, providerID uuid.UUID, modelID string) (*admin.ProviderModel, error) {
	m := &admin.ProviderModel{}
	err := s.db.QueryRowContext(ctx, `
		SELECT id, provider_id, model_id, display_name, is_enabled, max_context_tokens,
		       cost_per_input_token, cost_per_output_token, created_at
		FROM provider_models WHERE provider_id = ? AND model_id = ?
	`, providerID, modelID).Scan(&m.ID, &m.ProviderID, &m.ModelID, &m.DisplayName, &m.IsEnabled, &m.MaxContextTokens, &m.CostPerInputToken, &m.CostPerOutputToken, &m.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return m, err
}

func (s *ModelStore) UpdateModel(ctx context.Context, providerID uuid.UUID, modelID string, displayName string, maxContextTokens *int, isEnabled bool, costPerInputToken *float64, costPerOutputToken *float64) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE provider_models SET display_name=?, is_enabled=?, max_context_tokens=?, cost_per_input_token=?, cost_per_output_token=?
		WHERE provider_id=? AND model_id=?
	`, displayName, isEnabled, maxContextTokens, costPerInputToken, costPerOutputToken, providerID, modelID)
	return err
}

func (s *ModelStore) RefreshModels(ctx context.Context, providerID uuid.UUID, discovered []admin.ModelConfig, providerType ...string) (int, error) {
	added := 0
	for _, m := range discovered {
		existing, _ := s.GetModel(ctx, providerID, m.ModelID)
		if existing == nil {
			id := uuid.New()
			_, err := s.db.ExecContext(ctx, `
				INSERT INTO provider_models (id, provider_id, model_id, display_name, is_enabled, max_context_tokens, cost_per_input_token, cost_per_output_token, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, id, providerID, m.ModelID, m.DisplayName, m.IsEnabled, m.MaxContextTokens, m.CostPerInputToken, m.CostPerOutputToken, time.Now())
			if err != nil {
				return added, err
			}
			added++
		}
	}
	return added, nil
}

func (s *ModelStore) ListEnabledModels(ctx context.Context) ([]*admin.EnabledModel, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT pm.model_id, pm.display_name, pm.max_context_tokens, mp.name, mp.default_max_context_tokens
		FROM provider_models pm
		JOIN model_providers mp ON pm.provider_id = mp.id
		WHERE pm.is_enabled = 1 AND mp.is_enabled = 1
		ORDER BY pm.display_name
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var models []*admin.EnabledModel
	for rows.Next() {
		m := &admin.EnabledModel{}
		if err := rows.Scan(&m.ModelID, &m.DisplayName, &m.MaxContextTokens, &m.ProviderName, &m.DefaultMaxContextTokens); err != nil {
			return nil, err
		}
		models = append(models, m)
	}
	return models, rows.Err()
}

func (s *ModelStore) GetModelLimit(ctx context.Context, providerName, modelID string) (int, error) {
	var maxTokens sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT pm.max_context_tokens FROM provider_models pm
		JOIN model_providers mp ON pm.provider_id = mp.id
		WHERE mp.name = ? AND pm.model_id = ? AND pm.is_enabled = 1
		LIMIT 1
	`, providerName, modelID).Scan(&maxTokens)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return int(maxTokens.Int64), nil
}
