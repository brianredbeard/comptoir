package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStore_CreateRun_ValidInstall(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	installID := uuid.New()

	run := &models.AgentRun{
		WorkspaceID:        wsID,
		InstallID:          &installID,
		Status:             "pending",
		TriggerType:        "manual",
		BillingWorkspaceID: wsID,
		InitiatedBy:        uuidPtr(uuid.New()),
	}

	// Expect install validation query
	mock.ExpectQuery("SELECT EXISTS").
		WithArgs(installID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))

	// Expect insert with event history initialization
	newID := uuid.New()
	now := time.Now()
	mock.ExpectQuery("INSERT INTO agent_runs").
		WithArgs(run.WorkspaceID, run.InstallID, run.Status, run.TriggerType, run.TriggerRef, run.InitiatedBy, run.BillingWorkspaceID, pgxmock.AnyArg()). // AnyArg for JSONB event_history
		WillReturnRows(pgxmock.NewRows([]string{"id", "created_at"}).
			AddRow(newID, now))

	err = store.CreateRun(context.Background(), run)
	require.NoError(t, err)
	assert.Equal(t, newID, run.ID)
	assert.Equal(t, now.Unix(), run.CreatedAt.Unix())
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_CreateRun_InvalidInstall(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	installID := uuid.New()

	run := &models.AgentRun{
		WorkspaceID:        wsID,
		InstallID:          &installID,
		Status:             "pending",
		TriggerType:        "manual",
		BillingWorkspaceID: wsID,
	}

	// Install doesn't exist or belongs to different workspace
	mock.ExpectQuery("SELECT EXISTS").
		WithArgs(installID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))

	err = store.CreateRun(context.Background(), run)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_StartRun_FromPending(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	runID := uuid.New()

	// Fetch current event history (for appendEventWithTruncation)
	currentHistory := json.RawMessage(`[{"status":"pending","timestamp":"2026-04-23T00:00:00Z"}]`)
	mock.ExpectQuery("SELECT event_history FROM agent_runs").
		WithArgs(runID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"event_history"}).AddRow(currentHistory))

	// Expect parameterized UPDATE: status/required-status are bound params ($4/$5).
	mock.ExpectExec("UPDATE agent_runs SET status = \\$4").
		WithArgs(runID, wsID, pgxmock.AnyArg(), "running", "pending"). // AnyArg for jsonb event
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.StartRun(context.Background(), wsID, runID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_StartRun_InvalidTransition(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	runID := uuid.New()

	// Fetch event history first
	currentHistory := json.RawMessage(`[{"status":"running","timestamp":"2026-04-23T00:00:00Z"}]`)
	mock.ExpectQuery("SELECT event_history FROM agent_runs").
		WithArgs(runID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"event_history"}).AddRow(currentHistory))

	// Run is already running/completed — no rows affected
	mock.ExpectExec("UPDATE agent_runs SET status = \\$4").
		WithArgs(runID, wsID, pgxmock.AnyArg(), "running", "pending").
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))

	err = store.StartRun(context.Background(), wsID, runID)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidState)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_CompleteRun_WithArtifacts(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	runID := uuid.New()
	artifacts := json.RawMessage(`{"result": "success"}`)

	// Fetch current event history
	currentHistory := json.RawMessage(`[{"status":"pending","timestamp":"2026-04-23T00:00:00Z"},{"status":"running","timestamp":"2026-04-23T00:01:00Z"}]`)
	mock.ExpectQuery("SELECT event_history FROM agent_runs").
		WithArgs(runID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"event_history"}).AddRow(currentHistory))

	mock.ExpectExec("UPDATE agent_runs SET status = 'completed'").
		WithArgs(runID, wsID, artifacts, pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.CompleteRun(context.Background(), wsID, runID, artifacts)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_FailRun_WithError(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	runID := uuid.New()
	errorMsg := "execution timeout"

	// Fetch current event history
	currentHistory := json.RawMessage(`[{"status":"pending","timestamp":"2026-04-23T00:00:00Z"},{"status":"running","timestamp":"2026-04-23T00:01:00Z"}]`)
	mock.ExpectQuery("SELECT event_history FROM agent_runs").
		WithArgs(runID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"event_history"}).AddRow(currentHistory))

	mock.ExpectExec("UPDATE agent_runs SET status = 'failed'").
		WithArgs(runID, wsID, errorMsg, pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.FailRun(context.Background(), wsID, runID, errorMsg)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_CancelRun(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	runID := uuid.New()

	// Fetch current event history
	currentHistory := json.RawMessage(`[{"status":"pending","timestamp":"2026-04-23T00:00:00Z"}]`)
	mock.ExpectQuery("SELECT event_history FROM agent_runs").
		WithArgs(runID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"event_history"}).AddRow(currentHistory))

	mock.ExpectExec("UPDATE agent_runs SET status = 'cancelled'").
		WithArgs(runID, wsID, pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.CancelRun(context.Background(), wsID, runID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetRun(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	runID := uuid.New()

	rows := pgxmock.NewRows([]string{"id", "workspace_id", "install_id", "status", "trigger_type", "trigger_ref", "initiated_by", "started_at", "completed_at", "error_message", "artifacts", "event_history", "billing_workspace_id", "created_at"}).
		AddRow(runID, wsID, nil, "pending", "manual", nil, nil, nil, nil, nil, nil, json.RawMessage("[]"), wsID, time.Now())

	mock.ExpectQuery("SELECT (.+) FROM agent_runs").
		WithArgs(wsID, runID).
		WillReturnRows(rows)

	run, err := store.GetRun(context.Background(), wsID, runID)
	require.NoError(t, err)
	assert.NotNil(t, run)
	assert.Equal(t, runID, run.ID)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ListRunsByWorkspace(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()

	rows := pgxmock.NewRows([]string{"id", "workspace_id", "install_id", "status", "trigger_type", "trigger_ref", "initiated_by", "started_at", "completed_at", "error_message", "artifacts", "event_history", "billing_workspace_id", "created_at"}).
		AddRow(uuid.New(), wsID, nil, "pending", "manual", nil, nil, nil, nil, nil, nil, json.RawMessage("[]"), wsID, time.Now()).
		AddRow(uuid.New(), wsID, nil, "completed", "schedule", nil, nil, timePtr(time.Now()), timePtr(time.Now()), nil, nil, json.RawMessage("[]"), wsID, time.Now())

	mock.ExpectQuery("SELECT (.+) FROM agent_runs WHERE workspace_id").
		WithArgs(wsID).
		WillReturnRows(rows)

	runs, err := store.ListRunsByWorkspace(context.Background(), wsID, nil, "")
	require.NoError(t, err)
	assert.Len(t, runs, 2)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_EventHistoryTruncation(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	runID := uuid.New()

	// Build event history with 1000 entries
	var events []models.RunEventEntry
	for i := 0; i < 1000; i++ {
		events = append(events, models.RunEventEntry{
			Status:    "running",
			Timestamp: time.Now().UTC(),
			Detail:    fmt.Sprintf("event %d", i),
		})
	}
	oldestEvent := events[0]
	currentHistory, err := json.Marshal(events)
	require.NoError(t, err)

	// Fetch current history (1000 events)
	mock.ExpectQuery("SELECT event_history FROM agent_runs").
		WithArgs(runID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"event_history"}).AddRow(currentHistory))

	// Expect UPDATE with truncated history (oldest removed)
	mock.ExpectExec("UPDATE agent_runs SET status = 'completed'").
		WithArgs(runID, wsID, pgxmock.AnyArg(), pgxmock.AnyArg()). // artifacts, truncated event_history
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.CompleteRun(context.Background(), wsID, runID, json.RawMessage(`{}`))
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	// Verify truncation logic by calling appendEventWithTruncation directly
	mock.ExpectQuery("SELECT event_history FROM agent_runs").
		WithArgs(runID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"event_history"}).AddRow(currentHistory))

	newEvent := models.RunEventEntry{Status: "completed", Timestamp: time.Now().UTC()}
	newHistory, err := store.appendEventWithTruncation(context.Background(), wsID, runID, newEvent)
	require.NoError(t, err)

	var resultEvents []models.RunEventEntry
	err = json.Unmarshal(newHistory, &resultEvents)
	require.NoError(t, err)

	// Should have exactly 1000 events (oldest removed, new one added)
	assert.Len(t, resultEvents, 1000)
	// First event should NOT be the oldest (it was truncated)
	assert.NotEqual(t, oldestEvent.Detail, resultEvents[0].Detail)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ClaimPendingRuns_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	runID1 := uuid.New()
	runID2 := uuid.New()
	wsID := uuid.New()
	installID := uuid.New()
	now := time.Now()

	// Expect CTE query with FOR UPDATE SKIP LOCKED
	rows := pgxmock.NewRows([]string{"id", "workspace_id", "install_id", "status", "trigger_type", "trigger_ref", "initiated_by", "started_at", "completed_at", "error_message", "artifacts", "event_history", "billing_workspace_id", "created_at"}).
		AddRow(runID1, wsID, &installID, "running", "manual", nil, nil, &now, nil, nil, nil, json.RawMessage(`[{"status":"pending","timestamp":"2026-04-23T00:00:00Z"},{"status":"running","timestamp":"`+now.Format(time.RFC3339)+`"}]`), wsID, now).
		AddRow(runID2, wsID, &installID, "running", "schedule", nil, nil, &now, nil, nil, nil, json.RawMessage(`[{"status":"pending","timestamp":"2026-04-23T00:00:00Z"},{"status":"running","timestamp":"`+now.Format(time.RFC3339)+`"}]`), wsID, now)

	mock.ExpectQuery("WITH claimed AS").
		WithArgs(2).
		WillReturnRows(rows)

	runs, err := store.ClaimPendingRuns(context.Background(), 2)
	require.NoError(t, err)
	assert.Len(t, runs, 2)
	assert.Equal(t, "running", runs[0].Status)
	assert.NotNil(t, runs[0].StartedAt)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ClaimPendingRuns_NoPendingRuns(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	// No rows returned
	rows := pgxmock.NewRows([]string{"id", "workspace_id", "install_id", "status", "trigger_type", "trigger_ref", "initiated_by", "started_at", "completed_at", "error_message", "artifacts", "event_history", "billing_workspace_id", "created_at"})

	mock.ExpectQuery("WITH claimed AS").
		WithArgs(5).
		WillReturnRows(rows)

	runs, err := store.ClaimPendingRuns(context.Background(), 5)
	require.NoError(t, err)
	assert.Empty(t, runs)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_LoadExecutionContext_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	wsID := uuid.New()
	installID := uuid.New()
	blueprintID := uuid.New()
	versionID := uuid.New()

	run := &models.AgentRun{
		WorkspaceID: wsID,
		InstallID:   &installID,
	}

	// Expect JOIN query to load install + version + manifest
	now := time.Now()
	manifestBytes := []byte(`{"instructions":"Do the thing","execution_contract":{"model_families":["openai"]}}`)
	installRows := pgxmock.NewRows([]string{
		"ai_id", "ai_workspace_id", "ai_blueprint_id", "ai_blueprint_version_id",
		"ai_display_name", "ai_status", "ai_update_channel", "ai_overrides",
		"ai_created_by", "ai_created_at", "ai_updated_at",
		"v_id", "v_blueprint_id", "v_version", "v_manifest",
		"v_published_at", "v_created_by", "v_created_at",
	}).
		AddRow(
			installID, wsID, &blueprintID, &versionID,
			"My Agent", "active", "pinned", []byte(`{}`),
			nil, now, now,
			versionID, blueprintID, "1.0.0", manifestBytes,
			now, nil, now,
		)

	mock.ExpectQuery("SELECT (.+) FROM agent_installs ai JOIN agent_blueprint_versions v").
		WithArgs(installID, wsID).
		WillReturnRows(installRows)

	execCtx, err := store.LoadExecutionContext(context.Background(), run)
	require.NoError(t, err)
	require.NotNil(t, execCtx)
	assert.Equal(t, installID, execCtx.Install.ID)
	assert.Equal(t, versionID, execCtx.Version.ID)
	assert.Equal(t, "Do the thing", execCtx.Manifest.Instructions)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_LoadExecutionContext_NilInstallID(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	run := &models.AgentRun{
		WorkspaceID: uuid.New(),
		InstallID:   nil, // Install was deleted
	}

	execCtx, err := store.LoadExecutionContext(context.Background(), run)
	require.Error(t, err)
	assert.Nil(t, execCtx)
	assert.Contains(t, err.Error(), "install_id is nil")
	require.NoError(t, mock.ExpectationsWereMet())
}

// Helper functions
func uuidPtr(id uuid.UUID) *uuid.UUID {
	return &id
}

func timePtr(t time.Time) *time.Time {
	return &t
}
