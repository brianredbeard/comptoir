package agents

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStore_CreateSchedule_ValidInstall(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	installID := uuid.New()

	schedule := &models.AgentSchedule{
		WorkspaceID: wsID,
		InstallID:   installID,
		Name:        "Daily Report",
		CronExpr:    "0 9 * * *",
		Timezone:    "UTC",
		Enabled:     true,
		CreatedBy:   ptrUUID(uuid.New()),
	}

	// Expect install validation query
	mock.ExpectQuery("SELECT EXISTS").
		WithArgs(installID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))

	// Expect insert with computed next_run_at
	newID := uuid.New()
	now := time.Now()
	mock.ExpectQuery("INSERT INTO agent_schedules").
		WithArgs(schedule.WorkspaceID, schedule.InstallID, schedule.Name, schedule.CronExpr, schedule.Timezone, schedule.Enabled, pgxmock.AnyArg(), schedule.InputParams, schedule.CreatedBy).
		WillReturnRows(pgxmock.NewRows([]string{"id", "created_at", "updated_at"}).
			AddRow(newID, now, now))

	err = store.CreateSchedule(context.Background(), schedule)
	require.NoError(t, err)
	assert.Equal(t, newID, schedule.ID)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_CreateSchedule_InvalidCronExpr(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	installID := uuid.New()

	schedule := &models.AgentSchedule{
		WorkspaceID: wsID,
		InstallID:   installID,
		Name:        "Bad Schedule",
		CronExpr:    "not-a-cron-expr",
		Timezone:    "UTC",
		CreatedBy:   ptrUUID(uuid.New()),
	}

	// Expect install validation query first
	mock.ExpectQuery("SELECT EXISTS").
		WithArgs(installID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))

	// Should fail on cron parsing (after install validation)
	err = store.CreateSchedule(context.Background(), schedule)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cron")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_CreateSchedule_InvalidInstall(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	installID := uuid.New()

	schedule := &models.AgentSchedule{
		WorkspaceID: wsID,
		InstallID:   installID,
		Name:        "Test Schedule",
		CronExpr:    "0 9 * * *",
		Timezone:    "UTC",
		CreatedBy:   ptrUUID(uuid.New()),
	}

	// Install doesn't exist or belongs to different workspace
	mock.ExpectQuery("SELECT EXISTS").
		WithArgs(installID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))

	err = store.CreateSchedule(context.Background(), schedule)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetDueSchedules(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	schedID := uuid.New()
	wsID := uuid.New()
	installID := uuid.New()
	dueTime := time.Now().Add(-1 * time.Minute)

	rows := pgxmock.NewRows([]string{"id", "workspace_id", "install_id", "name", "cron_expr", "timezone", "enabled", "next_run_at", "last_run_at", "last_run_id", "input_params", "created_by", "created_at", "updated_at"}).
		AddRow(schedID, wsID, installID, "Daily", "0 9 * * *", "UTC", true, &dueTime, nil, nil, nil, ptrUUID(uuid.New()), time.Now(), time.Now())

	mock.ExpectQuery("SELECT (.+) FROM agent_schedules WHERE enabled = true AND next_run_at").
		WillReturnRows(rows)

	schedules, err := store.GetDueSchedules(context.Background())
	require.NoError(t, err)
	assert.Len(t, schedules, 1)
	assert.Equal(t, schedID, schedules[0].ID)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ClaimAndCreateRun_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	schedID := uuid.New()
	wsID := uuid.New()
	installID := uuid.New()

	schedule := &models.AgentSchedule{
		ID:          schedID,
		WorkspaceID: wsID,
		InstallID:   installID,
		CronExpr:    "0 9 * * *",
		Timezone:    "UTC",
	}

	// Transaction
	mock.ExpectBegin()

	// Claim schedule (returns schedID if successful)
	mock.ExpectQuery("UPDATE agent_schedules SET next_run_at").
		WithArgs(schedID, pgxmock.AnyArg()). // next_run_at computed
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(schedID))

	// Insert run (install_id is *uuid.UUID pointer)
	runID := uuid.New()
	now := time.Now()
	mock.ExpectQuery("INSERT INTO agent_runs").
		WithArgs(wsID, &installID, "pending", "schedule", &schedID, wsID, pgxmock.AnyArg()). // event_history
		WillReturnRows(pgxmock.NewRows([]string{"id", "created_at"}).AddRow(runID, now))

	// Update last_run_id
	mock.ExpectExec("UPDATE agent_schedules SET last_run_id").
		WithArgs(schedID, runID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	mock.ExpectCommit()

	run, err := store.ClaimAndCreateRun(context.Background(), schedule)
	require.NoError(t, err)
	assert.NotNil(t, run)
	assert.Equal(t, runID, run.ID)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ClaimAndCreateRun_AlreadyClaimed(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	schedID := uuid.New()
	wsID := uuid.New()
	installID := uuid.New()

	schedule := &models.AgentSchedule{
		ID:          schedID,
		WorkspaceID: wsID,
		InstallID:   installID,
		CronExpr:    "0 9 * * *",
		Timezone:    "UTC",
	}

	// Transaction
	mock.ExpectBegin()

	// Claim fails (another instance already claimed) — no rows returned
	mock.ExpectQuery("UPDATE agent_schedules SET next_run_at").
		WithArgs(schedID, pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id"}))

	mock.ExpectRollback()

	run, err := store.ClaimAndCreateRun(context.Background(), schedule)
	require.NoError(t, err)
	assert.Nil(t, run) // No run created
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_EnableSchedule(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	schedID := uuid.New()

	// Fetch schedule to get cron_expr and timezone
	mock.ExpectQuery("SELECT (.+) FROM agent_schedules WHERE").
		WithArgs(wsID, schedID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace_id", "install_id", "name", "cron_expr", "timezone", "enabled", "next_run_at", "last_run_at", "last_run_id", "input_params", "created_by", "created_at", "updated_at"}).
			AddRow(schedID, wsID, uuid.New(), "Test", "0 9 * * *", "UTC", false, nil, nil, nil, nil, ptrUUID(uuid.New()), time.Now(), time.Now()))

	mock.ExpectExec("UPDATE agent_schedules SET enabled = true, next_run_at").
		WithArgs(schedID, wsID, pgxmock.AnyArg()). // computed next_run_at
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.EnableSchedule(context.Background(), wsID, schedID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_DisableSchedule(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	schedID := uuid.New()

	mock.ExpectExec("UPDATE agent_schedules SET enabled = false, next_run_at = NULL").
		WithArgs(schedID, wsID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.DisableSchedule(context.Background(), wsID, schedID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ListSchedulesByWorkspace(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()

	rows := pgxmock.NewRows([]string{"id", "workspace_id", "install_id", "name", "cron_expr", "timezone", "enabled", "next_run_at", "last_run_at", "last_run_id", "input_params", "created_by", "created_at", "updated_at"}).
		AddRow(uuid.New(), wsID, uuid.New(), "Daily", "0 9 * * *", "UTC", true, nil, nil, nil, nil, ptrUUID(uuid.New()), time.Now(), time.Now())

	mock.ExpectQuery("SELECT (.+) FROM agent_schedules WHERE workspace_id").
		WithArgs(wsID).
		WillReturnRows(rows)

	schedules, err := store.ListSchedulesByWorkspace(context.Background(), wsID, nil)
	require.NoError(t, err)
	assert.Len(t, schedules, 1)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_UpdateSchedule(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	schedID := uuid.New()

	mock.ExpectExec("UPDATE agent_schedules").
		WithArgs(schedID, wsID, "Updated", "0 12 * * *", "America/New_York", pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.UpdateSchedule(context.Background(), wsID, schedID, "Updated", "0 12 * * *", "America/New_York", nil)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_DeleteSchedule(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	schedID := uuid.New()

	mock.ExpectExec("DELETE FROM agent_schedules").
		WithArgs(schedID, wsID).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	err = store.DeleteSchedule(context.Background(), wsID, schedID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ContainsAny(t *testing.T) {
	assert.True(t, containsAny("invalid cron expression", []string{"cron", "parse"}))
	assert.True(t, containsAny("parse error", []string{"cron", "parse"}))
	assert.False(t, containsAny("some other error", []string{"cron", "parse"}))
}
