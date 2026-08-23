package admin

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SystemConfig represents a system configuration entry
type SystemConfig struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedBy *uuid.UUID      `json:"updated_by,omitempty"`
	UpdatedAt string          `json:"updated_at,omitempty"`
}

// ConfigStore handles system_config persistence
type ConfigStore struct {
	pool ModelPool // interface (not concrete pool) so tests can inject a mock
}

// NewConfigStore creates a new config store
func NewConfigStore(pool *pgxpool.Pool) *ConfigStore {
	return &ConfigStore{pool: pool}
}

func (s *ConfigStore) Get(ctx context.Context, key string) (*SystemConfig, error) {
	cfg := &SystemConfig{}
	err := s.pool.QueryRow(ctx, `
		SELECT key, value, updated_by, updated_at::text FROM system_config WHERE key = $1
	`, key).Scan(&cfg.Key, &cfg.Value, &cfg.UpdatedBy, &cfg.UpdatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get config: %w", err)
	}
	return cfg, nil
}

func (s *ConfigStore) Set(ctx context.Context, key string, value json.RawMessage, updatedBy uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO system_config (key, value, updated_by, updated_at) VALUES ($1, $2, $3, NOW())
		ON CONFLICT (key) DO UPDATE SET value = $2, updated_by = $3, updated_at = NOW()
	`, key, value, updatedBy)
	return err
}

func (s *ConfigStore) Delete(ctx context.Context, key string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM system_config WHERE key = $1`, key)
	return err
}
