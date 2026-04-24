package prompts

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/pkg/models"
)

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) Create(ctx context.Context, pt *models.PromptTemplate) error {
	return s.pool.QueryRow(ctx, `
		INSERT INTO prompt_templates (workspace_id, name, command, content, version, variables, is_enabled, tags, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id, created_at
	`, pt.WorkspaceID, pt.Name, pt.Command, pt.Content, pt.Version, pt.Variables, pt.IsEnabled, pt.Tags, pt.CreatedBy).Scan(&pt.ID, &pt.CreatedAt)
}

func (s *Store) GetByID(ctx context.Context, id uuid.UUID) (*models.PromptTemplate, error) {
	pt := &models.PromptTemplate{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, workspace_id, name, command, content, version, variables, is_enabled, tags, created_by, created_at
		FROM prompt_templates WHERE id = $1
	`, id).Scan(&pt.ID, &pt.WorkspaceID, &pt.Name, &pt.Command, &pt.Content, &pt.Version, &pt.Variables, &pt.IsEnabled, &pt.Tags, &pt.CreatedBy, &pt.CreatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get prompt: %w", err)
	}
	return pt, nil
}

func (s *Store) List(ctx context.Context, workspaceID *uuid.UUID) ([]*models.PromptTemplate, error) {
	var rows pgx.Rows
	var err error
	if workspaceID != nil {
		rows, err = s.pool.Query(ctx, `
			SELECT id, workspace_id, name, command, content, version, variables, is_enabled, tags, created_by, created_at
			FROM prompt_templates WHERE workspace_id = $1 ORDER BY name, version DESC
		`, *workspaceID)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT id, workspace_id, name, command, content, version, variables, is_enabled, tags, created_by, created_at
			FROM prompt_templates WHERE workspace_id IS NULL ORDER BY name, version DESC
		`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var pts []*models.PromptTemplate
	for rows.Next() {
		pt := &models.PromptTemplate{}
		if err := rows.Scan(&pt.ID, &pt.WorkspaceID, &pt.Name, &pt.Command, &pt.Content, &pt.Version, &pt.Variables, &pt.IsEnabled, &pt.Tags, &pt.CreatedBy, &pt.CreatedAt); err != nil {
			return nil, err
		}
		pts = append(pts, pt)
	}
	return pts, rows.Err()
}

func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM prompt_templates WHERE id = $1`, id)
	return err
}

func (s *Store) Update(ctx context.Context, id uuid.UUID, pt *models.PromptTemplate) error {
	// Begin transaction
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// Get existing template
	var existing models.PromptTemplate
	err = tx.QueryRow(ctx, `
		SELECT id, workspace_id, name, command, content, version, variables, is_enabled, tags, created_by, created_at
		FROM prompt_templates WHERE id = $1 FOR UPDATE
	`, id).Scan(&existing.ID, &existing.WorkspaceID, &existing.Name, &existing.Command, &existing.Content,
		&existing.Version, &existing.Variables, &existing.IsEnabled, &existing.Tags, &existing.CreatedBy, &existing.CreatedAt)
	if err == pgx.ErrNoRows {
		return fmt.Errorf("template not found")
	}
	if err != nil {
		return fmt.Errorf("get existing template: %w", err)
	}

	// Get max version for this template name
	var maxVersion int
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(version), 0) FROM prompt_templates
		WHERE name = $1 AND (workspace_id = $2 OR (workspace_id IS NULL AND $2 IS NULL))
	`, existing.Name, existing.WorkspaceID).Scan(&maxVersion)
	if err != nil {
		return fmt.Errorf("get max version: %w", err)
	}

	// Insert new version (versioning is append-only)
	newVersion := maxVersion + 1
	err = tx.QueryRow(ctx, `
		INSERT INTO prompt_templates (workspace_id, name, command, content, version, variables, is_enabled, tags, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id, created_at
	`, existing.WorkspaceID, existing.Name, pt.Command, pt.Content, newVersion, pt.Variables, pt.IsEnabled, pt.Tags, existing.CreatedBy).Scan(&pt.ID, &pt.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert new version: %w", err)
	}

	pt.Version = newVersion
	pt.WorkspaceID = existing.WorkspaceID
	pt.Name = existing.Name
	pt.CreatedBy = existing.CreatedBy

	// Commit transaction
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}

func (s *Store) ListCommands(ctx context.Context, workspaceID *uuid.UUID) ([]*models.PromptTemplate, error) {
	var rows pgx.Rows
	var err error

	if workspaceID != nil {
		rows, err = s.pool.Query(ctx, `
			SELECT DISTINCT ON (command) id, workspace_id, name, command, content, version, variables, is_enabled, tags, created_by, created_at
			FROM prompt_templates
			WHERE command IS NOT NULL AND is_enabled = true AND workspace_id = $1
			ORDER BY command, version DESC
		`, *workspaceID)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT DISTINCT ON (command) id, workspace_id, name, command, content, version, variables, is_enabled, tags, created_by, created_at
			FROM prompt_templates
			WHERE command IS NOT NULL AND is_enabled = true
			ORDER BY command, version DESC
		`)
	}

	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var pts []*models.PromptTemplate
	for rows.Next() {
		pt := &models.PromptTemplate{}
		if err := rows.Scan(&pt.ID, &pt.WorkspaceID, &pt.Name, &pt.Command, &pt.Content, &pt.Version, &pt.Variables, &pt.IsEnabled, &pt.Tags, &pt.CreatedBy, &pt.CreatedAt); err != nil {
			return nil, err
		}
		pts = append(pts, pt)
	}
	return pts, rows.Err()
}
