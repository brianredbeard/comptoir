//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	apiURL     = envOrDefault("CHATPLATFORM_API_URL", "http://localhost:8080")
	keycloakURL = envOrDefault("CHATPLATFORM_KEYCLOAK_URL", "http://berstuk:8180")
)

func TestE2E_HealthEndpoints(t *testing.T) {
	client := newTestClient(apiURL)

	resp, err := client.httpClient.Get(apiURL + "/healthz")
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)

	resp, err = client.httpClient.Get(apiURL + "/readyz")
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
}

func TestE2E_AuthenticateAndCRUD(t *testing.T) {
	client := newTestClient(apiURL)

	// Authenticate as alice
	err := client.authenticate(keycloakURL, "alice", "alice")
	require.NoError(t, err, "failed to authenticate")

	// Create conversation
	var conv struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	resp, err := client.doJSON("POST", "/api/v1/conversations",
		map[string]string{"title": "E2E Test", "model_id": "gpt-4"}, &conv)
	require.NoError(t, err)
	assert.Equal(t, 201, resp.StatusCode)
	assert.NotEmpty(t, conv.ID)
	assert.Equal(t, "E2E Test", conv.Title)

	// Get conversation
	var getConv struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	resp, err = client.doJSON("GET", "/api/v1/conversations/"+conv.ID, nil, &getConv)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, conv.ID, getConv.ID)

	// List conversations
	var listResp struct {
		Conversations []struct{ ID string `json:"id"` } `json:"conversations"`
	}
	resp, err = client.doJSON("GET", "/api/v1/conversations", nil, &listResp)
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.GreaterOrEqual(t, len(listResp.Conversations), 1)

	// Send message — may fail with 424 if no LLM provider is configured
	var msg struct {
		ID      string `json:"id"`
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	resp, err = client.doJSON("POST", "/api/v1/conversations/"+conv.ID+"/messages",
		map[string]string{"content": "Hello from E2E test"}, &msg)
	require.NoError(t, err)
	if resp.StatusCode == 424 {
		t.Log("Message send returned 424 (no LLM provider configured) — skipping message assertions")
	} else {
		assert.Equal(t, 201, resp.StatusCode)
		assert.Equal(t, "user", msg.Role)
		assert.Equal(t, "Hello from E2E test", msg.Content)

		// List messages
		var msgList struct {
			Messages []struct {
				ID      string `json:"id"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		resp, err = client.doJSON("GET", "/api/v1/conversations/"+conv.ID+"/messages", nil, &msgList)
		require.NoError(t, err)
		assert.Equal(t, 200, resp.StatusCode)
		assert.Equal(t, 1, len(msgList.Messages))
	}

	// Delete conversation
	resp, err = client.doJSON("DELETE", "/api/v1/conversations/"+conv.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 204, resp.StatusCode)

	// Verify deleted
	resp, err = client.doJSON("GET", "/api/v1/conversations/"+conv.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 404, resp.StatusCode)
	resp.Body.Close()
}

func TestE2E_CrossUserIsolation(t *testing.T) {
	alice := newTestClient(apiURL)
	bob := newTestClient(apiURL)

	require.NoError(t, alice.authenticate(keycloakURL, "alice", "alice"))
	require.NoError(t, bob.authenticate(keycloakURL, "bob", "bob"))

	// Alice creates a conversation
	var conv struct{ ID string `json:"id"` }
	resp, err := alice.doJSON("POST", "/api/v1/conversations",
		map[string]string{"title": "Alice Private", "model_id": "gpt-4"}, &conv)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)

	// Bob can't access it
	resp, err = bob.doJSON("GET", "/api/v1/conversations/"+conv.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 404, resp.StatusCode)
	resp.Body.Close()

	// Bob can't delete it
	resp, err = bob.doJSON("DELETE", "/api/v1/conversations/"+conv.ID, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 404, resp.StatusCode)
	resp.Body.Close()

	// Cleanup
	alice.doJSON("DELETE", "/api/v1/conversations/"+conv.ID, nil, nil)
}

func TestE2E_Unauthorized(t *testing.T) {
	client := newTestClient(apiURL)

	resp, err := client.doJSON("GET", "/api/v1/conversations", nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 401, resp.StatusCode)
	resp.Body.Close()
}
