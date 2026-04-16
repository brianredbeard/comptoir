package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Conversation represents a chat conversation
type Conversation struct {
	ID           uuid.UUID        `json:"id" db:"id"`
	WorkspaceID  *uuid.UUID       `json:"workspace_id,omitempty" db:"workspace_id"`
	OwnerID      uuid.UUID        `json:"owner_id" db:"owner_id"`
	Title        string           `json:"title" db:"title"`
	ModelID      string           `json:"model_id" db:"model_id"`
	SystemPrompt string           `json:"system_prompt,omitempty" db:"system_prompt"`
	Metadata     json.RawMessage  `json:"metadata,omitempty" db:"metadata"`
	CreatedAt    time.Time        `json:"created_at" db:"created_at"`
	UpdatedAt    time.Time        `json:"updated_at" db:"updated_at"`
}
