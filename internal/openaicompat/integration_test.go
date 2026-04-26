package openaicompat

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/aigateway/runtime"
	"github.com/redhat/chatplatform/pkg/models"
)

// fakeAuthMiddleware simulates auth.Middleware by injecting user, principal, and scopes from test headers.
// X-Test-User: <user-id> (required for auth)
// X-Test-Scopes: <comma-separated scopes> (optional, for PAT simulation)
func fakeAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()

		// Inject user and principal if X-Test-User is present
		if userID := r.Header.Get("X-Test-User"); userID != "" {
			uid, err := uuid.Parse(userID)
			if err != nil {
				http.Error(w, "invalid user ID", http.StatusBadRequest)
				return
			}
			user := &models.User{
				ID:    uid,
				Email: "test@example.com",
			}
			ctx = auth.WithUser(ctx, user)

			// Build principal context
			principal := &auth.PrincipalContext{
				PrincipalType: auth.PrincipalUser,
				PrincipalID:   uid.String(),
				UserID:        &uid,
				AuthMethod:    auth.AuthMethodPAT,
			}

			// Inject scopes if present
			if scopesHeader := r.Header.Get("X-Test-Scopes"); scopesHeader != "" {
				scopes := strings.Split(scopesHeader, ",")
				for i := range scopes {
					scopes[i] = strings.TrimSpace(scopes[i])
				}
				principal.Scopes = scopes
				ctx = auth.WithScopes(ctx, scopes)
			}

			ctx = auth.WithPrincipal(ctx, principal)
		}

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// setupIntegrationRouter builds a router with real auth middleware and RequireScope.
func setupIntegrationRouter(h *Handler) http.Handler {
	mux := http.NewServeMux()

	// Chat completions endpoint — requires chat:write scope
	chatHandler := auth.RequireScope("chat:write")(http.HandlerFunc(h.HandleChatCompletions))
	mux.Handle("/v1/chat/completions", fakeAuthMiddleware(chatHandler))

	// Models endpoint — requires only chat:read scope
	modelsHandler := auth.RequireScope("chat:read")(http.HandlerFunc(h.HandleListModels))
	mux.Handle("/v1/models", fakeAuthMiddleware(modelsHandler))

	return mux
}

// TestIntegration_Unauthenticated verifies that requests without a user return 401.
func TestIntegration_Unauthenticated(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil)
	h := NewHandler(rt)
	router := setupIntegrationRouter(h)

	body := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	// No X-Test-User header = no user in context

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized, got %d", rec.Code)
	}

	var resp struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp.Error.Type != "authentication_error" {
		t.Errorf("expected error type authentication_error, got %v", resp.Error.Type)
	}
}

// TestIntegration_InsufficientScope verifies that PAT with chat:read scope cannot access chat:write endpoint.
func TestIntegration_InsufficientScope(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil)
	h := NewHandler(rt)
	router := setupIntegrationRouter(h)

	body := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-User", uuid.New().String())
	req.Header.Set("X-Test-Scopes", "chat:read") // Insufficient — need chat:write

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("expected 403 Forbidden, got %d", rec.Code)
	}

	var resp struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp.Error.Code != "SCOPE_INSUFFICIENT" {
		t.Errorf("expected error code SCOPE_INSUFFICIENT, got %v", resp.Error.Code)
	}
}

// TestIntegration_CorrectScope verifies that PAT with chat:write scope can access chat completions.
func TestIntegration_CorrectScope(t *testing.T) {
	// Setup mock executor with completion response
	executor := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:      "test-id",
			Object:  "chat.completion",
			Model:   "gpt-4",
			Choices: []providers.Choice{{Message: providers.Message{Role: "assistant", Content: "Test response"}}},
		},
	}
	decision := &runtime.RouteDecision{
		Executor:      executor,
		ResolvedModel: "gpt-4",
		ProviderName:  "openai",
	}
	router := &mockRouter{decision: decision}
	rt := newTestRuntime(router, nil, nil)
	h := NewHandler(rt)
	httpRouter := setupIntegrationRouter(h)

	body := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-User", uuid.New().String())
	req.Header.Set("X-Test-Scopes", "chat:read,chat:write") // Sufficient scopes

	rec := httptest.NewRecorder()
	httpRouter.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestIntegration_ModelsAllowsReadScope verifies that models endpoint accepts chat:read scope.
func TestIntegration_ModelsAllowsReadScope(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil)
	h := NewHandler(rt)
	router := setupIntegrationRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.Header.Set("X-Test-User", uuid.New().String())
	req.Header.Set("X-Test-Scopes", "chat:read") // Sufficient for models endpoint

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp["object"] != "list" {
		t.Errorf("expected object 'list', got %v", resp["object"])
	}
}
