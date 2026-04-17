//go:build e2e

package e2e

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2E_PAT_Lifecycle(t *testing.T) {
	alice := newTestClient(apiURL)
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	// Create a PAT
	var pat struct {
		ID    string   `json:"id"`
		Token string   `json:"token"`
		Name  string   `json:"name"`
		Scopes []string `json:"scopes"`
	}
	resp, err := alice.doJSON("POST", "/api/v1/auth/tokens",
		map[string]interface{}{
			"name":   "test-pat",
			"scopes": []string{"chat:read"},
		}, &pat)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
	assert.NotEmpty(t, pat.Token)
	assert.True(t, strings.HasPrefix(pat.Token, "cpat_"), "token should have cpat_ prefix")

	// List PATs
	var patList struct {
		Tokens []struct{ ID string `json:"id"` } `json:"tokens"`
	}
	resp, err = alice.doJSON("GET", "/api/v1/auth/tokens", nil, &patList)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.GreaterOrEqual(t, len(patList.Tokens), 1)

	// Use PAT to authenticate
	patClient := newTestClient(apiURL)
	patClient.token = pat.Token

	resp, err = patClient.doJSON("GET", "/api/v1/conversations", nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode, "PAT should authenticate successfully")
	resp.Body.Close()

	// Delete PAT
	resp, err = alice.doJSON("DELETE", "/api/v1/auth/tokens/"+pat.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)

	// Revoked PAT should fail
	resp, err = patClient.doJSON("GET", "/api/v1/conversations", nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 401, resp.StatusCode, "revoked PAT should be rejected")
	resp.Body.Close()
}
