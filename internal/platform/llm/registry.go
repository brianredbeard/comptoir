package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mozilla-ai/any-llm-go/config"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/mozilla-ai/any-llm-go/providers/anthropic"
	"github.com/mozilla-ai/any-llm-go/providers/gemini"
	"github.com/mozilla-ai/any-llm-go/providers/openai"
	"github.com/redhat/chatplatform/internal/platform/vault"
)

// ProviderRegistry manages lazy-loaded any-llm-go provider instances
type ProviderRegistry struct {
	pool      *pgxpool.Pool
	vault     VaultReader
	providers sync.Map // map[string]providers.Provider
}

// VaultReader reads secrets from Vault
type VaultReader interface {
	GetSecret(path string) (map[string]interface{}, error)
}

// NewRegistry creates a new provider registry
func NewRegistry(pool *pgxpool.Pool, vaultReader VaultReader) *ProviderRegistry {
	return &ProviderRegistry{
		pool:  pool,
		vault: vaultReader,
	}
}

// GetProviderForModel retrieves or creates a provider for a model ID (format: "provider/model").
// Falls back to the first enabled provider if modelID has no provider prefix (e.g., "default").
// Returns (provider, providerName, resolvedModel, error).
func (r *ProviderRegistry) GetProviderForModel(ctx context.Context, modelID string) (providers.Provider, string, string, error) {
	if r.pool == nil {
		return nil, "", "", fmt.Errorf("no LLM providers configured — add a provider in Admin settings")
	}

	providerName, model := splitModelID(modelID)
	if providerName == "" {
		// No provider prefix — try to resolve from first enabled provider+model in DB
		var resolvedProviderName, resolvedModelID string
		err := r.pool.QueryRow(ctx, `
			SELECT mp.name, pm.model_id
			FROM provider_models pm
			JOIN model_providers mp ON pm.provider_id = mp.id
			WHERE pm.is_enabled = true AND mp.is_enabled = true
			ORDER BY mp.name, pm.model_id LIMIT 1
		`).Scan(&resolvedProviderName, &resolvedModelID)
		if err != nil {
			return nil, "", "", fmt.Errorf("no enabled provider found for model %q: %w", modelID, err)
		}
		providerName = resolvedProviderName
		model = resolvedModelID
	}

	provider, err := r.GetProvider(ctx, providerName)
	return provider, providerName, model, err
}

// GetProvider retrieves or creates a provider by name
func (r *ProviderRegistry) GetProvider(ctx context.Context, providerName string) (providers.Provider, error) {
	// Check cache first
	if cached, ok := r.providers.Load(providerName); ok {
		return cached.(providers.Provider), nil
	}

	// Load config and credentials from DB
	var providerID uuid.UUID
	var providerType, endpoint, vaultPath string
	var encryptedCreds []byte

	err := r.pool.QueryRow(ctx, `
		SELECT id, type, endpoint_url, vault_path, encrypted_credentials
		FROM model_providers WHERE name = $1 AND is_enabled = true
	`, providerName).Scan(&providerID, &providerType, &endpoint, &vaultPath, &encryptedCreds)
	if err != nil {
		return nil, fmt.Errorf("get provider config: %w", err)
	}

	// Get credentials from Vault or encrypted DB
	creds, err := r.getCredentials(vaultPath, encryptedCreds)
	if err != nil {
		return nil, fmt.Errorf("get credentials: %w", err)
	}

	// Create any-llm-go provider
	provider, err := createProvider(providerType, creds, endpoint)
	if err != nil {
		return nil, fmt.Errorf("create provider: %w", err)
	}

	// Cache and return
	r.providers.Store(providerName, provider)
	return provider, nil
}

// getCredentials retrieves credentials from Vault (preferred) or encrypted DB
func (r *ProviderRegistry) getCredentials(vaultPath string, encryptedCreds []byte) (map[string]string, error) {
	// Try Vault first
	if vaultPath != "" && r.vault != nil {
		data, err := r.vault.GetSecret(vaultPath)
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

// InvalidateProvider removes a provider from the cache
func (r *ProviderRegistry) InvalidateProvider(providerName string) {
	r.providers.Delete(providerName)
}

// splitModelID parses "provider/model" into its parts
func splitModelID(modelID string) (provider, model string) {
	for i := 0; i < len(modelID); i++ {
		if modelID[i] == '/' {
			return modelID[:i], modelID[i+1:]
		}
	}
	return "", modelID
}

// TestProviderCredentials validates credentials by calling ListModels (method on registry for interface satisfaction)
func (r *ProviderRegistry) TestProviderCredentials(ctx context.Context, providerType string, credentials map[string]string) ([]string, error) {
	return testProviderCredentials(ctx, providerType, credentials)
}

// testProviderCredentials is the standalone implementation
func testProviderCredentials(ctx context.Context, providerType string, credentials map[string]string) ([]string, error) {
	provider, err := createProvider(providerType, credentials, credentials["endpoint"])
	if err != nil {
		return nil, err
	}

	// Check if provider supports ListModels
	lister, ok := provider.(providers.ModelLister)
	if !ok {
		// Provider doesn't support listing — validation succeeded if we got here
		return []string{}, nil
	}

	resp, err := lister.ListModels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list models: %w", err)
	}

	var modelIDs []string
	for _, m := range resp.Data {
		modelIDs = append(modelIDs, m.ID)
	}
	return modelIDs, nil
}

// createProvider instantiates an any-llm-go provider based on type and credentials
func createProvider(providerType string, creds map[string]string, endpoint string) (providers.Provider, error) {
	switch providerType {
	case "openai":
		opts := []config.Option{config.WithAPIKey(creds["api_key"])}
		if endpoint != "" {
			opts = append(opts, config.WithBaseURL(endpoint))
		}
		return openai.New(opts...)

	case "anthropic":
		opts := []config.Option{config.WithAPIKey(creds["api_key"])}
		if endpoint != "" {
			opts = append(opts, config.WithBaseURL(endpoint))
		}
		return anthropic.New(opts...)

	case "gemini":
		return gemini.New(config.WithAPIKey(creds["api_key"]))

	case "vllm", "ramalama", "custom":
		// All use OpenAI-compatible API — use openai provider with custom base URL
		if endpoint == "" {
			endpoint = creds["endpoint"]
		}
		if endpoint == "" {
			endpoint = creds["base_url"]
		}
		if endpoint == "" {
			return nil, fmt.Errorf("endpoint required for %s provider", providerType)
		}
		opts := []config.Option{config.WithBaseURL(endpoint)}
		if apiKey := creds["api_key"]; apiKey != "" {
			opts = append(opts, config.WithAPIKey(apiKey))
		} else {
			// ramalama/vLLM often don't need keys — set a dummy to satisfy the SDK
			opts = append(opts, config.WithAPIKey("not-needed"))
		}
		return openai.New(opts...)

	default:
		return nil, fmt.Errorf("unsupported provider type: %s", providerType)
	}
}
