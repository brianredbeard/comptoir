//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2E_ReBAC_ConversationIsolation(t *testing.T) {
	alice := newTestClient(apiURL)
	bob := newTestClient(apiURL)

	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))
	require.NoError(t, bob.authenticate(keycloakURL, "bob", "bob"))

	// Alice creates a conversation
	var conv struct{ ID string `json:"id"` }
	resp, err := alice.doJSON("POST", "/api/v1/conversations",
		map[string]string{"title": "ReBAC Test", "model_id": "gpt-4"}, &conv)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)

	// Alice can access her conversation
	resp, err = alice.doJSON("GET", "/api/v1/conversations/"+conv.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	resp.Body.Close()

	// Bob cannot access Alice's conversation (ReBAC denies)
	resp, err = bob.doJSON("GET", "/api/v1/conversations/"+conv.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 404, resp.StatusCode)
	resp.Body.Close()

	// Cleanup
	alice.doJSON("DELETE", "/api/v1/conversations/"+conv.ID, nil, nil)
}

func TestE2E_ReBAC_AdminEndpoints(t *testing.T) {
	admin := newTestClient(apiURL)
	alice := newTestClient(apiURL)

	require.NoError(t, admin.authenticate(keycloakURL, "admin", "admin"))
	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))

	// Admin can access admin endpoints
	resp, err := admin.doJSON("GET", "/api/v1/admin/users", nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	resp.Body.Close()

	// Alice cannot access admin endpoints
	resp, err = alice.doJSON("GET", "/api/v1/admin/users", nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 403, resp.StatusCode)
	resp.Body.Close()
}
