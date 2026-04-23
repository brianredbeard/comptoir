//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2E_Agent_Blueprint_Install_Lifecycle(t *testing.T) {
	alice := newTestClient(apiURL)
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	// 1. Create workspace A (publisher)
	var wsA struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	resp, err := alice.doJSON("POST", "/api/v1/workspaces",
		map[string]string{"name": "Publisher Workspace", "description": "Agent publisher"}, &wsA)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)
	assert.NotEmpty(t, wsA.ID)
	defer alice.doJSON("DELETE", "/api/v1/workspaces/"+wsA.ID, nil, nil)

	// 2. Create blueprint in workspace A (defaults to private visibility)
	var bp struct {
		ID         string  `json:"id"`
		Slug       string  `json:"slug"`
		Name       string  `json:"name"`
		Status     string  `json:"status"`
		Visibility string  `json:"visibility"`
		VersionID  *string `json:"current_version_id"`
	}
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+wsA.ID+"/blueprints",
		map[string]string{"name": "Test Agent", "slug": "test-agent", "description": "A test agent"}, &bp)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)
	assert.Equal(t, "test-agent", bp.Slug)
	assert.Equal(t, "draft", bp.Status)
	assert.Equal(t, "private", bp.Visibility)
	assert.Nil(t, bp.VersionID, "new blueprint should have no version yet")

	// 3. Create version (publish) in workspace A
	var version struct {
		ID        string `json:"id"`
		Version   string `json:"version"`
		Blueprint string `json:"blueprint_id"`
	}
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+wsA.ID+"/blueprints/"+bp.ID+"/versions",
		map[string]interface{}{
			"version": "1.0.0",
			"manifest": map[string]interface{}{
				"instructions": "You are a helpful agent",
			},
		}, &version)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)
	assert.Equal(t, "1.0.0", version.Version)
	assert.NotEmpty(t, version.ID)

	// 4. Create workspace B (consumer)
	var wsB struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	resp, err = alice.doJSON("POST", "/api/v1/workspaces",
		map[string]string{"name": "Consumer Workspace", "description": "Agent consumer"}, &wsB)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)
	defer alice.doJSON("DELETE", "/api/v1/workspaces/"+wsB.ID, nil, nil)

	// 5. Attempt install from B while blueprint is still private → expect 400/403
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+wsB.ID+"/installs",
		map[string]string{
			"blueprint_id":         bp.ID,
			"blueprint_version_id": version.ID,
			"display_name":         "Should Fail",
		}, nil)
	require.NoError(t, err)
	assert.Equal(t, 400, resp.StatusCode, "install should fail with private visibility")
	resp.Body.Close()

	// 6. Update blueprint visibility to org
	var bpUpdated struct {
		Visibility string `json:"visibility"`
	}
	resp, err = alice.doJSON("PUT", "/api/v1/workspaces/"+wsA.ID+"/blueprints/"+bp.ID,
		map[string]string{"name": "Test Agent", "description": "A test agent", "status": "published", "visibility": "org"}, &bpUpdated)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, "org", bpUpdated.Visibility)

	// 7. Install blueprint from A into workspace B (now allowed)
	var install struct {
		ID            string `json:"id"`
		DisplayName   string `json:"display_name"`
		BlueprintName string `json:"blueprint_name"`
		VersionString string `json:"version_string"`
	}
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+wsB.ID+"/installs",
		map[string]string{
			"blueprint_id":         bp.ID,
			"blueprint_version_id": version.ID,
			"display_name":         "Installed Test Agent",
		}, &install)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)
	assert.NotEmpty(t, install.ID)
	assert.Equal(t, "Installed Test Agent", install.DisplayName)

	// 8. List installs in workspace B
	var installList struct {
		Installs []struct {
			ID            string `json:"id"`
			DisplayName   string `json:"display_name"`
			BlueprintName string `json:"blueprint_name"`
			VersionString string `json:"version_string"`
		} `json:"installs"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/workspaces/"+wsB.ID+"/installs", nil, &installList)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	require.Len(t, installList.Installs, 1, "should have exactly 1 install")
	assert.Equal(t, "Test Agent", installList.Installs[0].BlueprintName)
	assert.Equal(t, "1.0.0", installList.Installs[0].VersionString)

	// 9. Repin install to same version (verify repin works)
	var repinned struct {
		ID string `json:"id"`
	}
	resp, err = alice.doJSON("PUT", "/api/v1/workspaces/"+wsB.ID+"/installs/"+install.ID+"/version",
		map[string]string{"version_id": version.ID}, &repinned)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)

	// 10. Delete install
	resp, err = alice.doJSON("DELETE", "/api/v1/workspaces/"+wsB.ID+"/installs/"+install.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)

	// 11. Verify hard delete — GET returns 404
	resp, err = alice.doJSON("GET", "/api/v1/workspaces/"+wsB.ID+"/installs/"+install.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 404, resp.StatusCode)
	resp.Body.Close()

	// Workspaces cleaned up via defer
}
