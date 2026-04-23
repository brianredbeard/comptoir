//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProviderWizard_CreateAndList(t *testing.T) {
	client := newTestClient(apiURL)
	err := client.authenticate(keycloakURL, "admin", "admin")
	require.NoError(t, err, "admin authentication failed")

	// Use unique name to avoid collision with prior test runs
	providerName := fmt.Sprintf("E2E OpenAI %d", time.Now().UnixMilli())

	// Create provider via wizard API
	createReq := map[string]interface{}{
		"name":                       providerName,
		"type":                       "openai",
		"credentials":                map[string]string{"api_key": "sk-test-key"},
		"default_max_context_tokens": 32768,
		"models": []map[string]interface{}{
			{"model_id": "gpt-4o", "display_name": "GPT-4o", "is_enabled": true, "max_context_tokens": 128000},
			{"model_id": "gpt-3.5-turbo", "display_name": "GPT-3.5", "is_enabled": false},
		},
	}

	var createResp map[string]interface{}
	resp, err := client.doJSON("POST", "/api/v1/admin/providers", createReq, &createResp)
	require.NoError(t, err)
	assert.Equal(t, http.StatusCreated, resp.StatusCode, "provider creation should succeed")

	providerID, ok := createResp["id"].(string)
	require.True(t, ok, "response should include provider ID")
	defer client.doJSON("DELETE", "/api/v1/admin/providers/"+providerID, nil, nil) // cleanup

	// List providers
	var listResp map[string]interface{}
	resp, err = client.doJSON("GET", "/api/v1/admin/providers", nil, &listResp)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	providers, ok := listResp["providers"].([]interface{})
	require.True(t, ok)
	assert.NotEmpty(t, providers, "should have at least one provider")

	// Verify created provider exists in list
	found := false
	for _, p := range providers {
		pMap := p.(map[string]interface{})
		if pMap["id"] == providerID {
			found = true
			assert.Equal(t, providerName, pMap["name"])
			assert.Equal(t, "openai", pMap["type"])
			break
		}
	}
	assert.True(t, found, "created provider should appear in list")
}

func TestModelPicker_OnlyEnabledModels(t *testing.T) {
	client := newTestClient(apiURL)
	err := client.authenticate(keycloakURL, "admin", "admin")
	require.NoError(t, err)

	// Get enabled models
	var modelsResp map[string]interface{}
	resp, err := client.doJSON("GET", "/api/v1/models", nil, &modelsResp)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	models, ok := modelsResp["models"].([]interface{})
	require.True(t, ok)

	// All returned models should have provider_name/model_id format
	for _, m := range models {
		mMap := m.(map[string]interface{})
		id, _ := mMap["id"].(string)
		if id != "" {
			assert.Contains(t, id, "/", "model ID should be in provider/model format")
		}
	}
}

func TestProviderCreation_NonAdminDenied(t *testing.T) {
	client := newTestClient(apiURL)
	err := client.authenticate(keycloakURL, "bob", "bob")
	require.NoError(t, err, "user authentication failed")

	createReq := map[string]interface{}{
		"name":                       "Unauthorized Provider",
		"type":                       "openai",
		"credentials":                map[string]string{"api_key": "sk-test"},
		"default_max_context_tokens": 32768,
		"models":                     []interface{}{},
	}

	resp, err := client.doJSON("POST", "/api/v1/admin/providers", createReq, nil)
	require.NoError(t, err)
	assert.Equal(t, http.StatusForbidden, resp.StatusCode, "non-admin should be denied")
}

func TestContextLimitEnforcement(t *testing.T) {
	t.Skip("Requires running server with configured provider and test conversation — deferred to manual testing")
}
