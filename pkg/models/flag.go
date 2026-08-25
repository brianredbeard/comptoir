package models

import (
	"time"

	"github.com/google/uuid"
)

// MessageFlag represents a moderation flag on a message
type MessageFlag struct {
	ID           uuid.UUID  `json:"id" db:"id"`
	MessageID    uuid.UUID  `json:"message_id" db:"message_id"`
	ReporterID   uuid.UUID  `json:"reporter_id" db:"reporter_id"`
	Reason       *string    `json:"reason,omitempty" db:"reason"`
	Status       string     `json:"status" db:"status"` // 'pending', 'dismissed', 'acknowledged', 'escalated'
	ResolvedBy   *uuid.UUID `json:"resolved_by,omitempty" db:"resolved_by"`
	ResolvedNote *string    `json:"resolved_note,omitempty" db:"resolved_note"`
	CreatedAt    time.Time  `json:"created_at" db:"created_at"`
	ResolvedAt   *time.Time `json:"resolved_at,omitempty" db:"resolved_at"`
}

// FlagWithContext includes message and user context for admin display
type FlagWithContext struct {
	MessageFlag
	MessageContent    string `json:"message_content" db:"message_content"`
	ConversationID    string `json:"conversation_id" db:"conversation_id"`
	ConversationTitle string `json:"conversation_title" db:"conversation_title"`
	ReporterEmail     string `json:"reporter_email" db:"reporter_email"`
	ModelID           string `json:"model_id" db:"model_id"`
}
