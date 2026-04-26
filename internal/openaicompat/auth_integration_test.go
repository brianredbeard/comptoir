package openaicompat

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/pkg/aigateway/runtime"
)

// TestAuthIntegration_Unauthenticated verifies unauthenticated requests return 401 in OpenAI format.
func TestAuthIntegration_Unauthenticated(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil)
	h := NewHandler(rt)

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	// No principal in context

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized, got %d", rec.Code)
	}
}

// TestAuthIntegration_WithValidPrincipal verifies authenticated requests work.
func TestAuthIntegration_WithValidPrincipal(t *testing.T) {
	executor := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:      "test-id",
			Object:  "chat.completion",
			Model:   "gpt-4",
			Choices: []providers.Choice{{Message: providers.Message{Role: "assistant", Content: "Test"}}},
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

	r := chi.NewRouter()
	h.RegisterRoutes(r)

	body := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req = withUserAndPrincipal(req)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestAuthIntegration_NilRouterReturns503 verifies that nil router returns 503 in OpenAI format.
func TestAuthIntegration_NilRouterReturns503(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil) // No router
	h := NewHandler(rt)

	r := chi.NewRouter()
	r.Use(OpenAIErrorRewriterMiddleware) // Error rewriter
	h.RegisterRoutes(r)

	body := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req = withUserAndPrincipal(req)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503 Service Unavailable, got %d: %s", rec.Code, rec.Body.String())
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

	if resp.Error.Type != "server_error" {
		t.Errorf("expected error type server_error, got %v", resp.Error.Type)
	}
	if !strings.Contains(resp.Error.Message, "STANDARD or SCALED mode") {
		t.Errorf("expected message about mode requirement, got %v", resp.Error.Message)
	}
}
