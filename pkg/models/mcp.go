package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// MCPServerDefinition represents an MCP server configuration
type MCPServerDefinition struct {
	ID          uuid.UUID       `json:"id" db:"id"`
	Name        string          `json:"name" db:"name"`
	Description string          `json:"description,omitempty" db:"description"`
	Image       string          `json:"image,omitempty" db:"image"`
	Transport   string          `json:"transport" db:"transport"`
	EndpointURL string          `json:"endpoint_url,omitempty" db:"endpoint_url"`
	Config      json.RawMessage `json:"config,omitempty" db:"config"`
	VaultPath   string          `json:"vault_path,omitempty" db:"vault_path"`
	Status      string          `json:"status" db:"status"`
	CreatedBy   *uuid.UUID      `json:"created_by,omitempty" db:"created_by"`
	CreatedAt   time.Time       `json:"created_at" db:"created_at"`
}
