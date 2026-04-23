package localstore

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/admin"
)

// ProviderStore implements admin.ProviderStoreInterface using SQLite
type ProviderStore struct {
	db *sql.DB
}

func NewProviderStore(db *sql.DB) *ProviderStore {
	return &ProviderStore{db: db}
}

func (s *ProviderStore) List(ctx context.Context) ([]*admin.ModelProvider, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, type, endpoint_url, vault_path, is_enabled, config, created_at
		FROM model_providers ORDER BY name
	`)
	if err != nil {
		return nil, fmt.Errorf("list providers: %w", err)
	}
	defer rows.Close()

	var providers []*admin.ModelProvider
	for rows.Next() {
		p := &admin.ModelProvider{}
		var config sql.NullString
		if err := rows.Scan(&p.ID, &p.Name, &p.Type, &p.EndpointURL, &p.VaultPath, &p.IsEnabled, &config, &p.CreatedAt); err != nil {
			return nil, err
		}
		if config.Valid && config.String != "" {
			p.Config = json.RawMessage(config.String)
		}
		providers = append(providers, p)
	}
	return providers, rows.Err()
}

func (s *ProviderStore) GetByID(ctx context.Context, id uuid.UUID) (*admin.ModelProvider, error) {
	p := &admin.ModelProvider{}
	var config sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, type, endpoint_url, vault_path, is_enabled, config, auth_method, created_at
		FROM model_providers WHERE id = ?
	`, id).Scan(&p.ID, &p.Name, &p.Type, &p.EndpointURL, &p.VaultPath, &p.IsEnabled, &config, &p.AuthMethod, &p.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if config.Valid && config.String != "" {
		p.Config = json.RawMessage(config.String)
	}
	return p, nil
}

func (s *ProviderStore) Create(ctx context.Context, p *admin.ModelProvider) error {
	p.ID = uuid.New()
	p.CreatedAt = time.Now()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO model_providers (id, name, type, endpoint_url, vault_path, is_enabled, config, auth_method, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, p.ID, p.Name, p.Type, p.EndpointURL, p.VaultPath, p.IsEnabled, string(p.Config), p.AuthMethod, p.CreatedAt)
	return err
}

// CreateFull creates a provider with credentials. In LOCAL mode (no Vault),
// encrypted bytes are base64-encoded to survive JSON/SQLite storage.
func (s *ProviderStore) CreateFull(ctx context.Context, p *admin.ModelProvider, encryptedCreds []byte) error {
	p.ID = uuid.New()
	p.CreatedAt = time.Now()
	if len(encryptedCreds) > 0 {
		configMap := map[string]interface{}{}
		if len(p.Config) > 0 {
			json.Unmarshal(p.Config, &configMap)
		}
		configMap["encrypted_credentials_b64"] = base64.StdEncoding.EncodeToString(encryptedCreds)
		p.Config, _ = json.Marshal(configMap)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO model_providers (id, name, type, endpoint_url, vault_path, is_enabled, config, auth_method, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, p.ID, p.Name, p.Type, p.EndpointURL, p.VaultPath, p.IsEnabled, string(p.Config), p.AuthMethod, p.CreatedAt)
	return err
}

func (s *ProviderStore) Update(ctx context.Context, p *admin.ModelProvider) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE model_providers SET name=?, type=?, endpoint_url=?, vault_path=?, is_enabled=?, config=?, auth_method=?
		WHERE id=?
	`, p.Name, p.Type, p.EndpointURL, p.VaultPath, p.IsEnabled, string(p.Config), p.AuthMethod, p.ID)
	return err
}

func (s *ProviderStore) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM model_providers WHERE id = ?`, id)
	return err
}

func (s *ProviderStore) SetEnabled(ctx context.Context, id uuid.UUID, enabled bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE model_providers SET is_enabled = ? WHERE id = ?`, enabled, id)
	return err
}

// GetCredentials returns credentials from config JSON (LOCAL — no Vault).
// Decodes base64-encoded encrypted credentials.
func (s *ProviderStore) GetCredentials(ctx context.Context, id uuid.UUID, vaultGetter admin.VaultReader) (map[string]string, error) {
	p, err := s.GetByID(ctx, id)
	if err != nil || p == nil {
		return nil, fmt.Errorf("provider not found")
	}
	configMap := map[string]interface{}{}
	if len(p.Config) > 0 {
		json.Unmarshal(p.Config, &configMap)
	}

	result := map[string]string{}

	// Decode base64-wrapped encrypted credentials
	if b64, ok := configMap["encrypted_credentials_b64"].(string); ok {
		decoded, err := base64.StdEncoding.DecodeString(b64)
		if err == nil {
			result["encrypted_credentials"] = string(decoded)
		}
	}

	// Also include any plain string config values
	for k, v := range configMap {
		if k == "encrypted_credentials_b64" {
			continue
		}
		if str, ok := v.(string); ok {
			result[k] = str
		}
	}
	return result, nil
}
