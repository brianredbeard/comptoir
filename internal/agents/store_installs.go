package agents

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redhat/chatplatform/pkg/models"
)

func (s *Store) CreateInstall(ctx context.Context, install *models.AgentInstall) error {
	if install.BlueprintVersionID == nil || install.BlueprintID == nil {
		return fmt.Errorf("blueprint_id and blueprint_version_id are required")
	}

	// Validate install invariant:
	// 1. version.blueprint_id == blueprint.id
	// 2. blueprint.status == 'published'
	// 3. Same-workspace OR visibility != 'private'
	var valid bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM agent_blueprint_versions v
			JOIN agent_blueprints b ON v.blueprint_id = b.id
			WHERE v.id = $1
			  AND b.id = $2
			  AND b.status = 'published'
			  AND (b.workspace_id = $3 OR b.visibility != 'private')
		)
	`, *install.BlueprintVersionID, *install.BlueprintID, install.WorkspaceID).Scan(&valid)
	if err != nil {
		return fmt.Errorf("validate install invariant: %w", err)
	}
	if !valid {
		return fmt.Errorf("invalid install: blueprint not published, version mismatch, or visibility restricts cross-workspace install")
	}

	// Insert install
	return s.pool.QueryRow(ctx, `
		INSERT INTO agent_installs (workspace_id, blueprint_id, blueprint_version_id, display_name, status, update_channel, overrides, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, created_at, updated_at
	`, install.WorkspaceID, install.BlueprintID, install.BlueprintVersionID, install.DisplayName, install.Status, install.UpdateChannel, install.Overrides, install.CreatedBy).
		Scan(&install.ID, &install.CreatedAt, &install.UpdatedAt)
}

func (s *Store) GetInstall(ctx context.Context, workspaceID, id uuid.UUID) (*models.AgentInstall, error) {
	install := &models.AgentInstall{}
	err := s.pool.QueryRow(ctx, `
		SELECT ai.id, ai.workspace_id, ai.blueprint_id, ai.blueprint_version_id, ai.display_name, ai.status, ai.update_channel, ai.overrides, ai.created_by, ai.created_at, ai.updated_at,
		       b.name AS blueprint_name, v.version AS version_string
		FROM agent_installs ai
		LEFT JOIN agent_blueprints b ON ai.blueprint_id = b.id
		LEFT JOIN agent_blueprint_versions v ON ai.blueprint_version_id = v.id
		WHERE ai.id = $1 AND ai.workspace_id = $2
	`, id, workspaceID).Scan(
		&install.ID, &install.WorkspaceID, &install.BlueprintID, &install.BlueprintVersionID,
		&install.DisplayName, &install.Status, &install.UpdateChannel, &install.Overrides,
		&install.CreatedBy, &install.CreatedAt, &install.UpdatedAt,
		&install.BlueprintName, &install.VersionString,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get install: %w", err)
	}
	return install, nil
}

func (s *Store) ListInstallsByWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]*models.AgentInstall, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT ai.id, ai.workspace_id, ai.blueprint_id, ai.blueprint_version_id, ai.display_name, ai.status, ai.update_channel, ai.overrides, ai.created_by, ai.created_at, ai.updated_at,
		       b.name AS blueprint_name, v.version AS version_string
		FROM agent_installs ai
		LEFT JOIN agent_blueprints b ON ai.blueprint_id = b.id
		LEFT JOIN agent_blueprint_versions v ON ai.blueprint_version_id = v.id
		WHERE ai.workspace_id = $1 AND ai.blueprint_id IS NOT NULL
		ORDER BY ai.created_at DESC
	`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list installs: %w", err)
	}
	defer rows.Close()

	var installs []*models.AgentInstall
	for rows.Next() {
		install := &models.AgentInstall{}
		if err := rows.Scan(
			&install.ID, &install.WorkspaceID, &install.BlueprintID, &install.BlueprintVersionID,
			&install.DisplayName, &install.Status, &install.UpdateChannel, &install.Overrides,
			&install.CreatedBy, &install.CreatedAt, &install.UpdatedAt,
			&install.BlueprintName, &install.VersionString,
		); err != nil {
			return nil, fmt.Errorf("scan install: %w", err)
		}
		installs = append(installs, install)
	}
	return installs, rows.Err()
}

func (s *Store) UpdateInstall(ctx context.Context, workspaceID, id uuid.UUID, displayName, status, updateChannel string, overrides []byte) error {
	result, err := s.pool.Exec(ctx, `
		UPDATE agent_installs
		SET display_name = $3, status = $4, update_channel = $5, overrides = $6, updated_at = NOW()
		WHERE id = $1 AND workspace_id = $2
	`, id, workspaceID, displayName, status, updateChannel, overrides)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("install not found or access denied")
	}
	return nil
}

func (s *Store) UpdateInstallVersion(ctx context.Context, workspaceID, id, newVersionID uuid.UUID) error {
	// Re-validate install invariant with new version
	var valid bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM agent_installs ai
			JOIN agent_blueprint_versions v ON v.id = $3
			JOIN agent_blueprints b ON v.blueprint_id = b.id
			WHERE ai.id = $1
			  AND ai.workspace_id = $2
			  AND v.blueprint_id = ai.blueprint_id
			  AND b.status = 'published'
			  AND (b.workspace_id = $2 OR b.visibility != 'private')
		)
	`, id, workspaceID, newVersionID).Scan(&valid)
	if err != nil {
		return fmt.Errorf("validate version repin: %w", err)
	}
	if !valid {
		return fmt.Errorf("invalid repin: version mismatch, blueprint not published, or visibility restricts update")
	}

	// Update version
	result, err := s.pool.Exec(ctx, `
		UPDATE agent_installs
		SET blueprint_version_id = $3, updated_at = NOW()
		WHERE id = $1 AND workspace_id = $2
	`, id, workspaceID, newVersionID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("install not found or access denied")
	}
	return nil
}

func (s *Store) DeleteInstall(ctx context.Context, workspaceID, id uuid.UUID) error {
	result, err := s.pool.Exec(ctx, `
		DELETE FROM agent_installs
		WHERE id = $1 AND workspace_id = $2
	`, id, workspaceID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("install not found or access denied")
	}
	return nil
}
