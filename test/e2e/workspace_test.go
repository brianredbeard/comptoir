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

	// Create prompt
	var pt struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Version int    `json:"version"`
	}
	resp, err := alice.doJSON("POST", "/api/v1/prompts",
		map[string]interface{}{
			"name":    "Test Prompt",
			"content": "You are a helpful assistant.",
			"tags":    []string{"test"},
		}, &pt)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)
	assert.Equal(t, 1, pt.Version)

	// List prompts
	var list struct {
		Prompts []struct{ ID string `json:"id"` } `json:"prompts"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/prompts", nil, &list)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.GreaterOrEqual(t, len(list.Prompts), 1)

	// Delete prompt
	resp, err = alice.doJSON("DELETE", "/api/v1/prompts/"+pt.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)
}
