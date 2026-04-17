package models

import (
	"time"

	"github.com/google/uuid"
)

type PromptTemplate struct {
	ID          uuid.UUID  `json:"id" db:"id"`
	WorkspaceID *uuid.UUID `json:"workspace_id,omitempty" db:"workspace_id"`
	Name        string     `json:"name" db:"name"`
	Content     string     `json:"content" db:"content"`
	Version     int        `json:"version" db:"version"`
	Tags        []string   `json:"tags,omitempty" db:"tags"`
	CreatedBy   *uuid.UUID `json:"created_by,omitempty" db:"created_by"`
	CreatedAt   time.Time  `json:"created_at" db:"created_at"`
}
