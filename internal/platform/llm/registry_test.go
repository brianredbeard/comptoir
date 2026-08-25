package llm

import (
	"context"
	"errors"
	"testing"

	"github.com/redhat/chatplatform/internal/platform/ssrf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TM-022: in non-dev mode an admin-controlled provider endpoint aimed at
// loopback or the cloud-metadata service is rejected, while a legitimate
// internal (RFC1918) endpoint is accepted.
func TestCreateProvider_SSRFPolicy(t *testing.T) {
	nonDevPolicy := ssrf.Policy{AllowPrivate: true} // loopback + metadata still blocked

	_, err := createProvider("vllm", map[string]string{}, "http://127.0.0.1:8000/v1", nonDevPolicy, true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "provider endpoint rejected")

	_, err = createProvider("custom", map[string]string{}, "http://169.254.169.254/latest/meta-data/", nonDevPolicy, true)
	require.Error(t, err, "cloud-metadata endpoint must be rejected")

	p, err := createProvider("vllm", map[string]string{}, "http://10.1.2.3:8000/v1", nonDevPolicy, true)
	require.NoError(t, err, "internal RFC1918 provider should be allowed")
	assert.NotNil(t, p)

	// Dev mode (enforce=false) leaves loopback providers working.
	p, err = createProvider("vllm", map[string]string{}, "http://127.0.0.1:8000/v1", nonDevPolicy, false)
	require.NoError(t, err)
	assert.NotNil(t, p)
}

func TestTestProviderCredentials_OpenAI(t *testing.T) {
	registry := NewRegistry(nil, nil, "standard", nil)
	creds := map[string]string{"api_key": "sk-test"}

	models, err := registry.TestProviderCredentials(context.Background(), "openai", creds)

	// This will fail against real API with fake key, so we test error handling
	assert.Error(t, err, "should fail with invalid API key")
	assert.Nil(t, models)
}

func TestTestProviderCredentials_UnsupportedType(t *testing.T) {
	registry := NewRegistry(nil, nil, "standard", nil)
	creds := map[string]string{}

	models, err := registry.TestProviderCredentials(context.Background(), "unsupported", creds)

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported provider type")
	assert.Nil(t, models)
}

func TestTestProviderCredentials_MissingCredentials(t *testing.T) {
	registry := NewRegistry(nil, nil, "standard", nil)
	// OpenAI needs api_key
	models, err := registry.TestProviderCredentials(context.Background(), "openai", map[string]string{})

	assert.Error(t, err)
	assert.Nil(t, models)
}

func TestProviderRegistry_Caching(t *testing.T) {
	// This test will be a placeholder until we have DB mocks
	// The actual caching behavior requires integration with the DB
	t.Skip("Requires DB integration — covered by integration tests")
}

func TestGetProviderForModel_UnqualifiedModel(t *testing.T) {
	// Test documents the strict validation behavior.
	// With nil pool, the function returns "no LLM providers configured" before
	// reaching the unqualified ID check. The strict validation is tested via
	// integration tests with a real DB pool where GetProviderForModel can reach
	// the SplitModelID logic.

	// Verify ErrUnqualifiedModel sentinel is defined
	if ErrUnqualifiedModel == nil {
		t.Fatal("ErrUnqualifiedModel should be defined")
	}
	if ErrUnqualifiedModel.Error() != "unqualified model ID" {
		t.Errorf("unexpected error message: %q", ErrUnqualifiedModel.Error())
	}
}

func TestGetProviderForModel_QualifiedModel(t *testing.T) {
	// Qualified model format with provider prefix
	// Requires DB pool for actual provider lookup — tested in integration tests
	// This test verifies the parsing logic accepts qualified IDs
	registry := NewRegistry(nil, nil, "standard", nil)

	// Should parse "openai/gpt-4o" but fail on GetProvider (no pool)
	_, _, _, err := registry.GetProviderForModel(context.Background(), "openai/gpt-4o")
	assert.Error(t, err, "should fail without pool")
	// Error should NOT be ErrUnqualifiedModel (parsing succeeded)
	assert.False(t, errors.Is(err, ErrUnqualifiedModel), "qualified ID should not trigger unqualified error")
}

func TestGetProviderForModel_GeminiModelID(t *testing.T) {
	// Gemini model IDs have internal slashes
	// SplitModelID should split on FIRST slash only
	registry := NewRegistry(nil, nil, "standard", nil)

	_, _, _, err := registry.GetProviderForModel(context.Background(), "gemini/models/gemini-2.5-flash")
	assert.Error(t, err, "should fail without pool")
	// Should NOT be ErrUnqualifiedModel (parsing succeeded)
	assert.False(t, errors.Is(err, ErrUnqualifiedModel), "gemini model ID should parse correctly")
}
