package openapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// Spec returns the OpenAPI 3.1 specification for the Chat Platform API
func Spec() map[string]interface{} {
	return map[string]interface{}{
		"openapi": "3.1.0",
		"info": map[string]interface{}{
			"title":       "Chat Platform API",
			"description": "Enterprise AI chat platform API",
			"version":     "0.1.0",
		},
		"servers": []map[string]string{
			{"url": "/api/v1", "description": "API v1"},
		},
		"paths": map[string]interface{}{
			"/auth/login":       pathItem("GET", "Redirect to Keycloak OIDC login", "auth", 302),
			"/auth/callback":    pathItem("GET", "OIDC callback — exchanges code for session", "auth", 302),
			"/auth/logout":      pathItem("POST", "Clear session", "auth", 200),
			"/auth/me":          pathItem("GET", "Get authenticated user info", "auth", 200),
			"/auth/tokens":      pathItems("POST", "Create PAT", "GET", "List PATs", "auth"),
			"/auth/tokens/{id}": pathItem("DELETE", "Revoke PAT", "auth", 204),

			"/conversations":                pathItems("POST", "Create conversation", "GET", "List conversations", "chat"),
			"/conversations/{id}":           pathItems("GET", "Get conversation", "DELETE", "Delete conversation", "chat"),
			"/conversations/{id}/messages":  pathItems("POST", "Send message (SSE streaming)", "GET", "List messages", "chat"),
			"/conversations/{id}/workspace": pathItem("PUT", "Move conversation to workspace", "chat", 200),

			"/models": pathItem("GET", "List available AI models", "models", 200),

			"/workspaces":              pathItems("POST", "Create workspace", "GET", "List workspaces", "workspaces"),
			"/workspaces/{id}":         pathItems("GET", "Get workspace", "DELETE", "Delete workspace", "workspaces"),
			"/workspaces/{id}/members": pathItem("POST", "Add member to workspace", "workspaces", 200),

			"/documents":      pathItems("POST", "Upload document", "GET", "List documents", "documents"),
			"/documents/{id}": pathItems("GET", "Get document status", "DELETE", "Delete document", "documents"),

			"/prompts":          pathItems("POST", "Create prompt template", "GET", "List prompts", "prompts"),
			"/prompts/commands": pathItem("GET", "List enabled slash commands", "prompts", 200),
			"/prompts/{id}": map[string]interface{}{
				"GET":    map[string]interface{}{"summary": "Get prompt", "tags": []string{"prompts"}},
				"PUT":    map[string]interface{}{"summary": "Update prompt (creates new version)", "tags": []string{"prompts"}},
				"DELETE": map[string]interface{}{"summary": "Delete prompt", "tags": []string{"prompts"}},
			},

			"/mcp/servers":             pathItems("POST", "Create MCP server", "GET", "List MCP servers", "mcp"),
			"/mcp/servers/{id}":        pathItems("GET", "Get MCP server", "DELETE", "Delete MCP server", "mcp"),
			"/mcp/servers/{id}/invoke": pathItem("POST", "Invoke MCP server", "mcp", 200),
			"/mcp/servers/{id}/tools":  pathItem("GET", "List cached tools for MCP server", "mcp", 200),

			"/admin/providers":      pathItems("POST", "Create provider", "GET", "List providers", "admin"),
			"/admin/providers/{id}": pathItems("PUT", "Update provider", "DELETE", "Delete provider", "admin"),
			"/admin/users":          pathItem("GET", "List all users", "admin", 200),
			"/admin/audit":          pathItem("GET", "Query audit log", "admin", 200),
			"/admin/system/{key}":   pathItems("GET", "Get config value", "PUT", "Set config value", "admin"),

			"/openai/v1/chat/completions": pathItem("POST", "OpenAI-compatible chat completion (stateless, streaming supported)", "openai-compat", 200),
			"/openai/v1/responses":        pathItem("POST", "OpenAI-compatible responses endpoint (stateless + chained, streaming supported)", "openai-compat", 200),
			"/openai/v1/models":           pathItem("GET", "List available models in OpenAI format", "openai-compat", 200),
			"/openai/v1/models/{id}": map[string]interface{}{
				"GET": map[string]interface{}{
					"summary": "Get model details by ID",
					"tags":    []string{"openai-compat"},
					"parameters": []map[string]interface{}{
						{
							"name":        "id",
							"in":          "path",
							"required":    true,
							"description": "Model ID (e.g., gemini/models/gemini-2.5-flash)",
							"schema":      map[string]string{"type": "string"},
						},
					},
					"responses": map[string]interface{}{
						"200": map[string]string{"description": "Model details"},
						"404": map[string]string{"description": "Model not found"},
					},
				},
			},
		},
	}
}

// Handler serves the OpenAPI spec as JSON
func Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(Spec()); err != nil {
			slog.Error("failed to encode OpenAPI spec", "error", err)
		}
	}
}

func pathItem(method, desc, tag string, status int) map[string]interface{} {
	return map[string]interface{}{
		method: map[string]interface{}{
			"summary": desc,
			"tags":    []string{tag},
			"responses": map[string]interface{}{
				"200": map[string]string{"description": "Success"},
			},
		},
	}
}

func pathItems(m1, d1, m2, d2, tag string) map[string]interface{} {
	return map[string]interface{}{
		m1: map[string]interface{}{
			"summary": d1, "tags": []string{tag},
			"responses": map[string]interface{}{"200": map[string]string{"description": "Success"}},
		},
		m2: map[string]interface{}{
			"summary": d2, "tags": []string{tag},
			"responses": map[string]interface{}{"200": map[string]string{"description": "Success"}},
		},
	}
}
