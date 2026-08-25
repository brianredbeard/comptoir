package openaicompat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/aigateway/runtime"
	"github.com/redhat/chatplatform/pkg/models"
)

// mockSessionStore implements auth.SessionStoreInterface for testing.
type mockSessionStore struct {
	sessions map[string]*auth.SessionData
}

func (m *mockSessionStore) Create(ctx context.Context, data *auth.SessionData) (string, error) {
	if m.sessions == nil {
		m.sessions = make(map[string]*auth.SessionData)
	}
	sessionID := uuid.New().String()
	m.sessions[sessionID] = data
	return sessionID, nil
}

func (m *mockSessionStore) Get(ctx context.Context, sessionID string) (*auth.SessionData, bool) {
	session, ok := m.sessions[sessionID]
	return session, ok
}

func (m *mockSessionStore) Delete(ctx context.Context, sessionID string) {
	delete(m.sessions, sessionID)
}

// mockUserStore implements auth.UserStoreInterface for testing.
type mockUserStore struct {
	users map[uuid.UUID]*models.User
	subs  map[string]*models.User
}

func (m *mockUserStore) GetByID(ctx context.Context, id uuid.UUID) (*models.User, error) {
	if user, ok := m.users[id]; ok {
		return user, nil
	}
	return nil, nil
}

func (m *mockUserStore) GetBySub(ctx context.Context, sub string) (*models.User, error) {
	if user, ok := m.subs[sub]; ok {
		return user, nil
	}
	return nil, nil
}

func (m *mockUserStore) UpsertFromOIDC(ctx context.Context, sub, email, displayName string) (*models.User, error) {
	panic("not used in tests")
}

// mockPATStore implements auth.PATStoreInterface for testing.
type mockPATStore struct {
	pats map[string]struct {
		userID uuid.UUID
		scopes []string
	}
}

func (m *mockPATStore) Create(ctx context.Context, userID uuid.UUID, name string, scopes []string, expiresAt *time.Time) (*auth.PATWithToken, error) {
	panic("not used in tests")
}

func (m *mockPATStore) ListByUser(ctx context.Context, userID uuid.UUID) ([]*auth.PAT, error) {
	panic("not used in tests")
}

func (m *mockPATStore) Delete(ctx context.Context, id, userID uuid.UUID) error {
	panic("not used in tests")
}

func (m *mockPATStore) ValidateToken(ctx context.Context, plaintext string) (uuid.UUID, []string, error) {
	if pat, ok := m.pats[plaintext]; ok {
		return pat.userID, pat.scopes, nil
	}
	return uuid.Nil, nil, errors.New("invalid or expired token")
}

// mockAuthProvider implements auth.Provider for testing.
type mockAuthProvider struct{}

func (m *mockAuthProvider) GetLoginURL(ctx context.Context, state string) (string, error) {
	return "", errors.New("not implemented in tests")
}

func (m *mockAuthProvider) HandleCallback(ctx context.Context, r *http.Request) (*auth.UserInfo, error) {
	return nil, errors.New("not implemented in tests")
}

func (m *mockAuthProvider) GetLogoutURL(ctx context.Context, r *http.Request) (string, error) {
	return "", errors.New("not implemented in tests")
}

func (m *mockAuthProvider) ValidateBearerToken(ctx context.Context, token string) (*auth.UserInfo, error) {
	// Reject all bearer tokens in tests (only PAT and session auth are supported)
	return nil, errors.New("bearer token validation not supported in tests")
}

// setupIntegrationRouter builds a router with real auth.Middleware and RequireScope.
// The OpenAI error rewriter should be applied to the outer mux before calling this.
func setupIntegrationRouter(h *Handler, sessions auth.SessionStoreInterface, users auth.UserStoreInterface, pats auth.PATStoreInterface, authProvider auth.Provider) http.Handler {
	mux := http.NewServeMux()

	// Apply real auth middleware
	authMw := auth.Middleware(sessions, users, authProvider, pats, nil)

	// Chat completions endpoint — requires chat:write scope
	chatHandler := auth.RequireScope("chat:write")(http.HandlerFunc(h.HandleChatCompletions))
	mux.Handle("/v1/chat/completions", authMw(chatHandler))

	// Models endpoint — requires only chat:read scope
	modelsHandler := auth.RequireScope("chat:read")(http.HandlerFunc(h.HandleListModels))
	mux.Handle("/v1/models", authMw(modelsHandler))

	// Wrap with OpenAI error rewriter to convert auth errors to OpenAI format
	return OpenAIErrorRewriterMiddleware(mux)
}

