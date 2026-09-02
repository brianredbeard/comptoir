package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandler_RegisterRoutes(t *testing.T) {
	h := NewHandler(nil, NewMemorySessionStore(), nil, nil, nil)
	r := chi.NewRouter()
	h.RegisterRoutes(r)

	var routes []string
	_ = chi.Walk(r, func(method, route string, handler http.Handler, mw ...func(http.Handler) http.Handler) error {
		routes = append(routes, method+" "+route)
		return nil
	})
	assert.Contains(t, routes, "GET /auth/login")
	assert.Contains(t, routes, "GET /auth/callback")
	assert.Contains(t, routes, "GET /auth/logout")
	assert.Contains(t, routes, "POST /auth/logout")
	assert.Contains(t, routes, "GET /auth/me")
}

func TestNewHandler_NilOIDC(t *testing.T) {
	sessions := NewMemorySessionStore()
	h := NewHandler(nil, sessions, nil, nil, nil)
	require.NotNil(t, h)
	// With no OIDC provider, no auth provider is wired.
	assert.Nil(t, h.provider)
	assert.Nil(t, h.oidc)
}

func TestHandler_WithProvider(t *testing.T) {
	h := NewHandler(nil, NewMemorySessionStore(), nil, nil, nil)
	p := &OIDCAuthProvider{}
	got := h.WithProvider(p)
	assert.Same(t, h, got, "WithProvider returns the handler for chaining")
	assert.Same(t, Provider(p), h.provider)
}

func TestHandler_HandleLogin_NoOIDC(t *testing.T) {
	h := NewHandler(nil, NewMemorySessionStore(), nil, nil, nil)
	req := httptest.NewRequest("GET", "/auth/login", nil)
	w := httptest.NewRecorder()

	h.HandleLogin(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_HandleMe(t *testing.T) {
	t.Run("no session cookie returns 401", func(t *testing.T) {
		h := NewHandler(nil, NewMemorySessionStore(), nil, nil, nil)
		req := httptest.NewRequest("GET", "/auth/me", nil)
		w := httptest.NewRecorder()

		h.HandleMe(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("unknown session clears cookie and returns 401", func(t *testing.T) {
		h := NewHandler(nil, NewMemorySessionStore(), nil, nil, nil)
		req := httptest.NewRequest("GET", "/auth/me", nil)
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "does-not-exist"})
		w := httptest.NewRecorder()

		h.HandleMe(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
		// The stale cookie should be cleared.
		require.NotEmpty(t, w.Result().Cookies())
		var cleared bool
		for _, c := range w.Result().Cookies() {
			if c.Name == sessionCookieName && c.MaxAge < 0 {
				cleared = true
			}
		}
		assert.True(t, cleared, "session cookie should be cleared on expired session")
	})

	t.Run("valid session with nil user store returns session data", func(t *testing.T) {
		sessions := NewMemorySessionStore()
		id, err := sessions.Create(context.Background(), &SessionData{
			UserSub:     "sub-1",
			Email:       "dave@example.com",
			DisplayName: "Dave",
			Groups:      []string{"g1"},
		})
		require.NoError(t, err)

		h := NewHandler(nil, sessions, nil, nil, nil)
		req := httptest.NewRequest("GET", "/auth/me", nil)
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: id})
		w := httptest.NewRecorder()

		h.HandleMe(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "dave@example.com")
		// TM-004: the session-only fallback path cannot derive ReBAC authority, so
		// platform_admin is reported false (fail-closed) but always present.
		var body map[string]interface{}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		assert.Equal(t, false, body["platform_admin"])
	})

	// TM-004: on the full-user path, platform_admin is derived from the
	// platform:system#administer ReBAC relation, not the group claim.
	t.Run("full user path derives platform_admin from ReBAC", func(t *testing.T) {
		newHandler := func(checker rebac.Checker, u *models.User) (*Handler, string) {
			sessions := NewMemorySessionStore()
			id, err := sessions.Create(context.Background(), &SessionData{
				UserSub: u.Subject,
				Groups:  []string{"engineering"}, // NOT platform-admins
			})
			require.NoError(t, err)
			users := &mockUserStore{
				users: map[uuid.UUID]*models.User{u.ID: u},
				subs:  map[string]*models.User{u.Subject: u},
			}
			h := NewHandler(nil, sessions, nil, nil, nil).WithChecker(checker)
			h.users = users
			return h, id
		}

		user := &models.User{ID: uuid.New(), Subject: "sub-admin", Email: "admin@example.com", DisplayName: "Admin"}

		t.Run("true when ReBAC allows", func(t *testing.T) {
			checker := &mockRebacChecker{checkResult: true}
			h, id := newHandler(checker, user)
			req := httptest.NewRequest("GET", "/auth/me", nil)
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: id})
			w := httptest.NewRecorder()

			h.HandleMe(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			var body map[string]interface{}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			assert.Equal(t, true, body["platform_admin"])
			// The check must target platform:system#administer for this user UUID.
			require.NotNil(t, checker.lastCheck)
			assert.Equal(t, "platform", checker.lastCheck.ResourceType)
			assert.Equal(t, "system", checker.lastCheck.ResourceID)
			assert.Equal(t, "administer", checker.lastCheck.Permission)
			assert.Equal(t, "user", checker.lastCheck.SubjectType)
			assert.Equal(t, user.ID.String(), checker.lastCheck.SubjectID)
		})

		t.Run("false when ReBAC denies", func(t *testing.T) {
			h, id := newHandler(&mockRebacChecker{checkResult: false}, user)
			req := httptest.NewRequest("GET", "/auth/me", nil)
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: id})
			w := httptest.NewRecorder()

			h.HandleMe(w, req)

			var body map[string]interface{}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			assert.Equal(t, false, body["platform_admin"])
		})

		t.Run("false (fail-closed) when checker errors", func(t *testing.T) {
			h, id := newHandler(&mockRebacChecker{checkResult: true, checkErr: assert.AnError}, user)
			req := httptest.NewRequest("GET", "/auth/me", nil)
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: id})
			w := httptest.NewRecorder()

			h.HandleMe(w, req)

			var body map[string]interface{}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			assert.Equal(t, false, body["platform_admin"])
		})

		t.Run("false when no checker wired", func(t *testing.T) {
			h, id := newHandler(nil, user)
			req := httptest.NewRequest("GET", "/auth/me", nil)
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: id})
			w := httptest.NewRecorder()

			h.HandleMe(w, req)

			var body map[string]interface{}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			assert.Equal(t, false, body["platform_admin"])
		})
	})
}

