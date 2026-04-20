package auth

import (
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

		assert.Equal(t, "auth0|123", user.KeycloakSub)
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
