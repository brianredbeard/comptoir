package models

import (
	"encoding/json"
	"time"
)

// MCPCachedTool represents a tool cached from an MCP server's discovery
type MCPCachedTool struct {
	ToolName    string          `json:"tool_name" db:"tool_name"`
	Description string          `json:"description" db:"description"`
	InputSchema json.RawMessage `json:"input_schema" db:"input_schema"`
	IsEnabled   bool            `json:"is_enabled" db:"is_enabled"`
	CachedAt    time.Time       `json:"cached_at" db:"cached_at"`
}
