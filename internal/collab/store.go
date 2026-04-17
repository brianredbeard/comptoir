package collab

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

func (s *Store) Create(ctx context.Context, ws *models.Workspace) error {
	return s.pool.QueryRow(ctx, `
		INSERT INTO workspaces (name, description, owner_id)
		VALUES ($1, $2, $3) RETURNING id, created_at
	`, ws.Name, ws.Description, ws.OwnerID).Scan(&ws.ID, &ws.CreatedAt)
}

func (s *Store) GetByID(ctx context.Context, id uuid.UUID) (*models.Workspace, error) {
	ws := &models.Workspace{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, description, owner_id, created_at FROM workspaces WHERE id = $1
	`, id).Scan(&ws.ID, &ws.Name, &ws.Description, &ws.OwnerID, &ws.CreatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get workspace: %w", err)
	}
	return ws, nil
}

func (s *Store) GetByIDs(ctx context.Context, ids []uuid.UUID) ([]*models.Workspace, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, description, owner_id, created_at FROM workspaces WHERE id = ANY($1) ORDER BY name
	`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var wss []*models.Workspace
	for rows.Next() {
		ws := &models.Workspace{}
		if err := rows.Scan(&ws.ID, &ws.Name, &ws.Description, &ws.OwnerID, &ws.CreatedAt); err != nil {
			return nil, err
		}
		wss = append(wss, ws)
	}
	return wss, rows.Err()
}

func (s *Store) GetPersonalWorkspace(ctx context.Context, ownerID uuid.UUID) (*models.Workspace, error) {
	ws := &models.Workspace{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, description, owner_id, created_at FROM workspaces WHERE owner_id = $1 ORDER BY created_at LIMIT 1
	`, ownerID).Scan(&ws.ID, &ws.Name, &ws.Description, &ws.OwnerID, &ws.CreatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ws, nil
}

func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM workspaces WHERE id = $1`, id)
	return err
}
