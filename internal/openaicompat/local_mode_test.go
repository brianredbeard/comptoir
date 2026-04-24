package openaicompat

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
)

// TestLocalMode_Returns503 verifies that RegisterUnavailableRoutes returns 503 for OpenAI endpoints.
func TestLocalMode_Returns503(t *testing.T) {
	tests := []struct {
		name     string
		method   string
		path     string
		body     string
		wantCode int
		wantErr  string
	}{
		{
			name:     "chat completions returns 503",
			method:   http.MethodPost,
			path:     "/openai/v1/chat/completions",
			body:     `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`,
			wantCode: http.StatusServiceUnavailable,
			wantErr:  "MODE_REQUIRED",
		},
		{
			name:     "models returns 503",
			method:   http.MethodGet,
			path:     "/openai/v1/models",
			body:     "",
			wantCode: http.StatusServiceUnavailable,
			wantErr:  "MODE_REQUIRED",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Setup real auth middleware with a valid session
			sessionID := "test-session-id"
			sessionStore := &localMockSessionStore{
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
			r.Use(authMiddleware)

			// Register unavailable routes (LOCAL mode behavior)
			RegisterUnavailableRoutes(r)

			// Make request with session cookie
			var reqBody *bytes.Reader
			if tt.body != "" {
				reqBody = bytes.NewReader([]byte(tt.body))
			} else {
				reqBody = bytes.NewReader([]byte{})
			}

			req := httptest.NewRequest(tt.method, tt.path, reqBody)
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(&http.Cookie{
				Name:  "chatplatform_session",
				Value: sessionID,
			})

			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != tt.wantCode {
				t.Errorf("expected status %d, got %d: %s", tt.wantCode, rec.Code, rec.Body.String())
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

			if resp.Error.Message != "OpenAI-compatible endpoint requires STANDARD or SCALED mode" {
				t.Errorf("unexpected error message: %s", resp.Error.Message)
			}
		})
	}
}

// TestLocalMode_UnauthenticatedStillReturns401 verifies that auth middleware still runs before 503 handler.
func TestLocalMode_UnauthenticatedStillReturns401(t *testing.T) {
	sessionStore := &localMockSessionStore{}
	authMiddleware := auth.Middleware(sessionStore, nil, nil, nil)

	r := chi.NewRouter()
	r.Use(authMiddleware)
	RegisterUnavailableRoutes(r)

	body := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	// No session cookie

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	// Auth middleware should return 401, not the 503 handler
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestLocalMode_InsufficientScopeReturns403 verifies that scope checking still works in LOCAL mode.
// This test is skipped because it requires a full user store setup for PAT validation.
// The fakeAuthMiddleware tests in integration_test.go cover scope testing adequately.
func TestLocalMode_InsufficientScopeReturns403(t *testing.T) {
	t.Skip("PAT scope testing requires user store - covered in integration_test.go")
}

// localMockSessionStore implements auth.SessionStoreInterface for testing.
type localMockSessionStore struct {
	sessions map[string]*auth.SessionData
}

func (m *localMockSessionStore) Create(ctx context.Context, data *auth.SessionData) (string, error) {
	sessionID := uuid.New().String()
	if m.sessions == nil {
		m.sessions = make(map[string]*auth.SessionData)
	}
	m.sessions[sessionID] = data
	return sessionID, nil
}

func (m *localMockSessionStore) Get(ctx context.Context, sessionID string) (*auth.SessionData, bool) {
	if m.sessions == nil {
		return nil, false
	}
	session, ok := m.sessions[sessionID]
	return session, ok
}

func (m *localMockSessionStore) Delete(ctx context.Context, sessionID string) {
	if m.sessions != nil {
		delete(m.sessions, sessionID)
	}
}

// mockPATStore implements auth.PATStoreInterface for testing.
type mockPATStore struct {
	tokens map[string]struct {
		userID uuid.UUID
		scopes []string
	}
}

func (m *mockPATStore) Create(ctx context.Context, userID uuid.UUID, name string, scopes []string, expiresAt *time.Time) (*auth.PATWithToken, error) {
	return nil, nil
}

func (m *mockPATStore) ListByUser(ctx context.Context, userID uuid.UUID) ([]*auth.PAT, error) {
	return nil, nil
}

func (m *mockPATStore) Delete(ctx context.Context, id, userID uuid.UUID) error {
	return nil
}

func (m *mockPATStore) ValidateToken(ctx context.Context, plaintext string) (userID uuid.UUID, scopes []string, err error) {
	if m.tokens == nil {
		return uuid.Nil, nil, nil
	}
	if token, ok := m.tokens[plaintext]; ok {
		return token.userID, token.scopes, nil
	}
	return uuid.Nil, nil, nil
}
