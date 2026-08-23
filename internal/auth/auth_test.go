package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSessionStore(t *testing.T) {
	ctx := context.Background()
	store := NewSessionStore()

	t.Run("create and get session", func(t *testing.T) {
		data := &SessionData{
			UserSub:     "test-sub",
			Email:       "test@example.com",
			DisplayName: "Test User",
			Groups:      []string{"engineering"},
		}

		id, err := store.Create(ctx, data)
		require.NoError(t, err)
		assert.NotEmpty(t, id)

		retrieved, ok := store.Get(ctx, id)
		assert.True(t, ok)
		assert.Equal(t, "test-sub", retrieved.UserSub)
		assert.Equal(t, "test@example.com", retrieved.Email)
		assert.Equal(t, []string{"engineering"}, retrieved.Groups)
	})

	t.Run("get nonexistent session returns false", func(t *testing.T) {
		_, ok := store.Get(ctx, "nonexistent")
		assert.False(t, ok)
	})

	t.Run("delete session", func(t *testing.T) {
		data := &SessionData{UserSub: "delete-me"}
		id, _ := store.Create(ctx, data)

		store.Delete(ctx, id)

		_, ok := store.Get(ctx, id)
		assert.False(t, ok)
	})
}

func TestUserContext(t *testing.T) {
	user := &models.User{
		ID:          uuid.New(),
		Email:       "alice@example.com",
		DisplayName: "Alice",
		Groups:      []string{"engineering"},
	}

	ctx := WithUser(context.Background(), user)
	retrieved := UserFromContext(ctx)

	assert.NotNil(t, retrieved)
	assert.Equal(t, user.Email, retrieved.Email)
	assert.Equal(t, user.Groups, retrieved.Groups)
}

func TestUserFromContext_NoUser(t *testing.T) {
	user := UserFromContext(context.Background())
	assert.Nil(t, user)
}

func TestMiddleware_NoSession(t *testing.T) {
	sessions := NewSessionStore()
	users := &UserStore{} // nil pool — won't be called

	mw := Middleware(sessions, users, nil, nil, nil)
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, http.StatusOK, map[string]string{"ok": "true"})
	}))

	req := httptest.NewRequest("GET", "/api/v1/test", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestMiddleware_InvalidSession(t *testing.T) {
	sessions := NewSessionStore()
	users := &UserStore{}

	mw := Middleware(sessions, users, nil, nil, nil)
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, http.StatusOK, map[string]string{"ok": "true"})
	}))

	req := httptest.NewRequest("GET", "/api/v1/test", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "invalid-session-id"})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestSetAndGetSessionCookie(t *testing.T) {
	w := httptest.NewRecorder()
	SetSessionCookie(w, nil, "test-session-id")

	resp := w.Result()
	cookies := resp.Cookies()
	require.Len(t, cookies, 1)
	assert.Equal(t, sessionCookieName, cookies[0].Name)
	assert.Equal(t, "test-session-id", cookies[0].Value)
	assert.True(t, cookies[0].HttpOnly)
}

func TestClearSessionCookie(t *testing.T) {
	w := httptest.NewRecorder()
	ClearSessionCookie(w, nil)

	resp := w.Result()
	cookies := resp.Cookies()
	require.Len(t, cookies, 1)
	assert.Equal(t, sessionCookieName, cookies[0].Name)
	assert.Equal(t, "", cookies[0].Value)
	assert.True(t, cookies[0].MaxAge < 0)
}
