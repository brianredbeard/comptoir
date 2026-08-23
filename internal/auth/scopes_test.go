package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWithScopes(t *testing.T) {
	t.Run("stores scopes in context", func(t *testing.T) {
		ctx := context.Background()
		scopes := []string{"read", "write"}

		newCtx := WithScopes(ctx, scopes)

		retrieved := ScopesFromContext(newCtx)
		assert.Equal(t, scopes, retrieved)
	})
}

func TestScopesFromContext(t *testing.T) {
	t.Run("returns nil when no scopes in context", func(t *testing.T) {
		ctx := context.Background()
		scopes := ScopesFromContext(ctx)
		assert.Nil(t, scopes)
	})

	t.Run("returns scopes when present", func(t *testing.T) {
		ctx := context.Background()
		expectedScopes := []string{"admin", "read"}
		ctx = WithScopes(ctx, expectedScopes)

		scopes := ScopesFromContext(ctx)
		assert.Equal(t, expectedScopes, scopes)
	})
}

func patReq(scopes []string) *http.Request {
	req := httptest.NewRequest("GET", "/test", nil)
	ctx := WithPrincipal(req.Context(), &PrincipalContext{
		PrincipalType: PrincipalUser,
		AuthMethod:    AuthMethodPAT,
		Scopes:        scopes,
	})
	return req.WithContext(WithScopes(ctx, scopes))
}

func TestRequireScope(t *testing.T) {
	okHandler := func(called *bool) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			*called = true
			w.WriteHeader(http.StatusOK)
		})
	}

	t.Run("allows request for session auth (no principal)", func(t *testing.T) {
		called := false
		wrapped := RequireScope("admin")(okHandler(&called))
		w := httptest.NewRecorder()
		wrapped.ServeHTTP(w, httptest.NewRequest("GET", "/test", nil))
		assert.True(t, called)
		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("allows request for session principal regardless of scopes", func(t *testing.T) {
		called := false
		wrapped := RequireScope("admin")(okHandler(&called))
		req := httptest.NewRequest("GET", "/test", nil)
		req = req.WithContext(WithPrincipal(req.Context(), &PrincipalContext{AuthMethod: AuthMethodSession}))
		w := httptest.NewRecorder()
		wrapped.ServeHTTP(w, req)
		assert.True(t, called)
		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("allows request when PAT has required scope", func(t *testing.T) {
		called := false
		wrapped := RequireScope("write")(okHandler(&called))
		w := httptest.NewRecorder()
		wrapped.ServeHTTP(w, patReq([]string{"read", "write", "delete"}))
		assert.True(t, called)
		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("blocks request when PAT lacks required scope", func(t *testing.T) {
		called := false
		wrapped := RequireScope("admin")(okHandler(&called))
		w := httptest.NewRecorder()
		wrapped.ServeHTTP(w, patReq([]string{"read", "write"}))
		assert.False(t, called)
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("blocks request when PAT has empty scopes", func(t *testing.T) {
		called := false
		wrapped := RequireScope("read")(okHandler(&called))
		w := httptest.NewRecorder()
		wrapped.ServeHTTP(w, patReq([]string{}))
		assert.False(t, called)
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	// The core vulnerability: a PAT created with no scopes (NULL → nil) must NOT
	// be treated as full access.
	t.Run("blocks request when PAT has nil scopes", func(t *testing.T) {
		called := false
		wrapped := RequireScope("read")(okHandler(&called))
		w := httptest.NewRecorder()
		wrapped.ServeHTTP(w, patReq(nil))
		assert.False(t, called, "a scopeless PAT must have no access, not full access")
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	// Gateway keys are scope-limited too (least privilege): a gk_ key only reaches
	// routes whose required scope it was granted.
	gkReq := func(scopes []string) *http.Request {
		req := httptest.NewRequest("GET", "/test", nil)
		return req.WithContext(WithPrincipal(req.Context(), &PrincipalContext{
			PrincipalType: PrincipalUser,
			AuthMethod:    AuthMethodGatewayKey,
			Scopes:        scopes,
		}))
	}

	t.Run("allows request when gateway key has required scope", func(t *testing.T) {
		called := false
		wrapped := RequireScope("chat:write")(okHandler(&called))
		w := httptest.NewRecorder()
		wrapped.ServeHTTP(w, gkReq([]string{"chat:read", "chat:write"}))
		assert.True(t, called)
		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("blocks request when gateway key lacks required scope", func(t *testing.T) {
		called := false
		wrapped := RequireScope("chat:write")(okHandler(&called))
		w := httptest.NewRecorder()
		wrapped.ServeHTTP(w, gkReq([]string{"chat:read"}))
		assert.False(t, called, "a chat:read-only gateway key must not reach a chat:write route")
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
}

func TestRejectGatewayKey(t *testing.T) {
	okHandler := func(called *bool) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			*called = true
			w.WriteHeader(http.StatusOK)
		})
	}
	reqWith := func(m AuthMethod) *http.Request {
		req := httptest.NewRequest("GET", "/test", nil)
		return req.WithContext(WithPrincipal(req.Context(), &PrincipalContext{AuthMethod: m}))
	}

	t.Run("rejects gateway key", func(t *testing.T) {
		called := false
		w := httptest.NewRecorder()
		RejectGatewayKey(okHandler(&called)).ServeHTTP(w, reqWith(AuthMethodGatewayKey))
		assert.False(t, called, "gateway keys must not reach app routes")
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("allows session", func(t *testing.T) {
		called := false
		w := httptest.NewRecorder()
		RejectGatewayKey(okHandler(&called)).ServeHTTP(w, reqWith(AuthMethodSession))
		assert.True(t, called)
		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("allows PAT and nil principal (downstream handles)", func(t *testing.T) {
		called := false
		w := httptest.NewRecorder()
		RejectGatewayKey(okHandler(&called)).ServeHTTP(w, reqWith(AuthMethodPAT))
		assert.True(t, called)

		called2 := false
		w2 := httptest.NewRecorder()
		RejectGatewayKey(okHandler(&called2)).ServeHTTP(w2, httptest.NewRequest("GET", "/test", nil))
		assert.True(t, called2, "nil principal passes through; auth is enforced elsewhere")
	})
}
