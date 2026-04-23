package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/robfig/cron/v3"
)

// CreateSchedule creates a new agent schedule after validating install ownership and cron expression
func (s *Store) CreateSchedule(ctx context.Context, schedule *models.AgentSchedule) error {
	// Validate install exists and belongs to workspace
	var exists bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM agent_installs WHERE id = $1 AND workspace_id = $2)
	`, schedule.InstallID, schedule.WorkspaceID).Scan(&exists)
	if err != nil {
		return fmt.Errorf("validate install ownership: %w", err)
	}
	if !exists {
		return ErrNotFound
	}

	// Validate and compute next_run_at
	nextRun, err := computeNextRun(schedule.CronExpr, schedule.Timezone, time.Now())
	if err != nil {
		return fmt.Errorf("invalid cron expression: %w", err)
	}

	// Insert schedule
	err = s.pool.QueryRow(ctx, `
		INSERT INTO agent_schedules (workspace_id, install_id, name, cron_expr, timezone, enabled, next_run_at, input_params, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, created_at, updated_at
	`, schedule.WorkspaceID, schedule.InstallID, schedule.Name, schedule.CronExpr, schedule.Timezone, schedule.Enabled, nextRun, schedule.InputParams, schedule.CreatedBy).
		Scan(&schedule.ID, &schedule.CreatedAt, &schedule.UpdatedAt)

	if err != nil {
		return fmt.Errorf("insert schedule: %w", err)
	}

	schedule.NextRunAt = &nextRun
	return nil
}

// GetSchedule retrieves a single schedule by workspace + ID
func (s *Store) GetSchedule(ctx context.Context, workspaceID, id uuid.UUID) (*models.AgentSchedule, error) {
	var sched models.AgentSchedule
	err := s.pool.QueryRow(ctx, `
		SELECT id, workspace_id, install_id, name, cron_expr, timezone, enabled, next_run_at, last_run_at, last_run_id, input_params, created_by, created_at, updated_at
		FROM agent_schedules
		WHERE workspace_id = $1 AND id = $2
	`, workspaceID, id).Scan(
		&sched.ID, &sched.WorkspaceID, &sched.InstallID, &sched.Name, &sched.CronExpr, &sched.Timezone,
		&sched.Enabled, &sched.NextRunAt, &sched.LastRunAt, &sched.LastRunID, &sched.InputParams,
		&sched.CreatedBy, &sched.CreatedAt, &sched.UpdatedAt,
	)

	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get schedule: %w", err)
	}

	return &sched, nil
}

// ListSchedulesByWorkspace lists schedules for a workspace with optional install filter
func (s *Store) ListSchedulesByWorkspace(ctx context.Context, workspaceID uuid.UUID, installID *uuid.UUID) ([]*models.AgentSchedule, error) {
	query := `
		SELECT id, workspace_id, install_id, name, cron_expr, timezone, enabled, next_run_at, last_run_at, last_run_id, input_params, created_by, created_at, updated_at
		FROM agent_schedules
		WHERE workspace_id = $1
	`
	args := []interface{}{workspaceID}

	if installID != nil {
		query += " AND install_id = $2"
		args = append(args, *installID)
	}

	query += " ORDER BY created_at DESC"

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list schedules: %w", err)
	}
	defer rows.Close()

	var schedules []*models.AgentSchedule
	for rows.Next() {
		var sched models.AgentSchedule
		err := rows.Scan(
			&sched.ID, &sched.WorkspaceID, &sched.InstallID, &sched.Name, &sched.CronExpr, &sched.Timezone,
			&sched.Enabled, &sched.NextRunAt, &sched.LastRunAt, &sched.LastRunID, &sched.InputParams,
			&sched.CreatedBy, &sched.CreatedAt, &sched.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan schedule: %w", err)
		}
		schedules = append(schedules, &sched)
	}

	return schedules, rows.Err()
}

// UpdateSchedule updates schedule fields and recomputes next_run_at
func (s *Store) UpdateSchedule(ctx context.Context, workspaceID, id uuid.UUID, name, cronExpr, timezone string, inputParams []byte) error {
	// Validate and compute next_run_at
	nextRun, err := computeNextRun(cronExpr, timezone, time.Now())
	if err != nil {
		return fmt.Errorf("invalid cron expression: %w", err)
	}

	tag, err := s.pool.Exec(ctx, `
		UPDATE agent_schedules
		SET name = $3, cron_expr = $4, timezone = $5, next_run_at = $6, input_params = $7, updated_at = NOW()
		WHERE id = $1 AND workspace_id = $2
	`, id, workspaceID, name, cronExpr, timezone, nextRun, inputParams)

	if err != nil {
		return fmt.Errorf("update schedule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}

// DeleteSchedule deletes a schedule
func (s *Store) DeleteSchedule(ctx context.Context, workspaceID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM agent_schedules WHERE id = $1 AND workspace_id = $2
	`, id, workspaceID)

	if err != nil {
		return fmt.Errorf("delete schedule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}

// EnableSchedule enables a schedule and recomputes next_run_at from now
func (s *Store) EnableSchedule(ctx context.Context, workspaceID, id uuid.UUID) error {
	// Fetch schedule to get cron_expr and timezone
	sched, err := s.GetSchedule(ctx, workspaceID, id)
	if err != nil {
		return fmt.Errorf("fetch schedule: %w", err)
	}
	if sched == nil {
		return ErrNotFound
	}

	// Compute next_run_at from now
	nextRun, err := computeNextRun(sched.CronExpr, sched.Timezone, time.Now())
	if err != nil {
		return fmt.Errorf("compute next run: %w", err)
	}

	tag, err := s.pool.Exec(ctx, `
		UPDATE agent_schedules
		SET enabled = true, next_run_at = $3, updated_at = NOW()
		WHERE id = $1 AND workspace_id = $2
	`, id, workspaceID, nextRun)

	if err != nil {
		return fmt.Errorf("enable schedule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}

// DisableSchedule disables a schedule and clears next_run_at
func (s *Store) DisableSchedule(ctx context.Context, workspaceID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE agent_schedules
		SET enabled = false, next_run_at = NULL, updated_at = NOW()
		WHERE id = $1 AND workspace_id = $2
	`, id, workspaceID)

	if err != nil {
		return fmt.Errorf("disable schedule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}

// GetDueSchedules returns all enabled schedules where next_run_at <= NOW()
func (s *Store) GetDueSchedules(ctx context.Context) ([]*models.AgentSchedule, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, workspace_id, install_id, name, cron_expr, timezone, enabled, next_run_at, last_run_at, last_run_id, input_params, created_by, created_at, updated_at
		FROM agent_schedules
		WHERE enabled = true AND next_run_at <= NOW()
		ORDER BY next_run_at ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("get due schedules: %w", err)
	}
	defer rows.Close()

	var schedules []*models.AgentSchedule
	for rows.Next() {
		var sched models.AgentSchedule
		err := rows.Scan(
			&sched.ID, &sched.WorkspaceID, &sched.InstallID, &sched.Name, &sched.CronExpr, &sched.Timezone,
			&sched.Enabled, &sched.NextRunAt, &sched.LastRunAt, &sched.LastRunID, &sched.InputParams,
			&sched.CreatedBy, &sched.CreatedAt, &sched.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan schedule: %w", err)
		}
		schedules = append(schedules, &sched)
	}

	return schedules, rows.Err()
}

// ClaimAndCreateRun atomically claims a schedule and creates a run in a single transaction
func (s *Store) ClaimAndCreateRun(ctx context.Context, schedule *models.AgentSchedule) (*models.AgentRun, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// Compute next run time
	nextRun, err := computeNextRun(schedule.CronExpr, schedule.Timezone, time.Now())
	if err != nil {
		return nil, fmt.Errorf("compute next run: %w", err)
	}

	// Claim the schedule atomically
	var claimedID uuid.UUID
	err = tx.QueryRow(ctx, `
		UPDATE agent_schedules
		SET next_run_at = $2, last_run_at = NOW()
		WHERE id = $1 AND next_run_at <= NOW()
		RETURNING id
	`, schedule.ID, nextRun).Scan(&claimedID)

	if err == pgx.ErrNoRows {
		// Another instance already claimed this schedule
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim schedule: %w", err)
	}

	// Initialize event history for the run
	eventHistory, err := json.Marshal([]models.RunEventEntry{
		{
			Status:    "pending",
			Timestamp: time.Now().UTC(),
			Detail:    "Run created by scheduler",
		},
	})
	if err != nil {
		return nil, fmt.Errorf("marshal initial event history: %w", err)
	}

	// Create the run
	run := &models.AgentRun{
		WorkspaceID:        schedule.WorkspaceID,
		InstallID:          &schedule.InstallID,
		Status:             "pending",
		TriggerType:        "schedule",
		TriggerRef:         &schedule.ID,
		BillingWorkspaceID: schedule.WorkspaceID,
	}

	err = tx.QueryRow(ctx, `
		INSERT INTO agent_runs (workspace_id, install_id, status, trigger_type, trigger_ref, billing_workspace_id, event_history)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, created_at
	`, run.WorkspaceID, run.InstallID, run.Status, run.TriggerType, run.TriggerRef, run.BillingWorkspaceID, eventHistory).
		Scan(&run.ID, &run.CreatedAt)

	if err != nil {
		return nil, fmt.Errorf("insert run: %w", err)
	}

	run.EventHistory = eventHistory

	// Update last_run_id on schedule
	_, err = tx.Exec(ctx, `
		UPDATE agent_schedules
		SET last_run_id = $2, updated_at = NOW()
		WHERE id = $1
	`, schedule.ID, run.ID)
	if err != nil {
		return nil, fmt.Errorf("update last_run_id: %w", err)
	}

	// Commit transaction
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit transaction: %w", err)
	}

	return run, nil
}

// computeNextRun calculates the next run time for a cron expression
func computeNextRun(cronExpr, timezone string, from time.Time) (time.Time, error) {
	// Load timezone
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid timezone %s: %w", timezone, err)
	}

	// Parse cron expression (standard 5-field format)
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	schedule, err := parser.Parse(cronExpr)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse cron expression %s: %w", cronExpr, err)
	}

	// Compute next run in the specified timezone
	fromInTZ := from.In(loc)
	nextRun := schedule.Next(fromInTZ)

	return nextRun.UTC(), nil
}
