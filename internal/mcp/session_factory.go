package mcp

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/redhat/chatplatform/internal/mcpctrl"
	"github.com/redhat/chatplatform/pkg/models"
)

// VaultReader reads secrets from Vault
type VaultReader interface {
	GetSecret(path string) (map[string]interface{}, error)
}

// SessionFactory creates per-user MCP client sessions
type SessionFactory struct {
	vault VaultReader
	// allowedHosts are trusted first-party MCP hosts. They bypass the SSRF
	// private-range block AND are the only hosts permitted to receive a
	// forwarded end-user OIDC token.
	allowedHosts []string
}

// NewSessionFactory creates a new session factory. allowedHosts is the SSRF
// allowlist / trusted-token-forwarding set (typically cfg.MCPAllowedHosts).
func NewSessionFactory(vault VaultReader, allowedHosts []string) *SessionFactory {
	return &SessionFactory{vault: vault, allowedHosts: allowedHosts}
}

// hostOf returns the hostname of a raw URL (empty string if unparseable).
func hostOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// shouldForwardVaultKey reports whether a Vault-stored server API key may be
// sent to host. Only trusted first-party hosts may receive platform secrets.
func shouldForwardVaultKey(host string, allowedHosts []string) bool {
	return mcpctrl.HostAllowed(host, allowedHosts)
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

	endpointURL := *serverDef.EndpointURL

	// SSRF guard: block requests to loopback/link-local/private ranges unless the
	// host is explicitly allowlisted. This runs on the live tool path, not just
	// the admin proxy.
	if err := mcpctrl.ValidateEndpointURL(endpointURL, sf.allowedHosts); err != nil {
		return nil, fmt.Errorf("mcp endpoint rejected: %w", err)
	}

	host := hostOf(endpointURL)

	// Build custom headers.
	headers := http.Header{}
	// Only forward the end-user OIDC token to explicitly trusted first-party
	// hosts. Forwarding it to arbitrary (workspace-admin-configured) endpoints
	// would exfiltrate the user's Keycloak token to a third party.
	if userAccessToken != "" && mcpctrl.HostAllowed(host, sf.allowedHosts) {
		headers.Set("Authorization", "Bearer "+userAccessToken)
	}

	// Load server-level API key from Vault if configured (the intended auth for
	// third-party MCP servers). Never forward a platform secret to a host outside
	// the trusted allowlist: workspace admins control the endpoint, and a
	// malicious endpoint must not be able to harvest Vault-stored credentials.
	if serverDef.VaultPath != nil && *serverDef.VaultPath != "" && sf.vault != nil && shouldForwardVaultKey(host, sf.allowedHosts) {
		secrets, err := sf.vault.GetSecret(*serverDef.VaultPath)
		if err == nil && secrets != nil {
			if apiKey, ok := secrets["api_key"].(string); ok && apiKey != "" {
				headers.Set("X-API-Key", apiKey)
			}
		}
	}

	// Create HTTP client with custom headers. The base transport re-validates
	// and pins the resolved IP at dial time, so a rebinding endpoint host cannot
	// flip to an internal address after the ValidateEndpointURL check above.
	httpClient := &http.Client{
		Transport: &headerInjectingTransport{
			base:    mcpctrl.NewSafeTransport(sf.allowedHosts),
			headers: headers,
		},
		Timeout: 40 * time.Second, // Overall request timeout (10s connect + 30s tool call)
		// Do not follow redirects: the transport re-adds Authorization and
		// X-API-Key on every hop, so a redirect could leak them cross-host.
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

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
