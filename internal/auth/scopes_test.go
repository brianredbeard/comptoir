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

func TestRequireScope(t *testing.T) {
	t.Run("allows request when no scopes present (session auth)", func(t *testing.T) {
		called := false
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			w.WriteHeader(http.StatusOK)
		})

		middleware := RequireScope("admin")
		wrapped := middleware(handler)

		req := httptest.NewRequest("GET", "/test", nil)
		// No scopes in context - should allow
		w := httptest.NewRecorder()

		wrapped.ServeHTTP(w, req)

		assert.True(t, called)
		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("allows request when PAT has required scope", func(t *testing.T) {
		called := false
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			w.WriteHeader(http.StatusOK)
		})

		middleware := RequireScope("write")
		wrapped := middleware(handler)

		ctx := WithScopes(context.Background(), []string{"read", "write", "delete"})
		req := httptest.NewRequest("GET", "/test", nil)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		wrapped.ServeHTTP(w, req)

		assert.True(t, called)
		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("blocks request when PAT lacks required scope", func(t *testing.T) {
		called := false
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
		})

		middleware := RequireScope("admin")
		wrapped := middleware(handler)

		ctx := WithScopes(context.Background(), []string{"read", "write"})
		req := httptest.NewRequest("GET", "/test", nil)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		wrapped.ServeHTTP(w, req)

		assert.False(t, called, "handler should not be called when scope missing")
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("blocks request when PAT has empty scopes", func(t *testing.T) {
		called := false
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
		})

		middleware := RequireScope("read")
		wrapped := middleware(handler)

		ctx := WithScopes(context.Background(), []string{})
		req := httptest.NewRequest("GET", "/test", nil)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		wrapped.ServeHTTP(w, req)

		assert.False(t, called)
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
}
