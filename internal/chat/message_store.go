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
	pool *pgxpool.Pool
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
		WHERE conversation_id = $1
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
