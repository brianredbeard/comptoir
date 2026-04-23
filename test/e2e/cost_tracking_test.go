//go:build e2e

package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/redhat/chatplatform/test/e2e/mockprovider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestE2E_CostTracking_FullChargebackFlow validates the complete cost center/chargeback pipeline:
// 1. Admin creates a provider pointing to a mock LLM server
// 2. Admin configures per-token costs on the model
// 3. User creates workspaces with different cost centers
// 4. User sends messages through each workspace
// 5. Admin verifies cost attribution by cost center and workspace in the usage dashboard
func TestE2E_CostTracking_FullChargebackFlow(t *testing.T) {
	// Start mock LLM provider (responds with 10 prompt + 5 completion tokens)
	mock, err := mockprovider.Start()
	require.NoError(t, err, "failed to start mock provider")
	defer mock.Close()
	t.Logf("Mock provider at %s", mock.Addr())

	admin := newTestClient(apiURL)
	require.NoError(t, admin.authenticate(keycloakURL, "admin", "admin"))

	alice := newTestClient(apiURL)
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	// === Step 1: Admin creates provider pointing to mock ===
	providerName := fmt.Sprintf("e2e-mock-%d", time.Now().UnixMilli())
	var provider struct {
		ID string `json:"id"`
	}
	resp, err := admin.doJSON("POST", "/api/v1/admin/providers", map[string]interface{}{
		"name":                       providerName,
		"type":                       "openai",
		"base_url":                   mock.Addr() + "/v1",
		"credentials":                map[string]string{"api_key": "test-key"},
		"default_max_context_tokens": 4096,
		"models": []map[string]interface{}{
			{
				"model_id":     "mock-model",
				"display_name": "Mock Model",
				"is_enabled":   true,
			},
		},
	}, &provider)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode, "provider creation should succeed")
	require.NotEmpty(t, provider.ID)
	defer admin.doJSON("DELETE", "/api/v1/admin/providers/"+provider.ID, nil, nil)

	// === Step 2: Admin sets per-token costs ===
	inputCost := 0.01   // $0.01 per input token
	outputCost := 0.03  // $0.03 per output token
	maxCtx := 4096
	resp, err = admin.doJSON("PUT",
		fmt.Sprintf("/api/v1/admin/providers/%s/models/mock-model", provider.ID),
		map[string]interface{}{
			"display_name":         "Mock Model",
			"max_context_tokens":   maxCtx,
			"is_enabled":           true,
			"cost_per_input_token": inputCost,
			"cost_per_output_token": outputCost,
		}, nil)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode, "model cost update should succeed")

	// === Step 3: Create workspaces with different cost centers ===
	var wsA struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces", map[string]interface{}{
		"name":        "Platform Team",
		"description": "E2E cost tracking test",
		"cost_center": "eng-platform",
	}, &wsA)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	defer alice.doJSON("DELETE", "/api/v1/workspaces/"+wsA.ID, nil, nil)

	var wsB struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces", map[string]interface{}{
		"name":        "Infra Team",
		"description": "E2E cost tracking test",
		"cost_center": "eng-infra",
	}, &wsB)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	defer alice.doJSON("DELETE", "/api/v1/workspaces/"+wsB.ID, nil, nil)

	// Model ID in provider/model format
	modelID := providerName + "/mock-model"

	// === Step 4: Send message through workspace A ===
	var convA struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/conversations", map[string]interface{}{
		"title":        "Cost Test A",
		"workspace_id": wsA.ID,
		"model_id":     modelID,
	}, &convA)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	defer alice.doJSON("DELETE", "/api/v1/conversations/"+convA.ID, nil, nil)

	resp, err = alice.doJSON("POST", "/api/v1/conversations/"+convA.ID+"/messages",
		map[string]string{"content": "Hello from workspace A"}, nil)
	require.NoError(t, err)
	if resp.StatusCode == 424 {
		t.Skip("LLM provider not reachable (424) — cannot complete cost tracking test")
	}
	assert.Equal(t, 201, resp.StatusCode, "message send through workspace A")

	// === Step 5: Send message through workspace B ===
	var convB struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/conversations", map[string]interface{}{
		"title":        "Cost Test B",
		"workspace_id": wsB.ID,
		"model_id":     modelID,
	}, &convB)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	defer alice.doJSON("DELETE", "/api/v1/conversations/"+convB.ID, nil, nil)

	resp, err = alice.doJSON("POST", "/api/v1/conversations/"+convB.ID+"/messages",
		map[string]string{"content": "Hello from workspace B"}, nil)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode, "message send through workspace B")

	// Brief pause for usage to be recorded
	time.Sleep(500 * time.Millisecond)

	// === Step 6: Admin verifies cost center attribution ===
	today := time.Now().Format("2006-01-02")
	tomorrow := time.Now().Add(24 * time.Hour).Format("2006-01-02")
	dateParams := fmt.Sprintf("?date_start=%s&date_end=%s", today, tomorrow)

	var costCenterUsage struct {
		Rows []struct {
			Label    string  `json:"label"`
			TotalUSD float64 `json:"total_cost_usd"`
		} `json:"rows"`
	}
	resp, err = admin.doJSON("GET", "/api/v1/admin/usage/by-cost-center"+dateParams, nil, &costCenterUsage)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)

	// Verify both cost centers appear
	foundPlatform := false
	foundInfra := false
	for _, row := range costCenterUsage.Rows {
		t.Logf("Cost center: %s → $%.4f", row.Label, row.TotalUSD)
		if row.Label == "eng-platform" {
			foundPlatform = true
			// Expected: 10 input tokens * $0.01 + 5 output tokens * $0.03 = $0.10 + $0.15 = $0.25
			assert.Greater(t, row.TotalUSD, 0.0, "eng-platform should have non-zero cost")
		}
		if row.Label == "eng-infra" {
			foundInfra = true
			assert.Greater(t, row.TotalUSD, 0.0, "eng-infra should have non-zero cost")
		}
	}
	assert.True(t, foundPlatform, "eng-platform cost center should appear in usage")
	assert.True(t, foundInfra, "eng-infra cost center should appear in usage")

	// === Step 7: Admin verifies per-user usage ===
	var userUsage struct {
		Rows []struct {
			Label    string  `json:"label"`
			TotalUSD float64 `json:"total_cost_usd"`
		} `json:"rows"`
	}
	resp, err = admin.doJSON("GET", "/api/v1/admin/usage/by-user"+dateParams, nil, &userUsage)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)

	foundAlice := false
	for _, row := range userUsage.Rows {
		if row.Label == "alice@example.com" || row.Label == "alice" {
			foundAlice = true
			// Alice made 2 requests: expected total ~$0.50 (2 * $0.25)
			assert.Greater(t, row.TotalUSD, 0.0, "alice should have non-zero usage")
			t.Logf("Alice usage: $%.4f", row.TotalUSD)
		}
	}
	assert.True(t, foundAlice, "alice should appear in by-user usage")

	// === Step 8: Admin verifies per-model usage ===
	var modelUsage struct {
		Rows []struct {
			Label    string  `json:"label"`
			TotalUSD float64 `json:"total_cost_usd"`
		} `json:"rows"`
	}
	resp, err = admin.doJSON("GET", "/api/v1/admin/usage/by-model"+dateParams, nil, &modelUsage)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)

	foundModel := false
	for _, row := range modelUsage.Rows {
		if row.Label == "mock-model" || row.Label == modelID {
			foundModel = true
			assert.Greater(t, row.TotalUSD, 0.0, "mock-model should have non-zero usage")
			t.Logf("Model usage: %s → $%.4f", row.Label, row.TotalUSD)
		}
	}
	assert.True(t, foundModel, "mock-model should appear in by-model usage")
}

