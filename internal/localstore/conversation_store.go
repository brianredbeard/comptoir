package localstore

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/models"
)

// ConversationStore implements conversation storage using SQLite
type ConversationStore struct {
	db *sql.DB
}

// NewConversationStore creates a SQLite-backed conversation store
func NewConversationStore(db *sql.DB) *ConversationStore {
	return &ConversationStore{db: db}
}

// Create inserts a new conversation
func (s *ConversationStore) Create(ctx context.Context, conv *models.Conversation) error {
	conv.ID = uuid.New()

	var workspaceID sql.NullString
	if conv.WorkspaceID != nil {
		workspaceID = sql.NullString{String: conv.WorkspaceID.String(), Valid: true}
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO conversations (id, owner_id, workspace_id, title, model_id, system_prompt, metadata, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, datetime('now'), datetime('now'))
	`, conv.ID, conv.OwnerID, workspaceID, conv.Title, conv.ModelID, conv.SystemPrompt, conv.Metadata)

	if err != nil {
		return fmt.Errorf("insert conversation: %w", err)
	}

	return nil
}

// GetByID retrieves a conversation by ID
func (s *ConversationStore) GetByID(ctx context.Context, id uuid.UUID) (*models.Conversation, error) {
	conv := &models.Conversation{}
	var workspaceID, metadata sql.NullString

	err := s.db.QueryRowContext(ctx, `
		SELECT id, owner_id, workspace_id, title, model_id, system_prompt, metadata, created_at, updated_at
		FROM conversations WHERE id = ?
	`, id).Scan(&conv.ID, &conv.OwnerID, &workspaceID, &conv.Title, &conv.ModelID, &conv.SystemPrompt, &metadata, &conv.CreatedAt, &conv.UpdatedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get conversation: %w", err)
	}

	if workspaceID.Valid {
		wsID, _ := uuid.Parse(workspaceID.String)
		conv.WorkspaceID = &wsID
	}

	if metadata.Valid && metadata.String != "" {
		conv.Metadata = []byte(metadata.String)
	}

	return conv, nil
}

// List retrieves conversations for a user
func (s *ConversationStore) List(ctx context.Context, ownerID uuid.UUID, cursor *uuid.UUID, limit int) ([]*models.Conversation, error) {
	query := `
		SELECT id, owner_id, workspace_id, title, model_id, system_prompt, metadata, created_at, updated_at
		FROM conversations
		WHERE owner_id = ?
		ORDER BY created_at DESC
		LIMIT ?
	`

	rows, err := s.db.QueryContext(ctx, query, ownerID, limit)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	defer rows.Close()

	var convs []*models.Conversation
	for rows.Next() {
		conv := &models.Conversation{}
		var workspaceID, metadata sql.NullString

		err := rows.Scan(&conv.ID, &conv.OwnerID, &workspaceID, &conv.Title, &conv.ModelID, &conv.SystemPrompt, &metadata, &conv.CreatedAt, &conv.UpdatedAt)
		if err != nil {
			return nil, err
		}

		if workspaceID.Valid {
			wsID, _ := uuid.Parse(workspaceID.String)
			conv.WorkspaceID = &wsID
		}

		if metadata.Valid && metadata.String != "" {
			conv.Metadata = []byte(metadata.String)
		}

		convs = append(convs, conv)
	}

	return convs, rows.Err()
}

// GetByIDs retrieves multiple conversations by IDs
func (s *ConversationStore) GetByIDs(ctx context.Context, ids []uuid.UUID) ([]*models.Conversation, error) {
	if len(ids) == 0 {
		return []*models.Conversation{}, nil
	}

	// Build placeholders for IN clause
	placeholders := "?"
	for i := 1; i < len(ids); i++ {
		placeholders += ",?"
	}

	args := make([]interface{}, len(ids))
	for i, id := range ids {
		args[i] = id
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, owner_id, workspace_id, title, model_id, system_prompt, metadata, created_at, updated_at
		FROM conversations
		WHERE id IN (`+placeholders+`)
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("get conversations by IDs: %w", err)
	}
	defer rows.Close()

	var convs []*models.Conversation
	for rows.Next() {
		conv := &models.Conversation{}
		var workspaceID, metadata sql.NullString

		err := rows.Scan(&conv.ID, &conv.OwnerID, &workspaceID, &conv.Title, &conv.ModelID, &conv.SystemPrompt, &metadata, &conv.CreatedAt, &conv.UpdatedAt)
		if err != nil {
			return nil, err
		}

		if workspaceID.Valid {
			wsID, _ := uuid.Parse(workspaceID.String)
			conv.WorkspaceID = &wsID
		}

		if metadata.Valid && metadata.String != "" {
			conv.Metadata = []byte(metadata.String)
		}

		convs = append(convs, conv)
	}

	return convs, rows.Err()
}

// UpdateTitle updates a conversation's title
func (s *ConversationStore) UpdateTitle(ctx context.Context, id uuid.UUID, title string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE conversations SET title = ?, updated_at = datetime('now') WHERE id = ?
	`, title, id)
	return err
}

// UpdateModelID updates a conversation's model
func (s *ConversationStore) UpdateModelID(ctx context.Context, id uuid.UUID, modelID string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE conversations SET model_id = ?, updated_at = datetime('now') WHERE id = ?
	`, modelID, id)
	return err
}

// SetWorkspace sets or clears the workspace for a conversation
func (s *ConversationStore) SetWorkspace(ctx context.Context, convID uuid.UUID, workspaceID *uuid.UUID) error {
	var wsID sql.NullString
	if workspaceID != nil {
		wsID = sql.NullString{String: workspaceID.String(), Valid: true}
	}

	_, err := s.db.ExecContext(ctx, `
		UPDATE conversations SET workspace_id = ?, updated_at = datetime('now') WHERE id = ?
	`, wsID, convID)
	return err
}

// DeleteByID deletes a conversation
func (s *ConversationStore) DeleteByID(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM conversations WHERE id = ?`, id)
	return err
}

// Fork creates a copy of a conversation with optional message cutoff
func (s *ConversationStore) Fork(ctx context.Context, sourceID uuid.UUID, newOwnerID uuid.UUID, fromMessageID *uuid.UUID) (*models.Conversation, int, error) {
	// Get source conversation
	source, err := s.GetByID(ctx, sourceID)
	if err != nil || source == nil {
		return nil, 0, fmt.Errorf("source conversation not found")
	}

	// Create new conversation
	forked := &models.Conversation{
		OwnerID:      newOwnerID,
		WorkspaceID:  source.WorkspaceID,
		Title:        source.Title + " (copy)",
		ModelID:      source.ModelID,
		SystemPrompt: source.SystemPrompt,
	}

	if err := s.Create(ctx, forked); err != nil {
		return nil, 0, err
	}

	// Copy messages (simplified - full implementation would handle fromMessageID)
	messageCount := 0

	return forked, messageCount, nil
}
