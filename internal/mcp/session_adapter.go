package mcp

import (
	"context"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/redhat/chatplatform/internal/mcpctrl"
)

// SessionAdapter adapts the SDK ClientSession to the mcpctrl.MCPSession interface
type SessionAdapter struct {
	session *sdkmcp.ClientSession
}

// ListTools lists available tools from the MCP server
func (s *SessionAdapter) ListTools(ctx context.Context, params *mcpctrl.MCPListToolsParams) (*mcpctrl.MCPListToolsResult, error) {
	result, err := s.session.ListTools(ctx, &sdkmcp.ListToolsParams{})
	if err != nil {
		return nil, err
	}

	var tools []mcpctrl.MCPTool
	for _, tool := range result.Tools {
		schema, _ := tool.InputSchema.(map[string]interface{})
		tools = append(tools, mcpctrl.MCPTool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: schema,
		})
	}

	return &mcpctrl.MCPListToolsResult{Tools: tools}, nil
}

// CallTool calls a tool on the MCP server
func (s *SessionAdapter) CallTool(ctx context.Context, name string, args map[string]interface{}) (string, error) {
	result, err := s.session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      name,
		Arguments: args,
	})
	if err != nil {
		return "", err
	}

	// Extract text content from result
	var text string
	for _, content := range result.Content {
		if tc, ok := content.(*sdkmcp.TextContent); ok {
			text += tc.Text
		}
	}
	return text, nil
}

// Close closes the MCP session
func (s *SessionAdapter) Close() error {
	return s.session.Close()
}
