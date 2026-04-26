//go:build integration

package integration

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKeycloakOIDCDiscovery(t *testing.T) {
	requireKeycloak(t)

	discoveryURL := fmt.Sprintf(
		"%s/realms/%s/.well-known/openid-configuration",
		cfg.KeycloakURL, cfg.KeycloakRealm,
	)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(discoveryURL)
	require.NoError(t, err, "failed to reach Keycloak OIDC discovery endpoint")
	defer resp.Body.Close()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	var discovery map[string]interface{}
	err = json.NewDecoder(resp.Body).Decode(&discovery)
	require.NoError(t, err)

	expectedIssuer := fmt.Sprintf("%s/realms/%s", cfg.KeycloakURL, cfg.KeycloakRealm)
	assert.Equal(t, expectedIssuer, discovery["issuer"])
	assert.NotEmpty(t, discovery["authorization_endpoint"])
	assert.NotEmpty(t, discovery["token_endpoint"])
	assert.NotEmpty(t, discovery["jwks_uri"])
	assert.NotEmpty(t, discovery["userinfo_endpoint"])
}

func TestKeycloakTokenExchange(t *testing.T) {
	requireKeycloak(t)

	tests := []struct {
		username string
		password string
	}{
		{"admin", "admin"},
		{"alice", "alice"},
		{"bob", "bob"},
	}

	for _, tt := range tests {
		t.Run(tt.username, func(t *testing.T) {
			tokenURL := fmt.Sprintf(
				"%s/realms/%s/protocol/openid-connect/token",
				cfg.KeycloakURL, cfg.KeycloakRealm,
			)

			form := url.Values{
				"grant_type":    {"password"},
				"client_id":     {cfg.KeycloakClientID},
				"client_secret": {cfg.KeycloakClientSecret},
				"username":      {tt.username},
				"password":      {tt.password},
			}

			client := &http.Client{Timeout: 10 * time.Second}
			resp, err := client.Post(tokenURL, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
			require.NoError(t, err)
			defer resp.Body.Close()

			require.Equal(t, http.StatusOK, resp.StatusCode,
				"token exchange failed for user %s", tt.username)

			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)

			var tokenResp map[string]interface{}
			err = json.Unmarshal(body, &tokenResp)
			require.NoError(t, err)

			assert.NotEmpty(t, tokenResp["access_token"], "missing access_token")
			assert.NotEmpty(t, tokenResp["refresh_token"], "missing refresh_token")
			assert.Equal(t, "Bearer", tokenResp["token_type"])
		})
	}
}

func TestKeycloakGroupsInToken(t *testing.T) {
	requireKeycloak(t)

	tokenURL := fmt.Sprintf(
		"%s/realms/%s/protocol/openid-connect/token",
		cfg.KeycloakURL, cfg.KeycloakRealm,
	)

	form := url.Values{
		"grant_type":    {"password"},
		"client_id":     {cfg.KeycloakClientID},
		"client_secret": {cfg.KeycloakClientSecret},
		"username":      {"alice"},
		"password":      {"alice"},
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(tokenURL, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var tokenResp map[string]interface{}
	err = json.NewDecoder(resp.Body).Decode(&tokenResp)
	require.NoError(t, err)

	// Decode the JWT access token payload to check group claims
	accessToken := tokenResp["access_token"].(string)
	parts := strings.Split(accessToken, ".")
	require.Len(t, parts, 3, "JWT should have 3 parts")

	decoded, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)

	var claims map[string]interface{}
	err = json.Unmarshal(decoded, &claims)
	require.NoError(t, err)

	// Check groups claim exists and contains "engineering"
	groups, ok := claims["groups"].([]interface{})
	require.True(t, ok, "groups claim missing from token — check protocolMapper in realm config")

	groupNames := make([]string, len(groups))
	for i, g := range groups {
		groupNames[i] = g.(string)
	}
	assert.Contains(t, groupNames, "engineering",
		"alice should be in engineering group, got: %v", groupNames)
}
