package mcp

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/redhat/chatplatform/pkg/models"
)

// VaultReader reads secrets from Vault
type VaultReader interface {
	GetSecret(path string) (map[string]interface{}, error)
}

// SessionFactory creates per-user MCP client sessions
type SessionFactory struct {
	vault VaultReader
}

// NewSessionFactory creates a new session factory
func NewSessionFactory(vault VaultReader) *SessionFactory {
	return &SessionFactory{vault: vault}
}

// headerInjectingTransport is an http.RoundTripper that adds custom headers
type headerInjectingTransport struct {
	base    http.RoundTripper
	headers http.Header
}

func (t *headerInjectingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Clone request to avoid modifying the original
	newReq := req.Clone(req.Context())

	// Add custom headers
	for key, values := range t.headers {
		for _, value := range values {
			newReq.Header.Add(key, value)
		}
	}

	return t.base.RoundTrip(newReq)
}

// CreateSession creates a per-user MCP client session with OIDC token forwarding
func (sf *SessionFactory) CreateSession(ctx context.Context, serverDef *models.MCPServerDefinition, userAccessToken string) (*SessionAdapter, error) {
	if serverDef.EndpointURL == nil || *serverDef.EndpointURL == "" {
		return nil, fmt.Errorf("server has no endpoint URL")
	}

	// Build custom headers
	headers := http.Header{}
	if userAccessToken != "" {
		headers.Set("Authorization", "Bearer "+userAccessToken)
	}

	// Load server-level API key from Vault if configured
	if serverDef.VaultPath != nil && *serverDef.VaultPath != "" && sf.vault != nil {
		secrets, err := sf.vault.GetSecret(*serverDef.VaultPath)
		if err == nil && secrets != nil {
			if apiKey, ok := secrets["api_key"].(string); ok && apiKey != "" {
				headers.Set("X-API-Key", apiKey)
			}
		}
	}

	// Create HTTP client with custom headers
	httpClient := &http.Client{
		Transport: &headerInjectingTransport{
			base:    http.DefaultTransport,
			headers: headers,
		},
		Timeout: 40 * time.Second, // Overall request timeout (10s connect + 30s tool call)
	}

	// Get endpoint URL
	endpointURL := *serverDef.EndpointURL

	// Select transport based on server definition
	var transport sdkmcp.Transport
	switch serverDef.Transport {
	case "sse":
		// Legacy SSE transport (MCP spec 2024-11-05)
		// Auto-append /sse if the URL doesn't already end with it
		sseEndpoint := strings.TrimRight(endpointURL, "/")
		if !strings.HasSuffix(sseEndpoint, "/sse") {
			sseEndpoint += "/sse"
		}
		transport = &sdkmcp.SSEClientTransport{
			Endpoint:   sseEndpoint,
			HTTPClient: httpClient,
		}
	default:
		// Streamable HTTP transport (MCP spec 2025-03-26+)
		transport = &sdkmcp.StreamableClientTransport{
			Endpoint:   endpointURL,
			HTTPClient: httpClient,
			MaxRetries: 2,
		}
	}

	// Create MCP client
	client := sdkmcp.NewClient(&sdkmcp.Implementation{
		Name:    "chatplatform",
		Version: "1.0.0",
	}, nil)

	// Connect to the MCP server
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, fmt.Errorf("connect to MCP server (%s transport): %w", serverDef.Transport, err)
	}

	return &SessionAdapter{session: session}, nil
}