// TestIntegration_Unauthenticated verifies that requests without authentication return 401.
func TestIntegration_Unauthenticated(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil)
	h := NewHandler(rt)
	sessions := &mockSessionStore{}
	users := &mockUserStore{users: make(map[uuid.UUID]*models.User), subs: make(map[string]*models.User)}
	pats := &mockPATStore{pats: make(map[string]struct {
		userID uuid.UUID
		scopes []string
	})}
	authProvider := &mockAuthProvider{}
	router := setupIntegrationRouter(h, sessions, users, pats, authProvider)

	body := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	// No authentication (no session cookie, no PAT header, no bearer token)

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

	userID := uuid.New()
	sessions := &mockSessionStore{}
	users := &mockUserStore{
		users: map[uuid.UUID]*models.User{userID: {ID: userID, Email: "test@example.com"}},
		subs:  make(map[string]*models.User),
	}
	pats := &mockPATStore{
		pats: map[string]struct {
			userID uuid.UUID
			scopes []string
		}{
			"cpat_readonly_token": {userID: userID, scopes: []string{"chat:read"}}, // Only read, not write
		},
	}
	authProvider := &mockAuthProvider{}
	router := setupIntegrationRouter(h, sessions, users, pats, authProvider)

	body := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer cpat_readonly_token") // PAT with insufficient scope

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("expected 403 Forbidden, got %d: %s", rec.Code, rec.Body.String())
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

	// Check that the error message indicates insufficient scope
	if !strings.Contains(resp.Error.Message, "does not have required scope") {
		t.Errorf("expected error message about insufficient scope, got: %s", resp.Error.Message)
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
	mockRouter := &mockRouter{decision: decision}
	rt := newTestRuntime(mockRouter, nil, nil)
	h := NewHandler(rt)

	userID := uuid.New()
	sessions := &mockSessionStore{}
	users := &mockUserStore{
		users: map[uuid.UUID]*models.User{userID: {ID: userID, Email: "test@example.com"}},
		subs:  make(map[string]*models.User),
	}
	pats := &mockPATStore{
		pats: map[string]struct {
			userID uuid.UUID
			scopes []string
		}{
			"cpat_write_token": {userID: userID, scopes: []string{"chat:read", "chat:write"}}, // Sufficient scopes
		},
	}
	authProvider := &mockAuthProvider{}
	httpRouter := setupIntegrationRouter(h, sessions, users, pats, authProvider)

	body := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer cpat_write_token") // PAT with chat:write scope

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

	userID := uuid.New()
	sessions := &mockSessionStore{}
	users := &mockUserStore{
		users: map[uuid.UUID]*models.User{userID: {ID: userID, Email: "test@example.com"}},
		subs:  make(map[string]*models.User),
	}
	pats := &mockPATStore{
		pats: map[string]struct {
			userID uuid.UUID
			scopes []string
		}{
			"cpat_read_token": {userID: userID, scopes: []string{"chat:read"}}, // Only read scope needed
		},
	}
	authProvider := &mockAuthProvider{}
	router := setupIntegrationRouter(h, sessions, users, pats, authProvider)

	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.Header.Set("Authorization", "Bearer cpat_read_token") // PAT with chat:read scope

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

// TestIntegration_InvalidPAT verifies that requests with invalid PAT tokens are rejected with 401.
func TestIntegration_InvalidPAT(t *testing.T) {
	rt := newTestRuntime(nil, nil, nil)
	h := NewHandler(rt)

	sessions := &mockSessionStore{}
	users := &mockUserStore{users: make(map[uuid.UUID]*models.User), subs: make(map[string]*models.User)}
	pats := &mockPATStore{pats: make(map[string]struct {
		userID uuid.UUID
		scopes []string
	})} // Empty store — no valid PATs
	authProvider := &mockAuthProvider{}
	router := setupIntegrationRouter(h, sessions, users, pats, authProvider)

	body := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer cpat_invalid_token") // Invalid PAT token

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized, got %d: %s", rec.Code, rec.Body.String())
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
