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
	pool AttachmentPoolInterface // interface (not concrete pool) so tests can inject a mock
}

// NewStore creates a new conversation store
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// UpdateModelID changes the model for a conversation
func (s *Store) UpdateModelID(ctx context.Context, id uuid.UUID, modelID string) error {
	_, err := s.pool.Exec(ctx, `UPDATE conversations SET model_id = $2 WHERE id = $1`, id, modelID)
	return err
}

// UpdateTitle changes the title of a conversation
func (s *Store) UpdateTitle(ctx context.Context, id uuid.UUID, title string) error {
	_, err := s.pool.Exec(ctx, `UPDATE conversations SET title = $2, updated_at = NOW() WHERE id = $1`, id, title)
	return err
}

// Fork creates a new conversation with messages copied from an existing one
func (s *Store) Fork(ctx context.Context, sourceID uuid.UUID, newOwnerID uuid.UUID, fromMessageID *uuid.UUID) (*models.Conversation, int, error) {
	// Get source conversation
	source, err := s.GetByID(ctx, sourceID)
	if err != nil {
		return nil, 0, fmt.Errorf("get source conversation: %w", err)
	}

	// Create new conversation
	newConv := &models.Conversation{
		OwnerID:      newOwnerID,
		WorkspaceID:  source.WorkspaceID,
		Title:        source.Title + " (fork)",
		ModelID:      source.ModelID,
		SystemPrompt: source.SystemPrompt,
	}
	if err := s.Create(ctx, newConv); err != nil {
		return nil, 0, fmt.Errorf("create forked conversation: %w", err)
	}

	// Copy messages
	var messageCount int
	if fromMessageID != nil {
		// Copy messages up to and including the specified message
		tag, err := s.pool.Exec(ctx, `
			INSERT INTO messages (conversation_id, role, content, model_id, token_count)
			SELECT $1, role, content, model_id, token_count
			FROM messages
			WHERE conversation_id = $2 AND created_at <= (
				SELECT created_at FROM messages WHERE id = $3
			)
			ORDER BY created_at
		`, newConv.ID, sourceID, fromMessageID)
		if err != nil {
			return nil, 0, fmt.Errorf("copy messages: %w", err)
		}
		messageCount = int(tag.RowsAffected())
	} else {
		// Copy all messages
		tag, err := s.pool.Exec(ctx, `
			INSERT INTO messages (conversation_id, role, content, model_id, token_count)
			SELECT $1, role, content, model_id, token_count
			FROM messages
			WHERE conversation_id = $2
			ORDER BY created_at
		`, newConv.ID, sourceID)
		if err != nil {
			return nil, 0, fmt.Errorf("copy messages: %w", err)
		}
		messageCount = int(tag.RowsAffected())
	}

	return newConv, messageCount, nil
}

// Create inserts a new conversation
func (s *Store) Create(ctx context.Context, conv *models.Conversation) error {
	return s.pool.QueryRow(ctx, `
		INSERT INTO conversations (workspace_id, owner_id, title, model_id, system_prompt, metadata)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at, updated_at
	`, conv.WorkspaceID, conv.OwnerID, conv.Title, conv.ModelID, conv.SystemPrompt, conv.Metadata,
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
