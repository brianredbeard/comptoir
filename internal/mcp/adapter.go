package mcp

import (
	"context"

	"github.com/redhat/chatplatform/internal/mcpctrl"
	"github.com/redhat/chatplatform/pkg/models"
)

// FactoryAdapter adapts SessionFactory to mcpctrl.SessionFactoryInterface
type FactoryAdapter struct {
	factory *SessionFactory
}

// NewFactoryAdapter creates an adapter
func NewFactoryAdapter(factory *SessionFactory) *FactoryAdapter {
	return &FactoryAdapter{factory: factory}
}

// CreateSession creates an MCP session and returns it as the mcpctrl interface
func (a *FactoryAdapter) CreateSession(ctx context.Context, serverDef *models.MCPServerDefinition, userAccessToken string) (mcpctrl.MCPSession, error) {
	return a.factory.CreateSession(ctx, serverDef, userAccessToken)
}
