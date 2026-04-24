package agents

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScheduler_PollCreatesRun(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	scheduler := NewScheduler(store, 100*time.Millisecond)

	schedID := uuid.New()
	wsID := uuid.New()
	installID := uuid.New()
	dueTime := time.Now().Add(-1 * time.Minute)

	// First poll finds one due schedule
	rows := pgxmock.NewRows([]string{"id", "workspace_id", "install_id", "name", "cron_expr", "timezone", "enabled", "next_run_at", "last_run_at", "last_run_id", "input_params", "created_by", "created_at", "updated_at"}).
		AddRow(schedID, wsID, installID, "Daily", "0 9 * * *", "UTC", true, &dueTime, nil, nil, nil, ptrUUID(uuid.New()), time.Now(), time.Now())
	mock.ExpectQuery("SELECT (.+) FROM agent_schedules WHERE enabled = true AND next_run_at").
		WillReturnRows(rows)

	// ClaimAndCreateRun transaction
	mock.ExpectBegin()
	mock.ExpectQuery("UPDATE agent_schedules SET next_run_at").
		WithArgs(schedID, pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(schedID))
	mock.ExpectQuery("INSERT INTO agent_runs").
		WithArgs(wsID, &installID, "pending", "schedule", &schedID, wsID, pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id", "created_at"}).AddRow(uuid.New(), time.Now()))
	mock.ExpectExec("UPDATE agent_schedules SET last_run_id").
		WithArgs(schedID, pgxmock.AnyArg()). // runID
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	mock.ExpectCommit()

	// Second poll (after interval) finds no schedules
	mock.ExpectQuery("SELECT (.+) FROM agent_schedules WHERE enabled = true AND next_run_at").
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace_id", "install_id", "name", "cron_expr", "timezone", "enabled", "next_run_at", "last_run_at", "last_run_id", "input_params", "created_by", "created_at", "updated_at"}))

	ctx, cancel := context.WithCancel(context.Background())
	scheduler.Start(ctx)

	// Wait for at least two poll iterations
	time.Sleep(250 * time.Millisecond)

	cancel()
	scheduler.Stop()

	require.NoError(t, mock.ExpectationsWereMet())
}

func TestScheduler_GracefulShutdown(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	scheduler := NewScheduler(store, 10*time.Second) // Long interval

	// No schedules
	mock.ExpectQuery("SELECT (.+) FROM agent_schedules WHERE enabled = true AND next_run_at").
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace_id", "install_id", "name", "cron_expr", "timezone", "enabled", "next_run_at", "last_run_at", "last_run_id", "input_params", "created_by", "created_at", "updated_at"}))

	ctx, cancel := context.WithCancel(context.Background())
	scheduler.Start(ctx)

	// Cancel immediately
	time.Sleep(50 * time.Millisecond)
	cancel()

	start := time.Now()
	scheduler.Stop()
	elapsed := time.Since(start)

	// Should exit within 5 seconds
	assert.Less(t, elapsed, 5*time.Second, "scheduler should exit within 5 seconds")
	require.NoError(t, mock.ExpectationsWereMet())
}
