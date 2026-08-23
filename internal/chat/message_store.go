package chat

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/pkg/models"
)

// MessageStore handles message persistence
type MessageStore struct {
	pool AttachmentPoolInterface // interface (not concrete pool) so tests can inject a mock
}

// NewMessageStore creates a new message store
func NewMessageStore(pool *pgxpool.Pool) *MessageStore {
	return &MessageStore{pool: pool}
}

// Create inserts a new message
func (s *MessageStore) Create(ctx context.Context, msg *models.Message) error {
	return s.pool.QueryRow(ctx, `
		INSERT INTO messages (conversation_id, role, content, token_count, model_id, tool_calls, parent_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, created_at
	`, msg.ConversationID, msg.Role, msg.Content, msg.TokenCount, msg.ModelID, msg.ToolCalls, msg.ParentID,
	).Scan(&msg.ID, &msg.CreatedAt)
}

// ListByConversation retrieves messages for a conversation, ordered by creation time
func (s *MessageStore) ListByConversation(ctx context.Context, conversationID uuid.UUID, cursor *uuid.UUID, limit int) ([]*models.Message, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}

	query := `
		SELECT id, conversation_id, role, content, token_count, model_id, tool_calls, parent_id, created_at
		FROM messages
		WHERE conversation_id = $1 AND deleted_at IS NULL
		ORDER BY created_at ASC
		LIMIT $2
	`
	rows, err := s.pool.Query(ctx, query, conversationID, limit)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	defer rows.Close()

	var msgs []*models.Message
	for rows.Next() {
		msg := &models.Message{}
		if err := rows.Scan(
			&msg.ID, &msg.ConversationID, &msg.Role, &msg.Content,
			&msg.TokenCount, &msg.ModelID, &msg.ToolCalls, &msg.ParentID, &msg.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan message: %w", err)
		}
		msgs = append(msgs, msg)
	}

	return msgs, rows.Err()
}

// BelongsToConversation checks if a message belongs to a conversation
func (s *MessageStore) BelongsToConversation(ctx context.Context, messageID, conversationID uuid.UUID) (bool, error) {
	var msgConvID uuid.UUID
	err := s.pool.QueryRow(ctx, `SELECT conversation_id FROM messages WHERE id = $1`, messageID).Scan(&msgConvID)
	if err != nil {
		return false, err
	}
	return msgConvID == conversationID, nil
}

// SoftDelete marks a message as deleted
func (s *MessageStore) SoftDelete(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `UPDATE messages SET deleted_at = NOW() WHERE id = $1`, id)
	return err
}

// GetConversationUsage returns token usage for a conversation
func (s *MessageStore) GetConversationUsage(ctx context.Context, conversationID uuid.UUID) (int, error) {
	var totalTokens int
	err := s.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(token_count), 0) +
			COALESCE(SUM(CASE WHEN token_count IS NULL THEN LENGTH(content) / 4 ELSE 0 END), 0)
		FROM messages
		WHERE conversation_id = $1 AND deleted_at IS NULL
	`, conversationID).Scan(&totalTokens)
	return totalTokens, err
}

// ListDeletedMessages returns soft-deleted messages with conversation context for admin review
func (s *MessageStore) ListDeletedMessages(ctx context.Context, limit, offset int) ([]DeletedMessageResult, int, error) {
	var total int
	err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM messages WHERE deleted_at IS NOT NULL`).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("count deleted messages: %w", err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT m.id, m.conversation_id, COALESCE(c.title, ''), m.role, m.content, m.model_id, m.deleted_at, ''
		FROM messages m
		LEFT JOIN conversations c ON c.id = m.conversation_id
		WHERE m.deleted_at IS NOT NULL
		ORDER BY m.deleted_at DESC
		LIMIT $1 OFFSET $2
	`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list deleted messages: %w", err)
	}
	defer rows.Close()

	var results []DeletedMessageResult
	for rows.Next() {
		var r DeletedMessageResult
		var deletedAt interface{}
		if err := rows.Scan(&r.ID, &r.ConversationID, &r.ConversationTitle, &r.Role, &r.Content, &r.ModelID, &deletedAt, &r.UserEmail); err != nil {
			return nil, 0, fmt.Errorf("scan deleted message: %w", err)
		}
		if t, ok := deletedAt.(string); ok {
			r.DeletedAt = t
		}
		results = append(results, r)
	}
	return results, total, rows.Err()
}
