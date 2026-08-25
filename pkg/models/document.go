package models

import (
	"time"

	"github.com/google/uuid"
)

// Document represents an uploaded document for RAG
type Document struct {
	ID          uuid.UUID  `json:"id" db:"id"`
	WorkspaceID uuid.UUID  `json:"workspace_id" db:"workspace_id"`
	Filename    string     `json:"filename" db:"filename"`
	MimeType    string     `json:"mime_type" db:"mime_type"`
	SizeBytes   int64      `json:"size_bytes" db:"size_bytes"`
	StoragePath string     `json:"storage_path,omitempty" db:"storage_path"`
	Status      string     `json:"status" db:"status"`
	ChunkCount  int        `json:"chunk_count" db:"chunk_count"`
	UploadedBy  *uuid.UUID `json:"uploaded_by,omitempty" db:"uploaded_by"`
	CreatedAt   time.Time  `json:"created_at" db:"created_at"`
}
