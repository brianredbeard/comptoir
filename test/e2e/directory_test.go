//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2E_Directory_PublishedBlueprints(t *testing.T) {
	alice := newTestClient(apiURL)
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	// Create workspace and publish a blueprint with org visibility
	var ws struct{ ID string `json:"id"` }
	resp, err := alice.doJSON("POST", "/api/v1/workspaces",
		map[string]string{"name": "Directory Test Workspace"}, &ws)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	defer alice.doJSON("DELETE", "/api/v1/workspaces/"+ws.ID, nil, nil)

	var bp struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/blueprints",
		map[string]string{"name": "Directory Agent", "slug": "directory-agent", "description": "A discoverable agent"}, &bp)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)

	var ver struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/blueprints/"+bp.ID+"/versions",
		map[string]interface{}{
			"version": "1.0.0",
			"manifest": map[string]interface{}{
				"instructions": "A helpful agent for directory testing",
				"tool_requirements": []map[string]interface{}{
					{"name": "search", "category": "utility", "required": true},
				},
			},
		}, &ver)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)

	// Publish with org visibility
	resp, err = alice.doJSON("PUT", "/api/v1/workspaces/"+ws.ID+"/blueprints/"+bp.ID,
		map[string]string{"name": "Directory Agent", "description": "A discoverable agent", "status": "published", "visibility": "org"}, nil)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	// 1. List directory — should include our published blueprint
	var dirList []struct {
		BlueprintID    string `json:"blueprint_id"`
		Name           string `json:"name"`
		Visibility     string `json:"visibility"`
		LatestVersion  string `json:"latest_version"`
		InterfaceCount int    `json:"interface_count"`
		InstallCount   int    `json:"install_count"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/directory/blueprints", nil, &dirList)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)

	found := false
	for _, entry := range dirList {
		if entry.BlueprintID == bp.ID {
			found = true
			assert.Equal(t, "Directory Agent", entry.Name)
			assert.Equal(t, "org", entry.Visibility)
			assert.Equal(t, "1.0.0", entry.LatestVersion)
			break
		}
	}
	assert.True(t, found, "published blueprint should appear in directory")

	// 2. Get single directory entry
	var dirEntry struct {
		BlueprintID   string `json:"blueprint_id"`
		Name          string `json:"name"`
		LatestVersion string `json:"latest_version"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/directory/blueprints/"+bp.ID, nil, &dirEntry)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, "Directory Agent", dirEntry.Name)

	// 3. Search directory by name
	resp, err = alice.doJSON("GET", "/api/v1/directory/blueprints?q=Directory", nil, &dirList)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	found = false
	for _, entry := range dirList {
		if entry.BlueprintID == bp.ID {
			found = true
			break
		}
	}
	assert.True(t, found, "blueprint should be findable by name search")

	// 4. Filter by workspace
	resp, err = alice.doJSON("GET", "/api/v1/directory/blueprints?workspace_id="+ws.ID, nil, &dirList)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	found = false
	for _, entry := range dirList {
		if entry.BlueprintID == bp.ID {
			found = true
			break
		}
	}
	assert.True(t, found, "blueprint should be findable by workspace filter")
}

func TestE2E_Directory_PrivateExcluded(t *testing.T) {
	alice := newTestClient(apiURL)
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	// Create and publish a PRIVATE blueprint
	var ws struct{ ID string `json:"id"` }
	resp, err := alice.doJSON("POST", "/api/v1/workspaces",
		map[string]string{"name": "Private Dir WS"}, &ws)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	defer alice.doJSON("DELETE", "/api/v1/workspaces/"+ws.ID, nil, nil)

	var bp struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/blueprints",
		map[string]string{"name": "Private Agent", "slug": "private-agent"}, &bp)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)

	var ver struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/blueprints/"+bp.ID+"/versions",
		map[string]interface{}{
			"version":  "1.0.0",
			"manifest": map[string]interface{}{"instructions": "private"},
		}, &ver)
	require.NoError(t, err)

	// Publish but keep private visibility
	resp, err = alice.doJSON("PUT", "/api/v1/workspaces/"+ws.ID+"/blueprints/"+bp.ID,
		map[string]string{"name": "Private Agent", "status": "published", "visibility": "private"}, nil)
	require.NoError(t, err)

	// Directory should NOT include private blueprints
	var dirList []struct {
		BlueprintID string `json:"blueprint_id"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/directory/blueprints", nil, &dirList)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)

	for _, entry := range dirList {
		assert.NotEqual(t, bp.ID, entry.BlueprintID, "private blueprint should NOT appear in directory")
	}

	// Direct GET should return 404 for private blueprints
	resp, err = alice.doJSON("GET", "/api/v1/directory/blueprints/"+bp.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 404, resp.StatusCode, "private blueprint should return 404 from directory")
	resp.Body.Close()
}

func TestE2E_Directory_NonexistentBlueprint(t *testing.T) {
	alice := newTestClient(apiURL)
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	resp, err := alice.doJSON("GET", "/api/v1/directory/blueprints/00000000-0000-0000-0000-000000000000", nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 404, resp.StatusCode)
	resp.Body.Close()
}
