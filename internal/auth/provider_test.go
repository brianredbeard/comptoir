package auth

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAuthProvider_Interface(t *testing.T) {
	t.Run("OIDC provider implements Provider interface", func(t *testing.T) {
		// This test verifies OIDCProvider satisfies the Provider interface
		var _ Provider = (*OIDCAuthProvider)(nil)
	})
}

func TestOIDCAuthProvider_GetLoginURL(t *testing.T) {
	ctx := context.Background()

	// Skip if OIDC provider can't be initialized in test
	provider, err := NewOIDCProvider(ctx, "http://localhost:8180/realms/test", "test-client", "secret", "http://localhost:8080/callback", nil)
	if err != nil {
		t.Skip("OIDC provider not available in test")
	}

	oidcAuth := &OIDCAuthProvider{oidc: provider}

	t.Run("returns authorization URL with state", func(t *testing.T) {
		state := "test-state-12345"
		url, err := oidcAuth.GetLoginURL(ctx, state)

		require.NoError(t, err)
		assert.Contains(t, url, "oauth2/authorize")
		assert.Contains(t, url, "state="+state)
		assert.Contains(t, url, "client_id=test-client")
	})
}

func TestOIDCAuthProvider_HandleCallback(t *testing.T) {
	t.Run("validates state and exchanges code for token", func(t *testing.T) {
		// This is an integration test — requires running Keycloak
		// In unit tests, we verify the interface is called correctly
		t.Skip("Requires running Keycloak instance")
	})
}

func TestOIDCAuthProvider_GetLogoutURL(t *testing.T) {
	ctx := context.Background()

	provider, err := NewOIDCProvider(ctx, "http://localhost:8180/realms/test", "test-client", "secret", "http://localhost:8080/callback", nil)
	if err != nil {
		t.Skip("OIDC provider not available in test")
	}

	oidcAuth := &OIDCAuthProvider{oidc: provider}

	t.Run("returns Keycloak logout URL", func(t *testing.T) {
		req := httptest.NewRequest("GET", "http://example.com/logout", nil)
		url, err := oidcAuth.GetLogoutURL(ctx, req)

		require.NoError(t, err)
		assert.Contains(t, url, "/logout")
		assert.Contains(t, url, "client_id=test-client")
	})
}
