package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mozilla-ai/any-llm-go/config"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/mozilla-ai/any-llm-go/providers/anthropic"
	"github.com/mozilla-ai/any-llm-go/providers/gemini"
	"github.com/mozilla-ai/any-llm-go/providers/openai"
	"github.com/redhat/chatplatform/internal/platform/ssrf"
	"github.com/redhat/chatplatform/internal/platform/vault"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// providerHTTPTimeout bounds a single provider HTTP request made through the
// SSRF-safe client.
const providerHTTPTimeout = 120 * time.Second

// ErrUnqualifiedModel indicates a model ID without a provider prefix was passed.
var ErrUnqualifiedModel = errors.New("unqualified model ID")

// ProviderRegistry manages lazy-loaded any-llm-go provider instances
type ProviderRegistry struct {
	pool      *pgxpool.Pool
	vault     VaultReader
	providers sync.Map // map[string]providers.Provider

	// ssrfEnforce is true outside dev mode; when set, admin-controlled provider
	// endpoints are validated and their HTTP client is dial-pinned against
	// ssrfPolicy so a provider URL cannot be aimed at internal/metadata targets
	// (TM-022).
	ssrfEnforce bool
	ssrfPolicy  ssrf.Policy
}

// VaultReader reads secrets from Vault
type VaultReader interface {
	GetSecret(path string) (map[string]interface{}, error)
}

// NewRegistry creates a new provider registry. mode gates SSRF enforcement (dev
// permits any endpoint, including loopback, for local providers); allowedHosts
// are provider hostnames exempt from the private/loopback block (TM-022).
func NewRegistry(pool *pgxpool.Pool, vaultReader VaultReader, mode string, allowedHosts []string) *ProviderRegistry {
	return &ProviderRegistry{
		pool:  pool,
		vault: vaultReader,
		// Non-dev: block loopback + cloud-metadata/link-local, but permit RFC1918
		// so self-hosted vLLM/ramalama on the cluster network keep working.
		ssrfEnforce: mode != "dev",
		ssrfPolicy:  ssrf.Policy{AllowPrivate: true, AllowedHosts: allowedHosts},
	}
}

// GetProviderForModel retrieves or creates a provider for a model ID (format: "provider/model").
// Returns an error for unqualified model IDs (no provider prefix).
// Returns (provider, providerName, resolvedModel, error).
func (r *ProviderRegistry) GetProviderForModel(ctx context.Context, modelID string) (providers.Provider, string, string, error) {
	if r.pool == nil {
		return nil, "", "", fmt.Errorf("no LLM providers configured — add a provider in Admin settings")
	}

	providerName, model := core.SplitModelID(modelID)
	if providerName == "" {
		return nil, "", "", fmt.Errorf("unqualified model ID %q — expected \"provider/model\": %w", modelID, ErrUnqualifiedModel)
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
	provider, err := createProvider(providerType, creds, endpoint, r.ssrfPolicy, r.ssrfEnforce)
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

// TestProviderCredentials validates credentials by calling ListModels (method on registry for interface satisfaction)
func (r *ProviderRegistry) TestProviderCredentials(ctx context.Context, providerType string, credentials map[string]string) ([]string, error) {
	return testProviderCredentials(ctx, providerType, credentials, r.ssrfPolicy, r.ssrfEnforce)
}

// testProviderCredentials is the standalone implementation. The SSRF policy is
// applied here too so validating an admin-supplied endpoint cannot itself be
// used to probe internal services (TM-022).
func testProviderCredentials(ctx context.Context, providerType string, credentials map[string]string, policy ssrf.Policy, enforce bool) ([]string, error) {
	provider, err := createProvider(providerType, credentials, credentials["endpoint"], policy, enforce)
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

// endpointGuardOpts validates an admin-controlled provider endpoint and, when
// SSRF enforcement is on (non-dev), returns SDK options that pin the HTTP client
// to SSRF-checked IPs at dial time. In dev mode it returns no options so local
// providers (e.g. loopback ollama) work unchanged (TM-022).
func endpointGuardOpts(endpoint string, policy ssrf.Policy, enforce bool) ([]config.Option, error) {
	if !enforce {
		return nil, nil
	}
	if err := ssrf.ValidateURL(endpoint, policy); err != nil {
		return nil, fmt.Errorf("provider endpoint rejected: %w", err)
	}
	return []config.Option{config.WithHTTPClient(ssrf.SafeHTTPClient(providerHTTPTimeout, policy))}, nil
}

// createProvider instantiates an any-llm-go provider based on type and credentials
func createProvider(providerType string, creds map[string]string, endpoint string, policy ssrf.Policy, enforce bool) (providers.Provider, error) {
	switch providerType {
	case "openai":
		opts := []config.Option{config.WithAPIKey(creds["api_key"])}
		if endpoint != "" {
			opts = append(opts, config.WithBaseURL(endpoint))
			guard, err := endpointGuardOpts(endpoint, policy, enforce)
			if err != nil {
				return nil, err
			}
			opts = append(opts, guard...)
		}
		return openai.New(opts...)

	case "anthropic":
		opts := []config.Option{config.WithAPIKey(creds["api_key"])}
		if endpoint != "" {
			opts = append(opts, config.WithBaseURL(endpoint))
			guard, err := endpointGuardOpts(endpoint, policy, enforce)
			if err != nil {
				return nil, err
			}
			opts = append(opts, guard...)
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
		guard, err := endpointGuardOpts(endpoint, policy, enforce)
		if err != nil {
			return nil, err
		}
		opts = append(opts, guard...)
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
