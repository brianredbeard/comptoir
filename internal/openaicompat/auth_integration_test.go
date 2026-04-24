package openaicompat

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/internal/auth"
)

// TestRealAuthMiddleware_Unauthenticated verifies unauthenticated requests return 401 using real auth.Middleware.
func TestRealAuthMiddleware_Unauthenticated(t *testing.T) {
	h := NewHandler(nil, nil, nil)

	// Setup real auth middleware with minimal session store
	sessionStore := &mockSessionStore{}
	authMiddleware := auth.Middleware(sessionStore, nil, nil, nil)

	// Build router with real middleware
	r := chi.NewRouter()
	r.Use(OpenAIErrorRewriterMiddleware) // FIRST - wraps auth errors
	r.Use(authMiddleware)                 // THEN - auth
	h.RegisterRoutes(r)

	body := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized, got %d", rec.Code)
	}
}

// TestRealAuthMiddleware_WithSession verifies authenticated request with session using real auth.Middleware.
func TestRealAuthMiddleware_WithSession(t *testing.T) {
	// Mock provider
	mockProv := &mockProvider{
		completionResp: &providers.ChatCompletion{
			ID:      "test-id",
			Object:  "chat.completion",
			Model:   "gpt-4",
			Choices: []providers.Choice{{Message: providers.Message{Role: "assistant", Content: "Test"}}},
		},
	}
	registry := &mockRegistry{provider: mockProv, model: "gpt-4"}

	h := &Handler{
		providerGetter: registry,
		modelLister:    nil,
		usageStore:     nil,
	}

	// Setup real auth middleware with mock session store that returns a valid session
	userID := uuid.New()
	sessionID := "test-session-id"
	sessionStore := &mockSessionStore{
		sessions: map[string]*auth.SessionData{
			sessionID: {
				UserSub:     "test-user-sub",
				DisplayName: "Test User",
				Email:       "test@example.com",
				Groups:      []string{},
			},
		},
	}

	// Build router with real middleware
	authMiddleware := auth.Middleware(sessionStore, nil, nil, nil)
	r := chi.NewRouter()
	r.Use(OpenAIErrorRewriterMiddleware) // FIRST - wraps auth errors
	r.Use(authMiddleware)                 // THEN - auth
	h.RegisterRoutes(r)

	// Make request with session cookie
	body := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{
		Name:  "chatplatform_session",
		Value: sessionID,
	})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	// Should succeed (200) since we have a valid provider
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}

	_ = userID // Keep for potential future use
}

// TestRealAuthMiddleware_NilProviderReturns503 verifies that nil providerGetter returns 503.
func TestRealAuthMiddleware_NilProviderReturns503(t *testing.T) {
	h := NewHandler(nil, nil, nil) // nil registry

	userID := uuid.New()
	sessionID := "test-session-id"
	sessionStore := &mockSessionStore{
		sessions: map[string]*auth.SessionData{
			sessionID: {
				UserSub:     "test-user-sub",
				DisplayName: "Test User",
				Email:       "test@example.com",
				Groups:      []string{},
			},
		},
	}

	authMiddleware := auth.Middleware(sessionStore, nil, nil, nil)
	r := chi.NewRouter()
	r.Use(OpenAIErrorRewriterMiddleware) // FIRST - wraps auth errors
	r.Use(authMiddleware)                 // THEN - auth
	h.RegisterRoutes(r)

	body := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{
		Name:  "chatplatform_session",
		Value: sessionID,
	})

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

	_ = userID // Keep for potential future use
}

// mockSessionStore implements auth.SessionStoreInterface for testing.
type mockSessionStore struct {
	sessions map[string]*auth.SessionData
}

func (m *mockSessionStore) Create(ctx context.Context, data *auth.SessionData) (string, error) {
	sessionID := uuid.New().String()
	if m.sessions == nil {
		m.sessions = make(map[string]*auth.SessionData)
	}
	m.sessions[sessionID] = data
	return sessionID, nil
}

func (m *mockSessionStore) Get(ctx context.Context, sessionID string) (*auth.SessionData, bool) {
	if m.sessions == nil {
		return nil, false
	}
	session, ok := m.sessions[sessionID]
	return session, ok
}

func (m *mockSessionStore) Delete(ctx context.Context, sessionID string) {
	if m.sessions != nil {
		delete(m.sessions, sessionID)
	}
}
