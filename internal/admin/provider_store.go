package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/internal/platform/vault"
)

// ModelProvider represents a configured model provider
type ModelProvider struct {
	ID                      uuid.UUID       `json:"id"`
	Name                    string          `json:"name"`
	Type                    string          `json:"type"`
	EndpointURL             string          `json:"endpoint_url,omitempty"`
	VaultPath               string          `json:"vault_path,omitempty"`
	IsEnabled               bool            `json:"is_enabled"`
	Config                  json.RawMessage `json:"config,omitempty"`
	CreatedAt               time.Time       `json:"created_at"`
	DefaultMaxContextTokens *int            `json:"default_max_context_tokens,omitempty"`
	AuthMethod              string          `json:"auth_method,omitempty"`
}

// Implement llm.ProviderInfo interface
func (p *ModelProvider) GetID() uuid.UUID       { return p.ID }
func (p *ModelProvider) GetName() string        { return p.Name }
func (p *ModelProvider) GetType() string        { return p.Type }
func (p *ModelProvider) GetEndpointURL() string { return p.EndpointURL }

// ProviderStore handles model provider persistence
type ProviderStore struct {
	pool ModelPool // interface (not concrete pool) so tests can inject a mock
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
		UPDATE model_providers SET name=$2, endpoint_url=$3, vault_path=$4, is_enabled=$5, config=$6 WHERE id=$1
	`, p.ID, p.Name, p.EndpointURL, p.VaultPath, p.IsEnabled, p.Config)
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

// GetByID returns a provider by ID
func (s *ProviderStore) GetByID(ctx context.Context, id uuid.UUID) (*ModelProvider, error) {
	p := &ModelProvider{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, type, endpoint_url, vault_path, is_enabled, config, created_at
		FROM model_providers WHERE id = $1
	`, id).Scan(&p.ID, &p.Name, &p.Type, &p.EndpointURL, &p.VaultPath, &p.IsEnabled, &p.Config, &p.CreatedAt)
	if err != nil {
		return nil, err
	}
	return p, nil
}

// GetByName returns a provider by name
func (s *ProviderStore) GetByName(ctx context.Context, name string) (*ModelProvider, error) {
	p := &ModelProvider{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, type, endpoint_url, vault_path, is_enabled, config, created_at,
		       default_max_context_tokens, auth_method
		FROM model_providers WHERE name = $1
	`, name).Scan(&p.ID, &p.Name, &p.Type, &p.EndpointURL, &p.VaultPath, &p.IsEnabled,
		&p.Config, &p.CreatedAt, &p.DefaultMaxContextTokens, &p.AuthMethod)
	if err != nil {
		return nil, err
	}
	return p, nil
}

// CreateFull creates a provider with credentials stored in Vault or encrypted DB,
// including model allowlist rows. Used by the wizard.
func (s *ProviderStore) CreateFull(ctx context.Context, p *ModelProvider, encryptedCreds []byte) error {
	return s.pool.QueryRow(ctx, `
		INSERT INTO model_providers (name, type, endpoint_url, vault_path, is_enabled, config,
			default_max_context_tokens, encrypted_credentials, auth_method)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, created_at
	`, p.Name, p.Type, p.EndpointURL, p.VaultPath, p.IsEnabled, p.Config,
		p.DefaultMaxContextTokens, encryptedCreds, p.AuthMethod,
	).Scan(&p.ID, &p.CreatedAt)
}

// UpdateProvider updates a provider without touching credentials or type
func (s *ProviderStore) UpdateProvider(ctx context.Context, p *ModelProvider) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE model_providers
		SET name=$2, endpoint_url=$3, is_enabled=$4, config=$5,
			default_max_context_tokens=$6, auth_method=$7
		WHERE id=$1
	`, p.ID, p.Name, p.EndpointURL, p.IsEnabled, p.Config,
		p.DefaultMaxContextTokens, p.AuthMethod)
	return err
}

// UpdateCredentials updates the vault_path and encrypted_credentials fields
func (s *ProviderStore) UpdateCredentials(ctx context.Context, id uuid.UUID, vaultPath string, encryptedCreds []byte) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE model_providers SET vault_path=$2, encrypted_credentials=$3 WHERE id=$1
	`, id, vaultPath, encryptedCreds)
	return err
}

// SetEnabled toggles a provider's enabled state
func (s *ProviderStore) SetEnabled(ctx context.Context, id uuid.UUID, enabled bool) error {
	_, err := s.pool.Exec(ctx, `UPDATE model_providers SET is_enabled=$2 WHERE id=$1`, id, enabled)
	return err
}

// GetCredentials retrieves decrypted credentials for a provider
func (s *ProviderStore) GetCredentials(ctx context.Context, id uuid.UUID, vaultGetter VaultReader) (map[string]string, error) {
	var vaultPath string
	var encryptedCreds []byte
	err := s.pool.QueryRow(ctx, `
		SELECT vault_path, encrypted_credentials FROM model_providers WHERE id=$1
	`, id).Scan(&vaultPath, &encryptedCreds)
	if err != nil {
		return nil, fmt.Errorf("get provider: %w", err)
	}

	// Try Vault first
	if vaultPath != "" && vaultGetter != nil {
		data, err := vaultGetter.GetSecret(vaultPath)
		if err == nil {
			creds := make(map[string]string)
			for k, v := range data {
				if s, ok := v.(string); ok {
					creds[k] = s
				}
			}
			return creds, nil
		}
	}

	// Fallback to encrypted DB
	if len(encryptedCreds) > 0 {
		decrypted, err := vault.Decrypt(encryptedCreds)
		if err != nil {
			return nil, fmt.Errorf("decrypt credentials: %w", err)
		}
		var creds map[string]string
		if err := json.Unmarshal(decrypted, &creds); err != nil {
			return nil, fmt.Errorf("unmarshal credentials: %w", err)
		}
		return creds, nil
	}

	return nil, fmt.Errorf("no credentials found")
}
