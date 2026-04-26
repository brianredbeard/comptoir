package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// StringPtr returns a pointer to the given string
func StringPtr(s string) *string {
	return &s
}

// MCPServerDefinition represents an MCP server configuration
type MCPServerDefinition struct {
	ID          uuid.UUID       `json:"id" db:"id"`
	Name        string          `json:"name" db:"name"`
	Description *string         `json:"description,omitempty" db:"description"`
	Image       *string         `json:"image,omitempty" db:"image"`
	Transport   string          `json:"transport" db:"transport"`
	EndpointURL *string         `json:"endpoint_url,omitempty" db:"endpoint_url"`
	Config      json.RawMessage `json:"config,omitempty" db:"config"`
	VaultPath   *string         `json:"vault_path,omitempty" db:"vault_path"`
	Status      string          `json:"status" db:"status"`
	Scope       string          `json:"scope" db:"scope"`
	CreatedBy   *uuid.UUID      `json:"created_by,omitempty" db:"created_by"`
	CreatedAt   time.Time       `json:"created_at" db:"created_at"`

	// Health/discovery metadata (populated by Test Connection)
	LastTestedAt          *time.Time `json:"last_tested_at,omitempty" db:"last_tested_at"`
	LastTestStatus        *string    `json:"last_test_status,omitempty" db:"last_test_status"`        // "ok", "offline", "error"
	LastTestError         *string    `json:"last_test_error,omitempty" db:"last_test_error"`
	LastDiscoveredToolCount *int     `json:"last_discovered_tool_count,omitempty" db:"last_discovered_tool_count"`
}
