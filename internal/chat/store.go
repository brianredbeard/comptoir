package chat

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/pkg/models"
)

// Store handles conversation persistence
type Store struct {
	pool *pgxpool.Pool
}

// NewStore creates a new conversation store
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Create inserts a new conversation
func (s *Store) Create(ctx context.Context, conv *models.Conversation) error {
	return s.pool.QueryRow(ctx, `
		INSERT INTO conversations (owner_id, title, model_id, system_prompt, metadata)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at, updated_at
	`, conv.OwnerID, conv.Title, conv.ModelID, conv.SystemPrompt, conv.Metadata,
	).Scan(&conv.ID, &conv.CreatedAt, &conv.UpdatedAt)
}

// GetByID retrieves a conversation by ID (no owner filter — ReBAC handles access control)
func (s *Store) GetByID(ctx context.Context, id uuid.UUID) (*models.Conversation, error) {
	conv := &models.Conversation{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, workspace_id, owner_id, title, model_id, system_prompt, metadata, created_at, updated_at
		FROM conversations
		WHERE id = $1
	`, id).Scan(
		&conv.ID, &conv.WorkspaceID, &conv.OwnerID, &conv.Title, &conv.ModelID,
		&conv.SystemPrompt, &conv.Metadata, &conv.CreatedAt, &conv.UpdatedAt,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get conversation: %w", err)
	}
	return conv, nil
}

// GetByIDs retrieves conversations by a list of IDs (for use after ReBAC LookupResources)
func (s *Store) GetByIDs(ctx context.Context, ids []uuid.UUID) ([]*models.Conversation, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, workspace_id, owner_id, title, model_id, system_prompt, metadata, created_at, updated_at
		FROM conversations
		WHERE id = ANY($1)
		ORDER BY updated_at DESC
	`, ids)
	if err != nil {
		return nil, fmt.Errorf("get conversations by IDs: %w", err)
	}
	defer rows.Close()

	var convs []*models.Conversation
	for rows.Next() {
		conv := &models.Conversation{}
		if err := rows.Scan(
			&conv.ID, &conv.WorkspaceID, &conv.OwnerID, &conv.Title, &conv.ModelID,
			&conv.SystemPrompt, &conv.Metadata, &conv.CreatedAt, &conv.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan conversation: %w", err)
		}
		convs = append(convs, conv)
	}

	return convs, rows.Err()
}

// List retrieves conversations for an owner with cursor-based pagination (Phase 1 fallback)
func (s *Store) List(ctx context.Context, ownerID uuid.UUID, cursor *uuid.UUID, limit int) ([]*models.Conversation, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, workspace_id, owner_id, title, model_id, system_prompt, metadata, created_at, updated_at
		FROM conversations
		WHERE owner_id = $1
		ORDER BY updated_at DESC
		LIMIT $2
	`, ownerID, limit)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	defer rows.Close()

	var convs []*models.Conversation
	for rows.Next() {
		conv := &models.Conversation{}
		if err := rows.Scan(
			&conv.ID, &conv.WorkspaceID, &conv.OwnerID, &conv.Title, &conv.ModelID,
			&conv.SystemPrompt, &conv.Metadata, &conv.CreatedAt, &conv.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan conversation: %w", err)
		}
		convs = append(convs, conv)
	}

	return convs, rows.Err()
}

// SetWorkspace moves a conversation to a workspace
func (s *Store) SetWorkspace(ctx context.Context, convID uuid.UUID, workspaceID *uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `UPDATE conversations SET workspace_id = $2, updated_at = NOW() WHERE id = $1`, convID, workspaceID)
	return err
}

// DeleteByID removes a conversation by ID (no owner filter — ReBAC handles access control)
func (s *Store) DeleteByID(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		DELETE FROM conversations WHERE id = $1
	`, id)
	if err != nil {
		return fmt.Errorf("delete conversation: %w", err)
	}
	return nil
}
