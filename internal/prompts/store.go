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
		INSERT INTO prompt_templates (workspace_id, name, content, version, tags, created_by)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id, created_at
	`, pt.WorkspaceID, pt.Name, pt.Content, pt.Version, pt.Tags, pt.CreatedBy).Scan(&pt.ID, &pt.CreatedAt)
}

func (s *Store) GetByID(ctx context.Context, id uuid.UUID) (*models.PromptTemplate, error) {
	pt := &models.PromptTemplate{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, workspace_id, name, content, version, tags, created_by, created_at
		FROM prompt_templates WHERE id = $1
	`, id).Scan(&pt.ID, &pt.WorkspaceID, &pt.Name, &pt.Content, &pt.Version, &pt.Tags, &pt.CreatedBy, &pt.CreatedAt)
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
			SELECT id, workspace_id, name, content, version, tags, created_by, created_at
			FROM prompt_templates WHERE workspace_id = $1 ORDER BY name, version DESC
		`, *workspaceID)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT id, workspace_id, name, content, version, tags, created_by, created_at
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
		if err := rows.Scan(&pt.ID, &pt.WorkspaceID, &pt.Name, &pt.Content, &pt.Version, &pt.Tags, &pt.CreatedBy, &pt.CreatedAt); err != nil {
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
