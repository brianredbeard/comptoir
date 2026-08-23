package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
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
