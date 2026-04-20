package models

import (
	"time"

	"github.com/google/uuid"
)

// MessageVote represents a user's vote on a message
type MessageVote struct {
	ID        uuid.UUID  `json:"id" db:"id"`
	MessageID uuid.UUID  `json:"message_id" db:"message_id"`
	UserID    uuid.UUID  `json:"user_id" db:"user_id"`
	Vote      string     `json:"vote" db:"vote"` // 'up' or 'down'
	Category  *string    `json:"category,omitempty" db:"category"`
	Feedback  *string    `json:"feedback,omitempty" db:"feedback"`
	CreatedAt time.Time  `json:"created_at" db:"created_at"`
}
