package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type statusUserStore struct {
	user *models.User
}

func (s *statusUserStore) GetByID(context.Context, uuid.UUID) (*models.User, error) {
	return s.user, nil
}
func (s *statusUserStore) GetBySub(context.Context, string) (*models.User, error) {
	return s.user, nil
}
func (s *statusUserStore) UpsertFromOIDC(context.Context, string, string, string) (*models.User, error) {
	return s.user, nil
}

func TestIsActive(t *testing.T) {
	assert.True(t, IsActive(&models.User{Status: ""}))
	assert.True(t, IsActive(&models.User{Status: "active"}))
	assert.False(t, IsActive(&models.User{Status: "suspended"}))
	assert.False(t, IsActive(&models.User{Status: "deleted"}))
	assert.False(t, IsActive(nil))
}

// A suspended user must not be able to use an existing session cookie.
func TestMiddleware_RejectsSuspendedSession(t *testing.T) {
	sessions := NewMemorySessionStore()
	id, err := sessions.Create(context.Background(), &SessionData{
		UserSub: "sub-1",
		Email:   "user@example.com",
	})
	require.NoError(t, err)

	users := &statusUserStore{user: &models.User{ID: uuid.New(), Subject: "sub-1", Status: "suspended"}}
	mw := Middleware(sessions, users, nil, nil, nil)

	called := false
	h := mw(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/conversations", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: id})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.False(t, called, "suspended session must not reach the handler")
}
