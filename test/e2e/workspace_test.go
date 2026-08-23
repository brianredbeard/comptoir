//go:build e2e

package e2e

import (
	"fmt"
	"testing"
	"time"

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

	// Prompts require a workspace (migration 000045); create one for the test.
	var ws struct {
		ID string `json:"id"`
	}
	wsResp, err := alice.doJSON("POST", "/api/v1/workspaces",
		map[string]string{"name": "Prompts E2E WS", "description": "for prompt CRUD"}, &ws)
	require.NoError(t, err)
	require.Equal(t, 201, wsResp.StatusCode)
	defer alice.doJSON("DELETE", "/api/v1/workspaces/"+ws.ID, nil, nil)

	// Use unique command name to avoid collision with prior test runs
	uniqueCmd := fmt.Sprintf("e2e-test-%d", time.Now().UnixMilli())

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
			"workspace_id": ws.ID,
			"name":         "E2E Test Prompt",
			"command":      uniqueCmd,
			"content":      "You are a helpful assistant.",
			"tags":         []string{"test"},
			"variables":    []map[string]interface{}{},
			"is_enabled":   true,
		}, &pt)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)
	assert.Equal(t, 1, pt.Version)
	assert.Equal(t, uniqueCmd, pt.Command)
	assert.True(t, pt.IsEnabled)
	defer alice.doJSON("DELETE", "/api/v1/prompts/"+pt.ID, nil, nil) // cleanup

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
	assert.Greater(t, pt2.Version, pt.Version, "update should create a higher version")

	// List prompts — should show both versions
	var list struct {
		Prompts []struct {
			ID      string `json:"id"`
			Version int    `json:"version"`
		} `json:"prompts"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/prompts?workspace_id="+ws.ID, nil, &list)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.GreaterOrEqual(t, len(list.Prompts), 2, "should have at least our 2 versions")

	// List commands — should include our test command (other prompts may exist from prior runs)
	var commands struct {
		Prompts []struct {
			ID      string `json:"id"`
			Command string `json:"command"`
			Version int    `json:"version"`
		} `json:"prompts"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/prompts/commands?workspace_id="+ws.ID, nil, &commands)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	// Find our unique command in the list (other commands may exist)
	var foundCommand bool
	for _, cmd := range commands.Prompts {
		if cmd.Command == uniqueCmd {
			foundCommand = true
			assert.Greater(t, cmd.Version, 0, "command should have a version")
			break
		}
	}
	assert.True(t, foundCommand, "our command should appear in commands list")

	// Delete prompt (deletes all versions)
	resp, err = alice.doJSON("DELETE", "/api/v1/prompts/"+pt.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)
}
