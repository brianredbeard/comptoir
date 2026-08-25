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
	LastTestedAt            *time.Time `json:"last_tested_at,omitempty" db:"last_tested_at"`
	LastTestStatus          *string    `json:"last_test_status,omitempty" db:"last_test_status"` // "ok", "offline", "error"
	LastTestError           *string    `json:"last_test_error,omitempty" db:"last_test_error"`
	LastDiscoveredToolCount *int       `json:"last_discovered_tool_count,omitempty" db:"last_discovered_tool_count"`
}

// MCPServerView is the API-safe projection of an MCP server definition returned
// on read endpoints. It omits secret/internal fields — VaultPath (secret store
// location), the raw Config JSON, and detailed connection errors — which must
// not be exposed to API callers.
type MCPServerView struct {
	ID                      uuid.UUID  `json:"id"`
	Name                    string     `json:"name"`
	Description             *string    `json:"description,omitempty"`
	Image                   *string    `json:"image,omitempty"`
	Transport               string     `json:"transport"`
	EndpointURL             *string    `json:"endpoint_url,omitempty"`
	Status                  string     `json:"status"`
	Scope                   string     `json:"scope"`
	CreatedBy               *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt               time.Time  `json:"created_at"`
	LastTestedAt            *time.Time `json:"last_tested_at,omitempty"`
	LastTestStatus          *string    `json:"last_test_status,omitempty"`
	LastDiscoveredToolCount *int       `json:"last_discovered_tool_count,omitempty"`
}

// View returns the redacted, API-safe projection of the definition.
func (d *MCPServerDefinition) View() MCPServerView {
	return MCPServerView{
		ID:                      d.ID,
		Name:                    d.Name,
		Description:             d.Description,
		Image:                   d.Image,
		Transport:               d.Transport,
		EndpointURL:             d.EndpointURL,
		Status:                  d.Status,
		Scope:                   d.Scope,
		CreatedBy:               d.CreatedBy,
		CreatedAt:               d.CreatedAt,
		LastTestedAt:            d.LastTestedAt,
		LastTestStatus:          d.LastTestStatus,
		LastDiscoveredToolCount: d.LastDiscoveredToolCount,
	}
}
