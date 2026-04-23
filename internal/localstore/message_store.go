package localstore

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/chat"
	"github.com/redhat/chatplatform/pkg/models"
)

// MessageStore implements message storage using SQLite
type MessageStore struct {
	db *sql.DB
}

// NewMessageStore creates a SQLite-backed message store
func NewMessageStore(db *sql.DB) *MessageStore {
	return &MessageStore{db: db}
}

// Create inserts a new message
func (s *MessageStore) Create(ctx context.Context, msg *models.Message) error {
	msg.ID = uuid.New()

	var parentID, tokenCount sql.NullString
	if msg.ParentID != nil {
		parentID = sql.NullString{String: msg.ParentID.String(), Valid: true}
	}
	if msg.TokenCount != nil {
		tokenCount = sql.NullString{String: fmt.Sprintf("%d", *msg.TokenCount), Valid: true}
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO messages (id, conversation_id, parent_id, role, content, model_id, token_count, tool_calls, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, datetime('now'))
	`, msg.ID, msg.ConversationID, parentID, msg.Role, msg.Content, msg.ModelID, tokenCount, msg.ToolCalls)

	if err != nil {
		return fmt.Errorf("insert message: %w", err)
	}

	return nil
}

// ListByConversation retrieves messages for a conversation (matches MessageStoreInterface)
func (s *MessageStore) ListByConversation(ctx context.Context, conversationID uuid.UUID, cursor *uuid.UUID, limit int) ([]*models.Message, error) {
	query := `
		SELECT id, conversation_id, parent_id, role, content, model_id, token_count, tool_calls, created_at, deleted_at
		FROM messages
		WHERE conversation_id = ? AND deleted_at IS NULL
		ORDER BY created_at ASC
		LIMIT ?
	`

	rows, err := s.db.QueryContext(ctx, query, conversationID, limit)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	defer rows.Close()

	var messages []*models.Message
	for rows.Next() {
		msg := &models.Message{}
		var parentID, tokenCount, toolCalls sql.NullString
		var deletedAt sql.NullTime

		err := rows.Scan(&msg.ID, &msg.ConversationID, &parentID, &msg.Role, &msg.Content, &msg.ModelID, &tokenCount, &toolCalls, &msg.CreatedAt, &deletedAt)
		if err != nil {
			return nil, err
		}

		if parentID.Valid {
			pid, _ := uuid.Parse(parentID.String)
			msg.ParentID = &pid
		}

		if tokenCount.Valid {
			var tc int
			fmt.Sscanf(tokenCount.String, "%d", &tc)
			msg.TokenCount = &tc
		}

		if toolCalls.Valid && toolCalls.String != "" {
			msg.ToolCalls = []byte(toolCalls.String)
		}

		if deletedAt.Valid {
			msg.DeletedAt = &deletedAt.Time
		}

		messages = append(messages, msg)
	}

	return messages, rows.Err()
}

// GetByID retrieves a message by ID
func (s *MessageStore) GetByID(ctx context.Context, id uuid.UUID) (*models.Message, error) {
	msg := &models.Message{}
	var parentID, tokenCount, toolCalls sql.NullString
	var deletedAt sql.NullTime

	err := s.db.QueryRowContext(ctx, `
		SELECT id, conversation_id, parent_id, role, content, model_id, token_count, tool_calls, created_at, deleted_at
		FROM messages WHERE id = ?
	`, id).Scan(&msg.ID, &msg.ConversationID, &parentID, &msg.Role, &msg.Content, &msg.ModelID, &tokenCount, &toolCalls, &msg.CreatedAt, &deletedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get message: %w", err)
	}

	if parentID.Valid {
		pid, _ := uuid.Parse(parentID.String)
		msg.ParentID = &pid
	}

	if tokenCount.Valid {
		var tc int
		fmt.Sscanf(tokenCount.String, "%d", &tc)
		msg.TokenCount = &tc
	}

	if toolCalls.Valid && toolCalls.String != "" {
		msg.ToolCalls = []byte(toolCalls.String)
	}

	if deletedAt.Valid {
		msg.DeletedAt = &deletedAt.Time
	}

	return msg, nil
}

// SoftDelete soft-deletes a message
func (s *MessageStore) SoftDelete(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE messages SET deleted_at = datetime('now') WHERE id = ?
	`, id)
	return err
}

// BelongsToConversation checks if a message belongs to a conversation
func (s *MessageStore) BelongsToConversation(ctx context.Context, messageID, conversationID uuid.UUID) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM messages WHERE id = ? AND conversation_id = ?
	`, messageID, conversationID).Scan(&count)
	return count > 0, err
}

// GetConversationUsage returns approximate token count for a conversation
func (s *MessageStore) GetConversationUsage(ctx context.Context, conversationID uuid.UUID) (int, error) {
	var total sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(token_count), 0) FROM messages
		WHERE conversation_id = ? AND deleted_at IS NULL
	`, conversationID).Scan(&total)
	if err != nil {
		return 0, err
	}
	return int(total.Int64), nil
}

// ListDeletedMessages returns soft-deleted messages (satisfies chat.MessageStoreInterface)
func (s *MessageStore) ListDeletedMessages(ctx context.Context, limit, offset int) ([]chat.DeletedMessageResult, int, error) {
	// LOCAL mode has no admin console — return empty
	return []chat.DeletedMessageResult{}, 0, nil
}
