package llm

import (
	"context"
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
