package collab

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/pkg/models"
)

// CollabPool abstracts pgxpool for testing
type CollabPool interface {
	Exec(ctx context.Context, sql string, arguments ...interface{}) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...interface{}) pgx.Row
	Query(ctx context.Context, sql string, args ...interface{}) (pgx.Rows, error)
}

type Store struct {
	pool CollabPool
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
		SELECT id, name, description, owner_id, cost_center, created_at FROM workspaces WHERE id = $1
	`, id).Scan(&ws.ID, &ws.Name, &ws.Description, &ws.OwnerID, &ws.CostCenter, &ws.CreatedAt)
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
		SELECT id, name, description, owner_id, cost_center, created_at FROM workspaces WHERE id = ANY($1) ORDER BY name
	`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var wss []*models.Workspace
	for rows.Next() {
		ws := &models.Workspace{}
		if err := rows.Scan(&ws.ID, &ws.Name, &ws.Description, &ws.OwnerID, &ws.CostCenter, &ws.CreatedAt); err != nil {
			return nil, err
		}
		wss = append(wss, ws)
	}
	return wss, rows.Err()
}

func (s *Store) GetPersonalWorkspace(ctx context.Context, ownerID uuid.UUID) (*models.Workspace, error) {
	ws := &models.Workspace{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, description, owner_id, cost_center, created_at FROM workspaces WHERE owner_id = $1 ORDER BY created_at LIMIT 1
	`, ownerID).Scan(&ws.ID, &ws.Name, &ws.Description, &ws.OwnerID, &ws.CostCenter, &ws.CreatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ws, nil
}

// ListConversationIDs returns the conversations currently attached to a
// workspace. Used to revoke conversation#workspace tuples before deletion.
func (s *Store) ListConversationIDs(ctx context.Context, workspaceID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := s.pool.Query(ctx, `SELECT id FROM conversations WHERE workspace_id = $1`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list workspace conversations: %w", err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	// Move conversations to each owner's personal workspace (set workspace_id = NULL)
	_, err := s.pool.Exec(ctx, `UPDATE conversations SET workspace_id = NULL WHERE workspace_id = $1`, id)
	if err != nil {
		return fmt.Errorf("move conversations: %w", err)
	}
	// Delete the workspace
	_, err = s.pool.Exec(ctx, `DELETE FROM workspaces WHERE id = $1`, id)
	return err
}

func (s *Store) Update(ctx context.Context, id uuid.UUID, name, description string, costCenter *string) error {
	if costCenter != nil {
		_, err := s.pool.Exec(ctx, `
			UPDATE workspaces SET name=$2, description=$3, cost_center=$4, updated_at=NOW() WHERE id=$1
		`, id, name, description, *costCenter)
		return err
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE workspaces SET name=$2, description=$3, updated_at=NOW() WHERE id=$1
	`, id, name, description)
	return err
}
