package localstore

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/models"
)

// WorkspaceStore implements workspace storage using SQLite
type WorkspaceStore struct {
	db *sql.DB
}

// NewWorkspaceStore creates a SQLite-backed workspace store
func NewWorkspaceStore(db *sql.DB) *WorkspaceStore {
	return &WorkspaceStore{db: db}
}

// Create inserts a new workspace
func (s *WorkspaceStore) Create(ctx context.Context, ws *models.Workspace) error {
	ws.ID = uuid.New()

	var costCenter sql.NullString
	if ws.CostCenter != nil {
		costCenter = sql.NullString{String: *ws.CostCenter, Valid: true}
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO workspaces (id, owner_id, name, description, cost_center, created_at)
		VALUES (?, ?, ?, ?, ?, datetime('now'))
	`, ws.ID, ws.OwnerID, ws.Name, ws.Description, costCenter)

	if err != nil {
		return fmt.Errorf("insert workspace: %w", err)
	}

	return nil
}

// GetByID retrieves a workspace by ID
func (s *WorkspaceStore) GetByID(ctx context.Context, id uuid.UUID) (*models.Workspace, error) {
	ws := &models.Workspace{}
	var costCenter sql.NullString

	err := s.db.QueryRowContext(ctx, `
		SELECT id, owner_id, name, description, cost_center, created_at
		FROM workspaces WHERE id = ?
	`, id).Scan(&ws.ID, &ws.OwnerID, &ws.Name, &ws.Description, &costCenter, &ws.CreatedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get workspace: %w", err)
	}

	if costCenter.Valid {
		ws.CostCenter = &costCenter.String
	}

	return ws, nil
}

// GetPersonalWorkspace retrieves a user's personal workspace
func (s *WorkspaceStore) GetPersonalWorkspace(ctx context.Context, ownerID uuid.UUID) (*models.Workspace, error) {
	ws := &models.Workspace{}
	var costCenter sql.NullString

	err := s.db.QueryRowContext(ctx, `
		SELECT id, owner_id, name, description, cost_center, created_at
		FROM workspaces WHERE owner_id = ? LIMIT 1
	`, ownerID).Scan(&ws.ID, &ws.OwnerID, &ws.Name, &ws.Description, &costCenter, &ws.CreatedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get personal workspace: %w", err)
	}

	if costCenter.Valid {
		ws.CostCenter = &costCenter.String
	}

	return ws, nil
}
