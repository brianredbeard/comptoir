package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ModelProvider represents a configured model provider
type ModelProvider struct {
	ID          uuid.UUID       `json:"id"`
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	EndpointURL string          `json:"endpoint_url,omitempty"`
	VaultPath   string          `json:"vault_path,omitempty"`
	IsEnabled   bool            `json:"is_enabled"`
	Config      json.RawMessage `json:"config,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
}

// ProviderStore handles model provider persistence
type ProviderStore struct {
	pool *pgxpool.Pool
}

// NewProviderStore creates a new provider store
func NewProviderStore(pool *pgxpool.Pool) *ProviderStore {
	return &ProviderStore{pool: pool}
}

func (s *ProviderStore) List(ctx context.Context) ([]*ModelProvider, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, type, endpoint_url, vault_path, is_enabled, config, created_at
		FROM model_providers ORDER BY name
	`)
	if err != nil {
		return nil, fmt.Errorf("list providers: %w", err)
	}
	defer rows.Close()

	var providers []*ModelProvider
	for rows.Next() {
		p := &ModelProvider{}
		if err := rows.Scan(&p.ID, &p.Name, &p.Type, &p.EndpointURL, &p.VaultPath, &p.IsEnabled, &p.Config, &p.CreatedAt); err != nil {
			return nil, err
		}
		providers = append(providers, p)
	}
	return providers, rows.Err()
}

func (s *ProviderStore) Create(ctx context.Context, p *ModelProvider) error {
	return s.pool.QueryRow(ctx, `
		INSERT INTO model_providers (name, type, endpoint_url, vault_path, is_enabled, config)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at
	`, p.Name, p.Type, p.EndpointURL, p.VaultPath, p.IsEnabled, p.Config).Scan(&p.ID, &p.CreatedAt)
}

func (s *ProviderStore) Update(ctx context.Context, p *ModelProvider) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE model_providers SET name=$2, type=$3, endpoint_url=$4, vault_path=$5, is_enabled=$6, config=$7 WHERE id=$1
	`, p.ID, p.Name, p.Type, p.EndpointURL, p.VaultPath, p.IsEnabled, p.Config)
	return err
}

func (s *ProviderStore) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM model_providers WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}
