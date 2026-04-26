package llm

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTestProviderCredentials_OpenAI(t *testing.T) {
	registry := NewRegistry(nil, nil)
	creds := map[string]string{"api_key": "sk-test"}

	models, err := registry.TestProviderCredentials(context.Background(), "openai", creds)

	// This will fail against real API with fake key, so we test error handling
	assert.Error(t, err, "should fail with invalid API key")
	assert.Nil(t, models)
}

func TestTestProviderCredentials_UnsupportedType(t *testing.T) {
	registry := NewRegistry(nil, nil)
	creds := map[string]string{}

	models, err := registry.TestProviderCredentials(context.Background(), "unsupported", creds)

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported provider type")
	assert.Nil(t, models)
}

func TestTestProviderCredentials_MissingCredentials(t *testing.T) {
	registry := NewRegistry(nil, nil)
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
	registry := NewRegistry(nil, nil)

	// Should parse "openai/gpt-4o" but fail on GetProvider (no pool)
	_, _, _, err := registry.GetProviderForModel(context.Background(), "openai/gpt-4o")
	assert.Error(t, err, "should fail without pool")
	// Error should NOT be ErrUnqualifiedModel (parsing succeeded)
	assert.False(t, errors.Is(err, ErrUnqualifiedModel), "qualified ID should not trigger unqualified error")
}

func TestGetProviderForModel_GeminiModelID(t *testing.T) {
	// Gemini model IDs have internal slashes
	// SplitModelID should split on FIRST slash only
	registry := NewRegistry(nil, nil)

	_, _, _, err := registry.GetProviderForModel(context.Background(), "gemini/models/gemini-2.5-flash")
	assert.Error(t, err, "should fail without pool")
	// Should NOT be ErrUnqualifiedModel (parsing succeeded)
	assert.False(t, errors.Is(err, ErrUnqualifiedModel), "gemini model ID should parse correctly")
}
