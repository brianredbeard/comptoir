//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2E_Interface_A2A_Lifecycle(t *testing.T) {
	alice := newTestClient(apiURL)
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	// 1. Create workspace
	var ws struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	resp, err := alice.doJSON("POST", "/api/v1/workspaces",
		map[string]string{"name": "Interface Test Workspace"}, &ws)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)
	defer alice.doJSON("DELETE", "/api/v1/workspaces/"+ws.ID, nil, nil)

	// 2. Create blueprint
	var bp struct {
		ID string `json:"id"`
	}
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/blueprints",
		map[string]string{"name": "Test Agent", "slug": "test-agent"}, &bp)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)

	// 3. Publish version
	var version struct {
		ID string `json:"id"`
	}
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/blueprints/"+bp.ID+"/versions",
		map[string]interface{}{
			"version":  "1.0.0",
			"manifest": map[string]interface{}{"instructions": "Test agent"},
		}, &version)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)

	// 4. Create interface (workspace exposure)
	var iface struct {
		ID             string `json:"id"`
		Slug           string `json:"slug"`
		ExposurePolicy string `json:"exposure_policy"`
		Status         string `json:"status"`
	}
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/interfaces",
		map[string]interface{}{
			"blueprint_version_id": version.ID,
			"slug":                 "test-interface",
			"name":                 "Test Interface",
			"description":          "A test interface",
			"invocation_mode":      "sync",
			"exposure_policy":      "workspace",
			"input_schema":         map[string]interface{}{"type": "object"},
			"output_schema":        map[string]interface{}{"type": "string"},
		}, &iface)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)
	assert.Equal(t, "workspace", iface.ExposurePolicy)
	assert.Equal(t, "draft", iface.Status)

	// 5. Verify workspace-exposed interface NOT in public well-known
	resp, err = alice.doJSON("GET", "/.well-known/agent-card.json?interface=test-interface&workspace_id="+ws.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 404, resp.StatusCode, "workspace-exposed interface should not be publicly discoverable")
	resp.Body.Close()

	// 6. Update interface to public + active
	var ifaceUpdated struct {
		ExposurePolicy string `json:"exposure_policy"`
		Status         string `json:"status"`
	}
	resp, err = alice.doJSON("PUT", "/api/v1/workspaces/"+ws.ID+"/interfaces/"+iface.ID,
		map[string]string{
			"name":            "Test Interface",
			"description":     "A test",
			"status":          "active",
			"invocation_mode": "sync",
			"exposure_policy": "public",
		}, &ifaceUpdated)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, "public", ifaceUpdated.ExposurePolicy)
	assert.Equal(t, "active", ifaceUpdated.Status)

	// 7. Verify Agent Card now available
	var card struct {
		Name         string `json:"name"`
		Version      string `json:"version"`
		URL          string `json:"url"`
		Skills       []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"skills"`
		Capabilities struct {
			Streaming bool `json:"streaming"`
		} `json:"capabilities"`
	}
	resp, err = alice.doJSON("GET", "/.well-known/agent-card.json?interface=test-interface&workspace_id="+ws.ID, nil, &card)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, "Test Interface", card.Name)
	assert.Equal(t, "1.0.0", card.Version)
	assert.NotEmpty(t, card.URL)
	require.Len(t, card.Skills, 1)
	assert.Equal(t, "test-interface", card.Skills[0].ID)
	assert.False(t, card.Capabilities.Streaming, "sync mode should not set streaming capability")

	// 8. Verify catalog includes the interface
	var catalog struct {
		Interfaces []struct {
			ID             string `json:"id"`
			Slug           string `json:"slug"`
			ExposurePolicy string `json:"exposure_policy"`
		} `json:"interfaces"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/catalog/agents", nil, &catalog)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.GreaterOrEqual(t, len(catalog.Interfaces), 1, "catalog should include at least our interface")

	// 9. Delete interface
	resp, err = alice.doJSON("DELETE", "/api/v1/workspaces/"+ws.ID+"/interfaces/"+iface.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)

	// 10. Verify Agent Card returns 404 after delete
	resp, err = alice.doJSON("GET", "/.well-known/agent-card.json?interface=test-interface&workspace_id="+ws.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 404, resp.StatusCode)
	resp.Body.Close()
}
