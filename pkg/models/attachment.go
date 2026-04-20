package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Attachment represents a file uploaded during chat and linked to a message
type Attachment struct {
	ID               uuid.UUID       `json:"id" db:"id"`
	MessageID        *uuid.UUID      `json:"message_id,omitempty" db:"message_id"`
	ConversationID   uuid.UUID       `json:"conversation_id" db:"conversation_id"`
	Filename         string          `json:"filename" db:"filename"`
	MimeType         string          `json:"mime_type" db:"mime_type"`
	SizeBytes        int64           `json:"size_bytes" db:"size_bytes"`
	StoragePath      string          `json:"storage_path" db:"storage_path"`
	Category         string          `json:"category" db:"category"`
	ExtractedContent *string         `json:"extracted_content,omitempty" db:"extracted_content"`
	Metadata         json.RawMessage `json:"metadata,omitempty" db:"metadata"`
	Mode             string          `json:"mode" db:"mode"`
	UploadedBy       *uuid.UUID      `json:"uploaded_by,omitempty" db:"uploaded_by"`
	CreatedAt        time.Time       `json:"created_at" db:"created_at"`
}
