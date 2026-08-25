package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Message represents a chat message
type Message struct {
	ID             uuid.UUID       `json:"id" db:"id"`
	ConversationID uuid.UUID       `json:"conversation_id" db:"conversation_id"`
	Role           string          `json:"role" db:"role"`
	Content        string          `json:"content" db:"content"`
	TokenCount     *int            `json:"token_count,omitempty" db:"token_count"`
	ModelID        string          `json:"model_id,omitempty" db:"model_id"`
	ToolCalls      json.RawMessage `json:"tool_calls,omitempty" db:"tool_calls"`
	ParentID       *uuid.UUID      `json:"parent_id,omitempty" db:"parent_id"`
	CreatedAt      time.Time       `json:"created_at" db:"created_at"`
	DeletedAt      *time.Time      `json:"deleted_at,omitempty" db:"deleted_at"`
	Attachments    []*Attachment   `json:"attachments,omitempty" db:"-"`
}
