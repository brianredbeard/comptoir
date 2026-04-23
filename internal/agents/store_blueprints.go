package agents

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redhat/chatplatform/pkg/models"
)

func (s *Store) CreateBlueprint(ctx context.Context, bp *models.AgentBlueprint) error {
	return s.pool.QueryRow(ctx, `
		INSERT INTO agent_blueprints (workspace_id, slug, name, description, status, visibility, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, created_at, updated_at
	`, bp.WorkspaceID, bp.Slug, bp.Name, bp.Description, bp.Status, bp.Visibility, bp.CreatedBy).
		Scan(&bp.ID, &bp.CreatedAt, &bp.UpdatedAt)
}

func (s *Store) GetBlueprint(ctx context.Context, workspaceID, id uuid.UUID) (*models.AgentBlueprint, error) {
	bp := &models.AgentBlueprint{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, workspace_id, slug, name, description, status, visibility, current_version_id, created_by, created_at, updated_at
		FROM agent_blueprints
		WHERE id = $1 AND workspace_id = $2
	`, id, workspaceID).Scan(
		&bp.ID, &bp.WorkspaceID, &bp.Slug, &bp.Name, &bp.Description,
		&bp.Status, &bp.Visibility, &bp.CurrentVersionID, &bp.CreatedBy,
		&bp.CreatedAt, &bp.UpdatedAt,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get blueprint: %w", err)
	}
	return bp, nil
}

func (s *Store) GetBlueprintForInstall(ctx context.Context, blueprintID uuid.UUID) (*models.AgentBlueprint, error) {
	bp := &models.AgentBlueprint{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, workspace_id, slug, name, description, status, visibility, current_version_id, created_by, created_at, updated_at
		FROM agent_blueprints
		WHERE id = $1
	`, blueprintID).Scan(
		&bp.ID, &bp.WorkspaceID, &bp.Slug, &bp.Name, &bp.Description,
		&bp.Status, &bp.Visibility, &bp.CurrentVersionID, &bp.CreatedBy,
		&bp.CreatedAt, &bp.UpdatedAt,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get blueprint for install: %w", err)
	}
	return bp, nil
}

func (s *Store) ListBlueprintsByWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]*models.AgentBlueprint, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, workspace_id, slug, name, description, status, visibility, current_version_id, created_by, created_at, updated_at
		FROM agent_blueprints
		WHERE workspace_id = $1
		ORDER BY name
	`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list blueprints: %w", err)
	}
	defer rows.Close()

	var bps []*models.AgentBlueprint
	for rows.Next() {
		bp := &models.AgentBlueprint{}
		if err := rows.Scan(
			&bp.ID, &bp.WorkspaceID, &bp.Slug, &bp.Name, &bp.Description,
			&bp.Status, &bp.Visibility, &bp.CurrentVersionID, &bp.CreatedBy,
			&bp.CreatedAt, &bp.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan blueprint: %w", err)
		}
		bps = append(bps, bp)
	}
	return bps, rows.Err()
}

func (s *Store) UpdateBlueprint(ctx context.Context, workspaceID, id uuid.UUID, name, description, status, visibility string) error {
	result, err := s.pool.Exec(ctx, `
		UPDATE agent_blueprints
		SET name = $3, description = $4, status = $5, visibility = $6, updated_at = NOW()
		WHERE id = $1 AND workspace_id = $2
	`, id, workspaceID, name, description, status, visibility)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("blueprint not found or access denied")
	}
	return nil
}

func (s *Store) DeleteBlueprint(ctx context.Context, workspaceID, id uuid.UUID) error {
	result, err := s.pool.Exec(ctx, `
		DELETE FROM agent_blueprints
		WHERE id = $1 AND workspace_id = $2
	`, id, workspaceID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("blueprint not found or access denied")
	}
	return nil
}

func (s *Store) CreateVersion(ctx context.Context, workspaceID uuid.UUID, version *models.AgentBlueprintVersion) error {
	// Verify blueprint belongs to workspace
	bp, err := s.GetBlueprint(ctx, workspaceID, version.BlueprintID)
	if err != nil {
		return fmt.Errorf("verify blueprint ownership: %w", err)
	}
	if bp == nil {
		return fmt.Errorf("blueprint not found or access denied")
	}

	// Use transaction for atomic version create + blueprint update
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// Insert version
	err = tx.QueryRow(ctx, `
		INSERT INTO agent_blueprint_versions (blueprint_id, version, manifest, created_by)
		VALUES ($1, $2, $3, $4)
		RETURNING id, published_at, created_at
	`, version.BlueprintID, version.Version, version.Manifest, version.CreatedBy).
		Scan(&version.ID, &version.PublishedAt, &version.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert version: %w", err)
	}

	// Update blueprint's current_version_id and set status to published if draft
	_, err = tx.Exec(ctx, `
		UPDATE agent_blueprints
		SET current_version_id = $2,
		    status = CASE WHEN status = 'draft' THEN 'published' ELSE status END,
		    updated_at = NOW()
		WHERE id = $1
	`, version.BlueprintID, version.ID)
	if err != nil {
		return fmt.Errorf("update blueprint current version: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}

func (s *Store) GetVersionByID(ctx context.Context, id uuid.UUID) (*models.AgentBlueprintVersion, error) {
	v := &models.AgentBlueprintVersion{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, blueprint_id, version, manifest, published_at, created_by, created_at
		FROM agent_blueprint_versions
		WHERE id = $1
	`, id).Scan(&v.ID, &v.BlueprintID, &v.Version, &v.Manifest, &v.PublishedAt, &v.CreatedBy, &v.CreatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get version: %w", err)
	}
	return v, nil
}

func (s *Store) ListVersionsByBlueprint(ctx context.Context, workspaceID, blueprintID uuid.UUID) ([]*models.AgentBlueprintVersion, error) {
	// Verify blueprint belongs to workspace
	bp, err := s.GetBlueprint(ctx, workspaceID, blueprintID)
	if err != nil {
		return nil, fmt.Errorf("verify blueprint ownership: %w", err)
	}
	if bp == nil {
		return nil, fmt.Errorf("blueprint not found or access denied")
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, blueprint_id, version, manifest, published_at, created_by, created_at
		FROM agent_blueprint_versions
		WHERE blueprint_id = $1
		ORDER BY published_at DESC
	`, blueprintID)
	if err != nil {
		return nil, fmt.Errorf("list versions: %w", err)
	}
	defer rows.Close()

	var versions []*models.AgentBlueprintVersion
	for rows.Next() {
		v := &models.AgentBlueprintVersion{}
		if err := rows.Scan(&v.ID, &v.BlueprintID, &v.Version, &v.Manifest, &v.PublishedAt, &v.CreatedBy, &v.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan version: %w", err)
		}
		versions = append(versions, v)
	}
	return versions, rows.Err()
}

func (s *Store) GetLatestVersion(ctx context.Context, blueprintID uuid.UUID) (*models.AgentBlueprintVersion, error) {
	v := &models.AgentBlueprintVersion{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, blueprint_id, version, manifest, published_at, created_by, created_at
		FROM agent_blueprint_versions
		WHERE blueprint_id = $1
		ORDER BY published_at DESC
		LIMIT 1
	`, blueprintID).Scan(&v.ID, &v.BlueprintID, &v.Version, &v.Manifest, &v.PublishedAt, &v.CreatedBy, &v.CreatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get latest version: %w", err)
	}
	return v, nil
}
