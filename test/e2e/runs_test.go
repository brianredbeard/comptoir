//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2E_Run_Lifecycle(t *testing.T) {
	alice := newTestClient(apiURL)
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	// Setup: workspace → blueprint → version → publish → install
	var ws struct{ ID string `json:"id"` }
	resp, err := alice.doJSON("POST", "/api/v1/workspaces",
		map[string]string{"name": "Run Test Workspace"}, &ws)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	defer alice.doJSON("DELETE", "/api/v1/workspaces/"+ws.ID, nil, nil)

	var bp struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/blueprints",
		map[string]string{"name": "Run Agent", "slug": "run-agent"}, &bp)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)

	var ver struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/blueprints/"+bp.ID+"/versions",
		map[string]interface{}{
			"version":  "1.0.0",
			"manifest": map[string]interface{}{"instructions": "test agent"},
		}, &ver)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)

	// Publish blueprint
	resp, err = alice.doJSON("PUT", "/api/v1/workspaces/"+ws.ID+"/blueprints/"+bp.ID,
		map[string]string{"name": "Run Agent", "status": "published", "visibility": "org"}, nil)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	var install struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/installs",
		map[string]interface{}{
			"blueprint_id":         bp.ID,
			"blueprint_version_id": ver.ID,
			"display_name":         "Run Test Install",
		}, &install)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)

	// 1. Create a run
	var run struct {
		ID          string `json:"id"`
		Status      string `json:"status"`
		TriggerType string `json:"trigger_type"`
	}
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/runs",
		map[string]string{"install_id": install.ID}, &run)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)
	assert.Equal(t, "pending", run.Status)
	assert.Equal(t, "manual", run.TriggerType)

	// 2. Get run
	var getRun struct {
		ID           string `json:"id"`
		Status       string `json:"status"`
		EventHistory []struct {
			Status string `json:"status"`
		} `json:"event_history"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/workspaces/"+ws.ID+"/runs/"+run.ID, nil, &getRun)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, "pending", getRun.Status)
	assert.GreaterOrEqual(t, len(getRun.EventHistory), 1, "should have creation event")

	// 3. Start run
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/runs/"+run.ID+"/start", nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)

	// 4. Verify running state
	resp, err = alice.doJSON("GET", "/api/v1/workspaces/"+ws.ID+"/runs/"+run.ID, nil, &getRun)
	require.NoError(t, err)
	assert.Equal(t, "running", getRun.Status)

	// 5. Complete run with artifacts
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/runs/"+run.ID+"/complete",
		map[string]interface{}{"artifacts": map[string]string{"output": "test result"}}, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)

	// 6. Verify completed state
	var completedRun struct {
		Status    string                 `json:"status"`
		Artifacts map[string]interface{} `json:"artifacts"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/workspaces/"+ws.ID+"/runs/"+run.ID, nil, &completedRun)
	require.NoError(t, err)
	assert.Equal(t, "completed", completedRun.Status)
	assert.NotNil(t, completedRun.Artifacts)

	// 7. List runs
	var runList []*struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("GET", "/api/v1/workspaces/"+ws.ID+"/runs", nil, &runList)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.GreaterOrEqual(t, len(runList), 1)

	// 8. List runs filtered by install
	resp, err = alice.doJSON("GET", "/api/v1/workspaces/"+ws.ID+"/runs?install_id="+install.ID, nil, &runList)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.GreaterOrEqual(t, len(runList), 1)
}

func TestE2E_Run_InvalidStateTransitions(t *testing.T) {
	alice := newTestClient(apiURL)
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	// Setup workspace + blueprint + install
	var ws struct{ ID string `json:"id"` }
	resp, err := alice.doJSON("POST", "/api/v1/workspaces",
		map[string]string{"name": "Run Invalid State WS"}, &ws)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	defer alice.doJSON("DELETE", "/api/v1/workspaces/"+ws.ID, nil, nil)

	var bp struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/blueprints",
		map[string]string{"name": "State Agent", "slug": "state-agent"}, &bp)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)

	var ver struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/blueprints/"+bp.ID+"/versions",
		map[string]interface{}{
			"version":  "1.0.0",
			"manifest": map[string]interface{}{"instructions": "test"},
		}, &ver)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)

	resp, err = alice.doJSON("PUT", "/api/v1/workspaces/"+ws.ID+"/blueprints/"+bp.ID,
		map[string]string{"name": "State Agent", "status": "published", "visibility": "org"}, nil)
	require.NoError(t, err)

	var install struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/installs",
		map[string]interface{}{
			"blueprint_id":         bp.ID,
			"blueprint_version_id": ver.ID,
			"display_name":         "State Install",
		}, &install)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)

	// Create and complete a run
	var run struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/runs",
		map[string]string{"install_id": install.ID}, &run)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)

	// Can't complete a pending run (must be running first)
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/runs/"+run.ID+"/complete",
		map[string]interface{}{"artifacts": map[string]string{}}, nil)
	require.NoError(t, err)
	assert.Equal(t, 409, resp.StatusCode, "completing a pending run should return 409")
	resp.Body.Close()

	// Start it, then try to start again
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/runs/"+run.ID+"/start", nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)

	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/runs/"+run.ID+"/start", nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 409, resp.StatusCode, "starting a running run should return 409")
	resp.Body.Close()

	// Cancel it
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/runs/"+run.ID+"/cancel", nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)

	// Can't start a cancelled run
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/runs/"+run.ID+"/start", nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 409, resp.StatusCode, "starting a cancelled run should return 409")
	resp.Body.Close()
}

func TestE2E_Run_InvalidInstall(t *testing.T) {
	alice := newTestClient(apiURL)
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	var ws struct{ ID string `json:"id"` }
	resp, err := alice.doJSON("POST", "/api/v1/workspaces",
		map[string]string{"name": "Run Bad Install WS"}, &ws)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	defer alice.doJSON("DELETE", "/api/v1/workspaces/"+ws.ID, nil, nil)

	// Create run with nonexistent install
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/runs",
		map[string]string{"install_id": "00000000-0000-0000-0000-000000000000"}, nil)
	require.NoError(t, err)
	assert.Equal(t, 404, resp.StatusCode, "run with invalid install should return 404")
	resp.Body.Close()
}
