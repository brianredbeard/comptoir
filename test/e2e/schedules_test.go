//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2E_Schedule_Lifecycle(t *testing.T) {
	alice := newTestClient(apiURL)
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	// Setup: workspace → blueprint → version → publish → install
	var ws struct{ ID string `json:"id"` }
	resp, err := alice.doJSON("POST", "/api/v1/workspaces",
		map[string]string{"name": "Schedule Test Workspace"}, &ws)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	defer alice.doJSON("DELETE", "/api/v1/workspaces/"+ws.ID, nil, nil)

	var bp struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/blueprints",
		map[string]string{"name": "Schedule Agent", "slug": "schedule-agent"}, &bp)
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
		map[string]string{"name": "Schedule Agent", "status": "published", "visibility": "org"}, nil)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	var install struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/installs",
		map[string]interface{}{
			"blueprint_id":         bp.ID,
			"blueprint_version_id": ver.ID,
			"display_name":         "Schedule Install",
		}, &install)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)

	// 1. Create schedule
	var sched struct {
		ID        string  `json:"id"`
		Name      string  `json:"name"`
		CronExpr  string  `json:"cron_expr"`
		Timezone  string  `json:"timezone"`
		Enabled   bool    `json:"enabled"`
		NextRunAt *string `json:"next_run_at"`
	}
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/schedules",
		map[string]interface{}{
			"install_id": install.ID,
			"name":       "Daily Report",
			"cron_expr":  "0 9 * * *",
			"timezone":   "America/New_York",
		}, &sched)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)
	assert.Equal(t, "Daily Report", sched.Name)
	assert.Equal(t, "0 9 * * *", sched.CronExpr)
	assert.Equal(t, "America/New_York", sched.Timezone)
	assert.True(t, sched.Enabled)
	assert.NotNil(t, sched.NextRunAt, "next_run_at should be computed")

	// 2. Get schedule
	var getSched struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		CronExpr string `json:"cron_expr"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/workspaces/"+ws.ID+"/schedules/"+sched.ID, nil, &getSched)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, sched.ID, getSched.ID)

	// 3. List schedules
	var schedList []*struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("GET", "/api/v1/workspaces/"+ws.ID+"/schedules", nil, &schedList)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.GreaterOrEqual(t, len(schedList), 1)

	// 4. List schedules filtered by install
	resp, err = alice.doJSON("GET", "/api/v1/workspaces/"+ws.ID+"/schedules?install_id="+install.ID, nil, &schedList)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.GreaterOrEqual(t, len(schedList), 1)

	// 5. Disable schedule
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/schedules/"+sched.ID+"/disable", nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)

	// Verify disabled
	var disabledSched struct {
		Enabled   bool    `json:"enabled"`
		NextRunAt *string `json:"next_run_at"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/workspaces/"+ws.ID+"/schedules/"+sched.ID, nil, &disabledSched)
	require.NoError(t, err)
	assert.False(t, disabledSched.Enabled)
	assert.Nil(t, disabledSched.NextRunAt, "disabled schedule should have no next_run_at")

	// 6. Re-enable schedule
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/schedules/"+sched.ID+"/enable", nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)

	var enabledSched struct {
		Enabled   bool    `json:"enabled"`
		NextRunAt *string `json:"next_run_at"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/workspaces/"+ws.ID+"/schedules/"+sched.ID, nil, &enabledSched)
	require.NoError(t, err)
	assert.True(t, enabledSched.Enabled)
	assert.NotNil(t, enabledSched.NextRunAt, "re-enabled schedule should have next_run_at")

	// 7. Update schedule
	resp, err = alice.doJSON("PUT", "/api/v1/workspaces/"+ws.ID+"/schedules/"+sched.ID,
		map[string]interface{}{
			"name":      "Weekly Report",
			"cron_expr": "0 9 * * 1",
			"timezone":  "UTC",
		}, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)

	// 8. Delete schedule
	resp, err = alice.doJSON("DELETE", "/api/v1/workspaces/"+ws.ID+"/schedules/"+sched.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)

	// Verify deleted
	resp, err = alice.doJSON("GET", "/api/v1/workspaces/"+ws.ID+"/schedules/"+sched.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 404, resp.StatusCode)
	resp.Body.Close()
}

func TestE2E_Schedule_InvalidCron(t *testing.T) {
	alice := newTestClient(apiURL)
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	var ws struct{ ID string `json:"id"` }
	resp, err := alice.doJSON("POST", "/api/v1/workspaces",
		map[string]string{"name": "Bad Cron WS"}, &ws)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	defer alice.doJSON("DELETE", "/api/v1/workspaces/"+ws.ID, nil, nil)

	var bp struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/blueprints",
		map[string]string{"name": "Cron Agent", "slug": "cron-agent"}, &bp)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)

	var ver struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/blueprints/"+bp.ID+"/versions",
		map[string]interface{}{
			"version":  "1.0.0",
			"manifest": map[string]interface{}{"instructions": "test"},
		}, &ver)
	require.NoError(t, err)

	resp, err = alice.doJSON("PUT", "/api/v1/workspaces/"+ws.ID+"/blueprints/"+bp.ID,
		map[string]string{"name": "Cron Agent", "status": "published", "visibility": "org"}, nil)
	require.NoError(t, err)

	var install struct{ ID string `json:"id"` }
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/installs",
		map[string]interface{}{
			"blueprint_id":         bp.ID,
			"blueprint_version_id": ver.ID,
			"display_name":         "Cron Install",
		}, &install)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)

	// Create schedule with invalid cron expression
	resp, err = alice.doJSON("POST", "/api/v1/workspaces/"+ws.ID+"/schedules",
		map[string]interface{}{
			"install_id": install.ID,
			"name":       "Bad Schedule",
			"cron_expr":  "not-a-cron",
		}, nil)
	require.NoError(t, err)
	assert.Equal(t, 400, resp.StatusCode, "invalid cron should return 400")
	resp.Body.Close()
}
