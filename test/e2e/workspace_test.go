//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2E_Workspace_CRUD(t *testing.T) {
	alice := newTestClient(apiURL)
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	// Create workspace
	var ws struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	resp, err := alice.doJSON("POST", "/api/v1/workspaces",
		map[string]string{"name": "Test Workspace", "description": "For testing"}, &ws)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)
	assert.NotEmpty(t, ws.ID)

	// Get workspace
	resp, err = alice.doJSON("GET", "/api/v1/workspaces/"+ws.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	resp.Body.Close()

	// Delete workspace
	resp, err = alice.doJSON("DELETE", "/api/v1/workspaces/"+ws.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)
}

func TestE2E_Prompts_CRUD(t *testing.T) {
	alice := newTestClient(apiURL)
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	// Create prompt with new fields
	var pt struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Command   string `json:"command"`
		Version   int    `json:"version"`
		IsEnabled bool   `json:"is_enabled"`
	}
	resp, err := alice.doJSON("POST", "/api/v1/prompts",
		map[string]interface{}{
			"name":       "Test Prompt",
			"command":    "test",
			"content":    "You are a helpful assistant.",
			"tags":       []string{"test"},
			"variables":  []map[string]interface{}{},
			"is_enabled": true,
		}, &pt)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)
	assert.Equal(t, 1, pt.Version)
	assert.Equal(t, "test", pt.Command)
	assert.True(t, pt.IsEnabled)

	// Update prompt — should create version 2
	var pt2 struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
	}
	resp, err = alice.doJSON("PUT", "/api/v1/prompts/"+pt.ID,
		map[string]interface{}{
			"content": "You are an extremely helpful assistant.",
		}, &pt2)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, 2, pt2.Version)

	// List prompts — should show both versions
	var list struct {
		Prompts []struct {
			ID      string `json:"id"`
			Version int    `json:"version"`
		} `json:"prompts"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/prompts", nil, &list)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.GreaterOrEqual(t, len(list.Prompts), 2, "should have at least 2 versions")

	// List commands — should show only latest version per command
	var commands struct {
		Prompts []struct {
			ID      string `json:"id"`
			Command string `json:"command"`
			Version int    `json:"version"`
		} `json:"prompts"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/prompts/commands", nil, &commands)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, 1, len(commands.Prompts), "should have exactly 1 command (latest version)")
	assert.Equal(t, "test", commands.Prompts[0].Command)
	assert.Equal(t, 2, commands.Prompts[0].Version)

	// Delete prompt (deletes all versions)
	resp, err = alice.doJSON("DELETE", "/api/v1/prompts/"+pt.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)
}
