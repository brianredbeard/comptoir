package auth

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
)

func TestNewOIDCAuthProvider_AndGetOIDC(t *testing.T) {
	inner := &OIDCProvider{}
	p := NewOIDCAuthProvider(inner)
	require.NotNil(t, p)
	assert.Same(t, inner, p.GetOIDC())
}

func TestOIDCAuthProvider_GetLoginURL_Unit(t *testing.T) {
	t.Run("nil provider returns error", func(t *testing.T) {
		p := &OIDCAuthProvider{oidc: nil}
		_, err := p.GetLoginURL(context.Background(), "state123")
		assert.Error(t, err)
	})

	t.Run("builds authorization URL from OAuth2Config", func(t *testing.T) {
		p := &OIDCAuthProvider{oidc: &OIDCProvider{
			OAuth2Config: oauth2.Config{
				ClientID:    "my-client",
				RedirectURL: "https://app.example.com/callback",
				Endpoint:    oauth2.Endpoint{AuthURL: "https://kc.example.com/auth"},
			},
		}}
		url, err := p.GetLoginURL(context.Background(), "state123")
		require.NoError(t, err)
		assert.Contains(t, url, "client_id=my-client")
		assert.Contains(t, url, "state=state123")
	})
}

func TestOIDCAuthProvider_HandleCallback_Unit(t *testing.T) {
	t.Run("nil provider returns error", func(t *testing.T) {
		p := &OIDCAuthProvider{oidc: nil}
		req := httptest.NewRequest("GET", "/callback?code=abc", nil)
		_, err := p.HandleCallback(context.Background(), req)
		assert.Error(t, err)
	})

	t.Run("missing code returns error", func(t *testing.T) {
		p := &OIDCAuthProvider{oidc: &OIDCProvider{}}
		req := httptest.NewRequest("GET", "/callback", nil)
		_, err := p.HandleCallback(context.Background(), req)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "authorization code not provided")
	})
}

func TestOIDCAuthProvider_ValidateBearerToken_NilProvider(t *testing.T) {
	p := &OIDCAuthProvider{oidc: nil}

	_, err := p.ValidateBearerToken(context.Background(), "tok")
	assert.Error(t, err)

	_, err = p.ValidateBearerTokenExtended(context.Background(), "tok")
	assert.Error(t, err)
}

func TestOIDCAuthProvider_verifyBearerAudience_NilProvider(t *testing.T) {
	p := &OIDCAuthProvider{oidc: nil}
	err := p.verifyBearerAudience(context.Background(), "tok")
	assert.Error(t, err)

	// AccessTokenVerifier nil also fails closed.
	p2 := &OIDCAuthProvider{oidc: &OIDCProvider{}}
	err = p2.verifyBearerAudience(context.Background(), "tok")
	assert.Error(t, err)
}

func TestOIDCAuthProvider_GetLogoutURL_NilProvider(t *testing.T) {
	p := &OIDCAuthProvider{oidc: nil}
	req := httptest.NewRequest("GET", "http://example.com/logout", nil)
	url, err := p.GetLogoutURL(context.Background(), req)
	require.NoError(t, err)
	assert.Empty(t, url, "no logout URL when OIDC is not configured")
}