func TestHandler_HandleLogout_NoOIDC(t *testing.T) {
	sessions := NewMemorySessionStore()
	id, err := sessions.Create(context.Background(), &SessionData{UserSub: "sub"})
	require.NoError(t, err)

	h := NewHandler(nil, sessions, nil, nil, nil)
	req := httptest.NewRequest("GET", "/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: id})
	w := httptest.NewRecorder()

	h.HandleLogout(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "logged out")
	// Session must be deleted server-side.
	_, ok := sessions.Get(context.Background(), id)
	assert.False(t, ok, "logout must invalidate the server-side session")
}

func TestHandler_HandleUserInfo_AuthHeaderValidation(t *testing.T) {
	h := NewHandler(nil, NewMemorySessionStore(), nil, nil, nil)

	t.Run("missing authorization header returns 401", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/auth/userinfo", nil)
		w := httptest.NewRecorder()
		h.HandleUserInfo(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("malformed authorization header returns 401", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/auth/userinfo", nil)
		req.Header.Set("Authorization", "Token abc")
		w := httptest.NewRecorder()
		h.HandleUserInfo(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})
}

func TestGenerateState(t *testing.T) {
	s1, err := generateState()
	require.NoError(t, err)
	assert.Len(t, s1, 32) // 16 random bytes hex-encoded
	s2, err := generateState()
	require.NoError(t, err)
	assert.NotEqual(t, s1, s2, "state should be unpredictable")
}

func TestOauth2StaticToken(t *testing.T) {
	ts := oauth2StaticToken("my-access-token")
	require.NotNil(t, ts)
	tok, err := ts.Token()
	require.NoError(t, err)
	assert.Equal(t, "my-access-token", tok.AccessToken)
}
