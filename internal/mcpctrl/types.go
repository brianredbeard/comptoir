package mcpctrl

import (
	"context"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/models"
)

// MCPSession represents an active MCP server session
type MCPSession interface {
	ListTools(ctx context.Context, params *MCPListToolsParams) (*MCPListToolsResult, error)
	CallTool(ctx context.Context, name string, args map[string]interface{}) (string, error)
	Close() error
}

// MCPListToolsParams holds parameters for listing tools
type MCPListToolsParams struct{}

// MCPListToolsResult holds the result of listing tools
type MCPListToolsResult struct {
	Tools []MCPTool
}

// MCPTool represents a tool exposed by an MCP server
type MCPTool struct {
	Name        string
	Description string
	InputSchema map[string]interface{}
}

// ToolRouting maps a tool name to the MCP server that provides it
type ToolRouting struct {
	ServerID   uuid.UUID
	ServerName string
	ServerDef  *models.MCPServerDefinition
	ToolName   string
}

// ToolFunction describes a tool's callable interface
type ToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// Tool represents an MCP tool exposed to the LLM
type Tool struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

// SessionFactoryInterface creates MCP sessions
type SessionFactoryInterface interface {
	CreateSession(ctx context.Context, serverDef *models.MCPServerDefinition, userAccessToken string) (MCPSession, error)
}
