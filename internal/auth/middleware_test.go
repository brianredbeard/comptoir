package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUserFromSession(t *testing.T) {
	t.Run("converts session data to user model", func(t *testing.T) {
		data := &SessionData{
			UserSub:     "auth0|123",
			Email:       "alice@example.com",
			DisplayName: "Alice",
			Groups:      []string{"engineering"},
		}

		user := userFromSession(data)

		assert.Equal(t, "auth0|123", user.Subject)
		assert.Equal(t, "alice@example.com", user.Email)
		assert.Equal(t, "Alice", user.DisplayName)
		assert.Equal(t, []string{"engineering"}, user.Groups)
	})
}

func TestMiddleware_NoAuth(t *testing.T) {
	sessions := NewSessionStore()
	users := &UserStore{}

	mw := Middleware(sessions, users, nil, nil)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	wrapped := mw(handler)
	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()

	wrapped.ServeHTTP(w, req)

	// When no auth credentials are provided, middleware returns 401
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestMiddleware_StoresPrincipalForSession(t *testing.T) {
	// Verify that PrincipalContext and helpers exist
	ctx := context.Background()
	principal := &PrincipalContext{
		PrincipalType: PrincipalUser,
		AuthMethod:    AuthMethodSession,
	}
	ctx = WithPrincipal(ctx, principal)
	retrieved := PrincipalFromContext(ctx)

	assert.NotNil(t, retrieved)
	assert.Equal(t, PrincipalUser, retrieved.PrincipalType)
	assert.Equal(t, AuthMethodSession, retrieved.AuthMethod)
}

func TestMiddleware_StoresPrincipalForPAT(t *testing.T) {
	// Verify PAT principal can be set
	ctx := context.Background()
	principal := &PrincipalContext{
		PrincipalType: PrincipalUser,
		AuthMethod:    AuthMethodPAT,
		Scopes:        []string{"chat:read"},
	}
	ctx = WithPrincipal(ctx, principal)
	retrieved := PrincipalFromContext(ctx)

	assert.NotNil(t, retrieved)
	assert.Equal(t, AuthMethodPAT, retrieved.AuthMethod)
	assert.Equal(t, []string{"chat:read"}, retrieved.Scopes)
}

func TestMiddleware_StoresPrincipalForOIDCBearer(t *testing.T) {
	// Verify OIDC bearer principal can be set
	ctx := context.Background()
	principal := &PrincipalContext{
		PrincipalType: PrincipalUser,
		AuthMethod:    AuthMethodOIDCBearer,
	}
	ctx = WithPrincipal(ctx, principal)
	retrieved := PrincipalFromContext(ctx)

	assert.NotNil(t, retrieved)
	assert.Equal(t, AuthMethodOIDCBearer, retrieved.AuthMethod)
}
