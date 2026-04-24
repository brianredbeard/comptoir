package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redhat/chatplatform/pkg/models"
)

const maxEventHistoryEntries = 1000

var (
	// ErrNotFound indicates resource doesn't exist
	ErrNotFound = errors.New("not found")
	// ErrInvalidState indicates invalid state transition
	ErrInvalidState = errors.New("invalid state transition")
)

// ExecutionContext holds the full context needed to execute a run
type ExecutionContext struct {
	Install  *models.AgentInstall
	Version  *models.AgentBlueprintVersion
	Manifest *models.BlueprintManifest
}

// CreateRun creates a new agent run after validating install ownership
func (s *Store) CreateRun(ctx context.Context, run *models.AgentRun) error {
	if run.InstallID == nil {
		return fmt.Errorf("install_id is required")
	}

	// Validate install exists and belongs to workspace
	var exists bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM agent_installs WHERE id = $1 AND workspace_id = $2)
	`, *run.InstallID, run.WorkspaceID).Scan(&exists)
	if err != nil {
		return fmt.Errorf("validate install ownership: %w", err)
	}
	if !exists {
		return ErrNotFound
	}

	// Initialize event history with creation event
	eventHistory, err := json.Marshal([]models.RunEventEntry{
		{
			Status:    "pending",
			Timestamp: time.Now().UTC(),
			Detail:    "Run created",
		},
	})
	if err != nil {
		return fmt.Errorf("marshal initial event history: %w", err)
	}

	// Insert run
	err = s.pool.QueryRow(ctx, `
		INSERT INTO agent_runs (workspace_id, install_id, status, trigger_type, trigger_ref, initiated_by, billing_workspace_id, event_history)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, created_at
	`, run.WorkspaceID, run.InstallID, run.Status, run.TriggerType, run.TriggerRef, run.InitiatedBy, run.BillingWorkspaceID, eventHistory).
		Scan(&run.ID, &run.CreatedAt)

	if err != nil {
		return fmt.Errorf("insert run: %w", err)
	}

	run.EventHistory = eventHistory
	return nil
}

// GetRun retrieves a single run by workspace + ID
func (s *Store) GetRun(ctx context.Context, workspaceID, id uuid.UUID) (*models.AgentRun, error) {
	var run models.AgentRun
	err := s.pool.QueryRow(ctx, `
		SELECT id, workspace_id, install_id, status, trigger_type, trigger_ref, initiated_by,
		       started_at, completed_at, error_message, artifacts, event_history, billing_workspace_id, created_at
		FROM agent_runs
		WHERE workspace_id = $1 AND id = $2
	`, workspaceID, id).Scan(
		&run.ID, &run.WorkspaceID, &run.InstallID, &run.Status, &run.TriggerType, &run.TriggerRef,
		&run.InitiatedBy, &run.StartedAt, &run.CompletedAt, &run.ErrorMessage, &run.Artifacts,
		&run.EventHistory, &run.BillingWorkspaceID, &run.CreatedAt,
	)

	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get run: %w", err)
	}

	return &run, nil
}

// ListRunsByWorkspace lists runs for a workspace with optional filters
func (s *Store) ListRunsByWorkspace(ctx context.Context, workspaceID uuid.UUID, installID *uuid.UUID, status string) ([]*models.AgentRun, error) {
	query := `
		SELECT id, workspace_id, install_id, status, trigger_type, trigger_ref, initiated_by,
		       started_at, completed_at, error_message, artifacts, event_history, billing_workspace_id, created_at
		FROM agent_runs
		WHERE workspace_id = $1
	`
	args := []interface{}{workspaceID}
	argIdx := 2

	if installID != nil {
		query += fmt.Sprintf(" AND install_id = $%d", argIdx)
		args = append(args, *installID)
		argIdx++
	}

	if status != "" {
		query += fmt.Sprintf(" AND status = $%d", argIdx)
		args = append(args, status)
	}

	query += " ORDER BY created_at DESC"

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	defer rows.Close()

	var runs []*models.AgentRun
	for rows.Next() {
		var run models.AgentRun
		err := rows.Scan(
			&run.ID, &run.WorkspaceID, &run.InstallID, &run.Status, &run.TriggerType, &run.TriggerRef,
			&run.InitiatedBy, &run.StartedAt, &run.CompletedAt, &run.ErrorMessage, &run.Artifacts,
			&run.EventHistory, &run.BillingWorkspaceID, &run.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan run: %w", err)
		}
		runs = append(runs, &run)
	}

	return runs, rows.Err()
}

// StartRun transitions a run from pending to running
func (s *Store) StartRun(ctx context.Context, workspaceID, id uuid.UUID) error {
	return s.transitionRun(ctx, workspaceID, id, "running", "pending", func(updateSQL string) string {
		return updateSQL + ", started_at = NOW()"
	})
}

// CompleteRun transitions a run from running to completed
func (s *Store) CompleteRun(ctx context.Context, workspaceID, id uuid.UUID, artifacts json.RawMessage) error {
	event := models.RunEventEntry{
		Status:    "completed",
		Timestamp: time.Now().UTC(),
		Detail:    "Run completed successfully",
	}

	newHistory, err := s.appendEventWithTruncation(ctx, workspaceID, id, event)
	if err != nil {
		return fmt.Errorf("append event: %w", err)
	}

	tag, err := s.pool.Exec(ctx, `
		UPDATE agent_runs
		SET status = 'completed',
		    completed_at = NOW(),
		    artifacts = $3,
		    event_history = $4
		WHERE id = $1 AND workspace_id = $2 AND status = 'running'
	`, id, workspaceID, artifacts, newHistory)

	if err != nil {
		return fmt.Errorf("complete run: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrInvalidState
	}

	return nil
}

// FailRun transitions a run from running to failed
func (s *Store) FailRun(ctx context.Context, workspaceID, id uuid.UUID, errorMessage string) error {
	event := models.RunEventEntry{
		Status:    "failed",
		Timestamp: time.Now().UTC(),
		Detail:    errorMessage,
	}

	newHistory, err := s.appendEventWithTruncation(ctx, workspaceID, id, event)
	if err != nil {
		return fmt.Errorf("append event: %w", err)
	}

	tag, err := s.pool.Exec(ctx, `
		UPDATE agent_runs
		SET status = 'failed',
		    completed_at = NOW(),
		    error_message = $3,
		    event_history = $4
		WHERE id = $1 AND workspace_id = $2 AND status = 'running'
	`, id, workspaceID, errorMessage, newHistory)

	if err != nil {
		return fmt.Errorf("fail run: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrInvalidState
	}

	return nil
}

// CancelRun transitions a run from pending or running to cancelled
func (s *Store) CancelRun(ctx context.Context, workspaceID, id uuid.UUID) error {
	event := models.RunEventEntry{
		Status:    "cancelled",
		Timestamp: time.Now().UTC(),
		Detail:    "Run cancelled",
	}

	newHistory, err := s.appendEventWithTruncation(ctx, workspaceID, id, event)
	if err != nil {
		return fmt.Errorf("append event: %w", err)
	}

	tag, err := s.pool.Exec(ctx, `
		UPDATE agent_runs
		SET status = 'cancelled',
		    completed_at = NOW(),
		    event_history = $3
		WHERE id = $1 AND workspace_id = $2 AND status IN ('pending', 'running')
	`, id, workspaceID, newHistory)

	if err != nil {
		return fmt.Errorf("cancel run: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("run not found or invalid state transition (must be pending or running)")
	}

	return nil
}

// transitionRun is a helper for simple state transitions with event history append
func (s *Store) transitionRun(ctx context.Context, workspaceID, id uuid.UUID, newStatus, requiredStatus string, modifySQL func(string) string) error {
	event := models.RunEventEntry{
		Status:    newStatus,
		Timestamp: time.Now().UTC(),
	}

	newHistory, err := s.appendEventWithTruncation(ctx, workspaceID, id, event)
	if err != nil {
		return fmt.Errorf("append event: %w", err)
	}

	baseSQL := "UPDATE agent_runs SET status = '" + newStatus + "'"
	if modifySQL != nil {
		baseSQL = modifySQL(baseSQL)
	}
	baseSQL += ", event_history = $3 WHERE id = $1 AND workspace_id = $2 AND status = '" + requiredStatus + "'"

	tag, err := s.pool.Exec(ctx, baseSQL, id, workspaceID, newHistory)
	if err != nil {
		return fmt.Errorf("transition run to %s: %w", newStatus, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrInvalidState
	}

	return nil
}

// appendEventWithTruncation appends an event to the run's event history and truncates if > 1000
func (s *Store) appendEventWithTruncation(ctx context.Context, workspaceID, id uuid.UUID, event models.RunEventEntry) (json.RawMessage, error) {
	// Fetch current event history
	var currentHistory json.RawMessage
	err := s.pool.QueryRow(ctx, `
		SELECT event_history FROM agent_runs WHERE id = $1 AND workspace_id = $2
	`, id, workspaceID).Scan(&currentHistory)
	if err != nil {
		return nil, fmt.Errorf("fetch event history: %w", err)
	}

	// Unmarshal existing history
	var events []models.RunEventEntry
	if len(currentHistory) > 0 {
		if err := json.Unmarshal(currentHistory, &events); err != nil {
			return nil, fmt.Errorf("unmarshal event history: %w", err)
		}
	}

	// Append new event
	events = append(events, event)

	// Truncate oldest if exceeded max
	if len(events) > maxEventHistoryEntries {
		events = events[len(events)-maxEventHistoryEntries:]
	}

	// Marshal back to JSON
	newHistory, err := json.Marshal(events)
	if err != nil {
		return nil, fmt.Errorf("marshal event history: %w", err)
	}

	return newHistory, nil
}

// ClaimPendingRuns atomically claims up to limit pending runs and transitions them to running
func (s *Store) ClaimPendingRuns(ctx context.Context, limit int) ([]*models.AgentRun, error) {
	// CTE pattern: claim with FOR UPDATE SKIP LOCKED, then update in single query
	// Use to_jsonb to construct the event entry server-side
	rows, err := s.pool.Query(ctx, `
		WITH claimed AS (
			SELECT id
			FROM agent_runs
			WHERE status = 'pending'
			ORDER BY created_at ASC
			LIMIT $1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE agent_runs
		SET status = 'running',
		    started_at = NOW(),
		    event_history = event_history || to_jsonb(array[json_build_object('status', 'running', 'timestamp', to_char(NOW(), 'YYYY-MM-DD"T"HH24:MI:SS"Z"'))])
		WHERE id IN (SELECT id FROM claimed)
		RETURNING id, workspace_id, install_id, status, trigger_type, trigger_ref, initiated_by,
		          started_at, completed_at, error_message, artifacts, event_history, billing_workspace_id, created_at
	`, limit)

	if err != nil {
		return nil, fmt.Errorf("claim pending runs: %w", err)
	}
	defer rows.Close()

	var runs []*models.AgentRun
	for rows.Next() {
		var run models.AgentRun
		err := rows.Scan(
			&run.ID, &run.WorkspaceID, &run.InstallID, &run.Status, &run.TriggerType, &run.TriggerRef,
			&run.InitiatedBy, &run.StartedAt, &run.CompletedAt, &run.ErrorMessage, &run.Artifacts,
			&run.EventHistory, &run.BillingWorkspaceID, &run.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan claimed run: %w", err)
		}
		runs = append(runs, &run)
	}

	return runs, rows.Err()
}

// LoadExecutionContext loads the install, blueprint version, and parsed manifest for a run
func (s *Store) LoadExecutionContext(ctx context.Context, run *models.AgentRun) (*ExecutionContext, error) {
	if run.InstallID == nil {
		return nil, fmt.Errorf("install_id is nil — install was deleted after run creation")
	}

	// Load install + version in a single JOIN query
	var install models.AgentInstall
	var version models.AgentBlueprintVersion

	err := s.pool.QueryRow(ctx, `
		SELECT
			ai.id, ai.workspace_id, ai.blueprint_id, ai.blueprint_version_id,
			ai.display_name, ai.status, ai.update_channel, ai.overrides,
			ai.created_by, ai.created_at, ai.updated_at,
			v.id, v.blueprint_id, v.version, v.manifest, v.published_at, v.created_by, v.created_at
		FROM agent_installs ai
		JOIN agent_blueprint_versions v ON ai.blueprint_version_id = v.id
		WHERE ai.id = $1 AND ai.workspace_id = $2
	`, *run.InstallID, run.WorkspaceID).Scan(
		&install.ID, &install.WorkspaceID, &install.BlueprintID, &install.BlueprintVersionID,
		&install.DisplayName, &install.Status, &install.UpdateChannel, &install.Overrides,
		&install.CreatedBy, &install.CreatedAt, &install.UpdatedAt,
		&version.ID, &version.BlueprintID, &version.Version, &version.Manifest,
		&version.PublishedAt, &version.CreatedBy, &version.CreatedAt,
	)

	if err == pgx.ErrNoRows {
		return nil, fmt.Errorf("install not found (deleted after run creation)")
	}
	if err != nil {
		return nil, fmt.Errorf("load install and version: %w", err)
	}

	// Parse manifest
	var manifest models.BlueprintManifest
	if err := json.Unmarshal(version.Manifest, &manifest); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}

	return &ExecutionContext{
		Install:  &install,
		Version:  &version,
		Manifest: &manifest,
	}, nil
}

// FailOrphanedRuns fails runs that have been in running state longer than the threshold
func (s *Store) FailOrphanedRuns(ctx context.Context, olderThan time.Duration) (int, error) {
	result, err := s.pool.Exec(ctx, `
		UPDATE agent_runs
		SET status = 'failed',
		    completed_at = NOW(),
		    error_message = 'server restarted — run was orphaned',
		    event_history = event_history || to_jsonb(array[json_build_object('status', 'failed', 'timestamp', to_char(NOW(), 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), 'detail', 'server restarted — run was orphaned')])
		WHERE status = 'running'
		  AND started_at < NOW() - ($1 || ' seconds')::interval
	`, int(olderThan.Seconds()))

	if err != nil {
		return 0, fmt.Errorf("fail orphaned runs: %w", err)
	}

	return int(result.RowsAffected()), nil
}