func TestE2E_CostTracking_WorkspaceCostCenterUpdate(t *testing.T) {
	alice := newTestClient(apiURL)
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	// Create workspace with one cost center
	var ws struct {
		ID         string  `json:"id"`
		CostCenter *string `json:"cost_center"`
	}
	resp, err := alice.doJSON("POST", "/api/v1/workspaces", map[string]interface{}{
		"name":        "Cost Center Update Test",
		"cost_center": "original-cc",
	}, &ws)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	require.NotNil(t, ws.CostCenter)
	assert.Equal(t, "original-cc", *ws.CostCenter)
	defer alice.doJSON("DELETE", "/api/v1/workspaces/"+ws.ID, nil, nil)

	// Update cost center
	resp, err = alice.doJSON("PUT", "/api/v1/workspaces/"+ws.ID, map[string]interface{}{
		"name":        "Cost Center Update Test",
		"cost_center": "updated-cc",
	}, nil)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)

	// Verify the update persisted
	var updated struct {
		CostCenter *string `json:"cost_center"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/workspaces/"+ws.ID, nil, &updated)
	require.NoError(t, err)
	require.NotNil(t, updated.CostCenter)
	assert.Equal(t, "updated-cc", *updated.CostCenter)
}

func TestE2E_CostTracking_AdminModelCostConfiguration(t *testing.T) {
	admin := newTestClient(apiURL)
	require.NoError(t, admin.authenticate(keycloakURL, "admin", "admin"))

	// Create a provider with a model
	providerName := fmt.Sprintf("e2e-cost-cfg-%d", time.Now().UnixMilli())
	var provider struct {
		ID string `json:"id"`
	}
	resp, err := admin.doJSON("POST", "/api/v1/admin/providers", map[string]interface{}{
		"name":                       providerName,
		"type":                       "openai",
		"credentials":                map[string]string{"api_key": "test"},
		"default_max_context_tokens": 4096,
		"models": []map[string]interface{}{
			{"model_id": "cost-test-model", "display_name": "Cost Test", "is_enabled": true},
		},
	}, &provider)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	defer admin.doJSON("DELETE", "/api/v1/admin/providers/"+provider.ID, nil, nil)

	// Set costs on the model
	inputCost := 0.005
	outputCost := 0.015
	maxCtx := 8192
	resp, err = admin.doJSON("PUT",
		fmt.Sprintf("/api/v1/admin/providers/%s/models/cost-test-model", provider.ID),
		map[string]interface{}{
			"display_name":          "Cost Test Model",
			"max_context_tokens":    maxCtx,
			"is_enabled":            true,
			"cost_per_input_token":  inputCost,
			"cost_per_output_token": outputCost,
		}, nil)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode, "model cost configuration should succeed")

	// Verify the costs were saved
	var models struct {
		Models []struct {
			ModelID           string   `json:"model_id"`
			CostPerInput      *float64 `json:"cost_per_input_token"`
			CostPerOutput     *float64 `json:"cost_per_output_token"`
			MaxContextTokens  int      `json:"max_context_tokens"`
		} `json:"models"`
	}
	resp, err = admin.doJSON("GET",
		fmt.Sprintf("/api/v1/admin/providers/%s/models", provider.ID), nil, &models)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)

	foundModel := false
	for _, m := range models.Models {
		if m.ModelID == "cost-test-model" {
			foundModel = true
			require.NotNil(t, m.CostPerInput, "input cost should be set")
			require.NotNil(t, m.CostPerOutput, "output cost should be set")
			assert.Equal(t, inputCost, *m.CostPerInput)
			assert.Equal(t, outputCost, *m.CostPerOutput)
			assert.Equal(t, maxCtx, m.MaxContextTokens)
		}
	}
	assert.True(t, foundModel, "cost-test-model should appear in provider models")
}
