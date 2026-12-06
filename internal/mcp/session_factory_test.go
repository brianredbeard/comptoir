package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockVaultReader for testing
type mockVaultReader struct {
	secrets map[string]map[string]interface{}
}

func (m *mockVaultReader) GetSecret(path string) (map[string]interface{}, error) {
	if m.secrets == nil {
		return nil, nil
	}
	return m.secrets[path], nil
}

func TestSessionFactory_CreateSession(t *testing.T) {
	// Track received headers
	var receivedAuth, receivedAPIKey string

	// Create a mock MCP server that responds to the initialize handshake
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Capture headers
		receivedAuth = r.Header.Get("Authorization")
		receivedAPIKey = r.Header.Get("X-API-Key")

		// Respond to MCP initialize request
		w.Header().Set("Content-Type", "application/json")
		initResponse := map[string]interface{}{
			"jsonrpc": "2.0",
			"id":      1,
			"result": map[string]interface{}{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]interface{}{},
				"serverInfo": map[string]interface{}{
					"name":    "mock-server",
					"version": "1.0.0",
				},
			},
		}
		json.NewEncoder(w).Encode(initResponse)
	}))
	defer mockServer.Close()

	vault := &mockVaultReader{
		secrets: map[string]map[string]interface{}{
			"secret/data/mcp/test-server": {
				"api_key": "test-key-123",
			},
		},
	}

	factory := NewSessionFactory(vault, []string{"127.0.0.1"})

	serverDef := &models.MCPServerDefinition{
		ID:          uuid.New(),
		Name:        "Test MCP Server",
		EndpointURL: models.StringPtr(mockServer.URL),
		Transport:   "streamable_http",
		VaultPath:   models.StringPtr("secret/data/mcp/test-server"),
		Status:      "active",
		Scope:       "global",
	}

	userToken := "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.test-token"

	ctx := context.Background()

	session, err := factory.CreateSession(ctx, serverDef, userToken)
	require.NoError(t, err)
	require.NotNil(t, session)

	// Verify headers were sent correctly
	assert.Equal(t, "Bearer eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.test-token", receivedAuth)
	assert.Equal(t, "test-key-123", receivedAPIKey)

	// Clean up
	session.Close()
}

func TestSessionFactory_CreateSession_NoVaultPath(t *testing.T) {
	// Mock MCP server without API key requirement
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		initResponse := map[string]interface{}{
			"jsonrpc": "2.0",
			"id":      1,
			"result": map[string]interface{}{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]interface{}{},
				"serverInfo": map[string]interface{}{
					"name":    "mock-server-no-vault",
					"version": "1.0.0",
				},
			},
		}
		json.NewEncoder(w).Encode(initResponse)
	}))
	defer mockServer.Close()

	factory := NewSessionFactory(nil, []string{"127.0.0.1"})

	serverDef := &models.MCPServerDefinition{
		ID:          uuid.New(),
		Name:        "Test Server No Vault",
		EndpointURL: models.StringPtr(mockServer.URL),
		Transport:   "streamable_http",
		Status:      "active",
		Scope:       "global",
	}

	userToken := "test-token"
	ctx := context.Background()

	session, err := factory.CreateSession(ctx, serverDef, userToken)
	require.NoError(t, err)
	require.NotNil(t, session)

	session.Close()
}

func TestSessionFactory_BlocksNonAllowlistedLoopbackEndpoint(t *testing.T) {
	// Loopback endpoint that is NOT in the allowlist must be rejected by the
	// SSRF guard before any connection attempt (prevents tool-path SSRF).
	factory := NewSessionFactory(nil, nil)
	serverDef := &models.MCPServerDefinition{
		ID:          uuid.New(),
		Name:        "internal",
		EndpointURL: models.StringPtr("http://127.0.0.1:9/"),
		Transport:   "streamable_http",
	}

	session, err := factory.CreateSession(context.Background(), serverDef, "user-token")
	require.Error(t, err)
	require.Nil(t, session)
	assert.Contains(t, err.Error(), "mcp endpoint rejected")
}

func TestSessionFactory_CreateSession_NoEndpoint(t *testing.T) {
	factory := NewSessionFactory(nil, nil)

	serverDef := &models.MCPServerDefinition{
		ID:        uuid.New(),
		Name:      "No Endpoint",
		Transport: "streamable_http",
		Status:    "active",
		Scope:     "global",
	}

	ctx := context.Background()

	session, err := factory.CreateSession(ctx, serverDef, "test-token")
	require.Error(t, err)
	require.Nil(t, session)
	assert.Contains(t, err.Error(), "no endpoint URL")
}

func TestShouldForwardVaultKey(t *testing.T) {
	if shouldForwardVaultKey("evil.example", []string{"trusted.example"}) {
		t.Fatal("must not forward a platform secret to a non-allowlisted host")
	}
	if !shouldForwardVaultKey("trusted.example", []string{"trusted.example"}) {
		t.Fatal("allowlisted host should receive the configured key")
	}
	if shouldForwardVaultKey("sub.trusted.example", []string{"trusted.example"}) {
		t.Fatal("host matching must be exact, not suffix-based")
	}
}
