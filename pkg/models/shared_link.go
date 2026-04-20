package models

import (
	"time"

	"github.com/google/uuid"
)

// SharedLink represents a shared conversation or message link
type SharedLink struct {
	ID             uuid.UUID  `json:"id" db:"id"`
	ConversationID uuid.UUID  `json:"conversation_id" db:"conversation_id"`
	MessageID      *uuid.UUID `json:"message_id,omitempty" db:"message_id"`
	CreatedBy      uuid.UUID  `json:"created_by" db:"created_by"`
	Token          string     `json:"token" db:"token"`
	Visibility     string     `json:"visibility" db:"visibility"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty" db:"expires_at"`
	CreatedAt      time.Time  `json:"created_at" db:"created_at"`
}
