package openapi

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSpec(t *testing.T) {
	t.Run("returns valid OpenAPI 3.1 structure", func(t *testing.T) {
		spec := Spec()

		assert.Equal(t, "3.1.0", spec["openapi"])

		info := spec["info"].(map[string]any)
		assert.Equal(t, "Chat Platform API", info["title"])
		assert.Equal(t, "Enterprise AI chat platform API", info["description"])
		assert.Equal(t, "0.1.0", info["version"])

		servers := spec["servers"].([]map[string]string)
		assert.Len(t, servers, 1)
		assert.Equal(t, "/api/v1", servers[0]["url"])
		assert.Equal(t, "API v1", servers[0]["description"])
	})

	t.Run("includes all expected API paths", func(t *testing.T) {
		spec := Spec()
		paths := spec["paths"].(map[string]any)

		expectedPaths := []string{
			"/auth/login",
			"/auth/callback",
			"/auth/logout",
			"/auth/me",
			"/auth/tokens",
			"/conversations",
			"/conversations/{id}",
			"/conversations/{id}/messages",
			"/models",
			"/workspaces",
			"/workspaces/{id}",
			"/documents",
			"/documents/{id}",
			"/prompts",
			"/prompts/commands",
			"/prompts/{id}",
			"/mcp/servers",
			"/mcp/servers/{id}",
			"/mcp/servers/{id}/invoke",
			"/mcp/servers/{id}/tools",
			"/admin/providers",
			"/admin/providers/{id}",
			"/admin/users",
			"/admin/audit",
			"/admin/system/{key}",
			"/openai/v1/chat/completions",
			"/openai/v1/responses",
			"/openai/v1/models",
			"/openai/v1/models/{id}",
		}

		for _, path := range expectedPaths {
			_, exists := paths[path]
			assert.True(t, exists, "Path %s should exist in OpenAPI spec", path)
		}
	})

	t.Run("auth paths have correct structure", func(t *testing.T) {
		spec := Spec()
		paths := spec["paths"].(map[string]any)

		// Check /auth/login
		loginPath := paths["/auth/login"].(map[string]any)
		get := loginPath["GET"].(map[string]any)
		assert.Equal(t, "Redirect to Keycloak OIDC login", get["summary"])
		assert.Equal(t, []string{"auth"}, get["tags"].([]string))
	})

	t.Run("chat paths have correct structure", func(t *testing.T) {
		spec := Spec()
		paths := spec["paths"].(map[string]any)

		// Check /conversations
		convPath := paths["/conversations"].(map[string]any)
		post := convPath["POST"].(map[string]any)
		assert.Equal(t, "Create conversation", post["summary"])
		assert.Contains(t, post["tags"].([]string), "chat")

		get := convPath["GET"].(map[string]any)
		assert.Equal(t, "List conversations", get["summary"])
	})

	t.Run("admin paths have correct structure", func(t *testing.T) {
		spec := Spec()
		paths := spec["paths"].(map[string]any)

		// Check /admin/users
		usersPath := paths["/admin/users"].(map[string]any)
		get := usersPath["GET"].(map[string]any)
		assert.Equal(t, "List all users", get["summary"])
		assert.Contains(t, get["tags"].([]string), "admin")
	})

	t.Run("openai model-detail path has correct structure", func(t *testing.T) {
		spec := Spec()
		paths := spec["paths"].(map[string]any)

		// Check /openai/v1/models/{id}
		modelDetailPath := paths["/openai/v1/models/{id}"].(map[string]any)
		get := modelDetailPath["GET"].(map[string]any)
		assert.Equal(t, "Get model details by ID", get["summary"])
		assert.Contains(t, get["tags"].([]string), "openai-compat")

		// Check path parameter
		params := get["parameters"].([]map[string]any)
		require.Len(t, params, 1, "Should have exactly one path parameter")
		param := params[0]
		assert.Equal(t, "id", param["name"])
		assert.Equal(t, "path", param["in"])
		assert.Equal(t, true, param["required"])
		assert.NotEmpty(t, param["description"])

		// Check responses
		responses := get["responses"].(map[string]any)
		assert.NotNil(t, responses["200"], "Should have 200 response")
		assert.NotNil(t, responses["404"], "Should have 404 response")
	})
}

func TestHandler(t *testing.T) {
	t.Run("serves spec as JSON with correct content-type", func(t *testing.T) {
		handler := Handler()
		req := httptest.NewRequest("GET", "/openapi.json", nil)
		w := httptest.NewRecorder()

		handler(w, req)

		assert.Equal(t, 200, w.Code)
		assert.Equal(t, "application/json", w.Header().Get("Content-Type"))

		var spec map[string]any
		err := json.NewDecoder(w.Body).Decode(&spec)
		require.NoError(t, err)

		assert.Equal(t, "3.1.0", spec["openapi"])
		assert.NotNil(t, spec["info"])
		assert.NotNil(t, spec["paths"])
	})

	t.Run("spec is valid JSON", func(t *testing.T) {
		handler := Handler()
		req := httptest.NewRequest("GET", "/spec", nil)
		w := httptest.NewRecorder()

		handler(w, req)

		// Should decode without error
		var spec map[string]any
		err := json.NewDecoder(w.Body).Decode(&spec)
		require.NoError(t, err, "OpenAPI spec should be valid JSON")
	})
}

func TestPathHelpers(t *testing.T) {
	t.Run("pathItem creates correct structure", func(t *testing.T) {
		result := pathItem("GET", "Test description", "test-tag", 200)

		getMethod := result["GET"].(map[string]any)
		assert.Equal(t, "Test description", getMethod["summary"])
		assert.Equal(t, []string{"test-tag"}, getMethod["tags"].([]string))

		responses := getMethod["responses"].(map[string]any)
		assert.NotNil(t, responses["200"])
	})

	t.Run("pathItems creates structure for two methods", func(t *testing.T) {
		result := pathItems("POST", "Create item", "GET", "List items", "items")

		// POST method
		post := result["POST"].(map[string]any)
		assert.Equal(t, "Create item", post["summary"])
		assert.Equal(t, []string{"items"}, post["tags"].([]string))

		// GET method
		get := result["GET"].(map[string]any)
		assert.Equal(t, "List items", get["summary"])
		assert.Equal(t, []string{"items"}, get["tags"].([]string))
	})
}
