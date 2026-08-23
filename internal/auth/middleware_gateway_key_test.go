package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMiddlewareChain_GatewayKeyPath proves the wired gk_ auth path resolves a
// gateway key to its owner principal with the key's workspace bound. This is the
// middleware branch that was previously unreachable in production (no store was
// passed to Middleware).
func TestMiddlewareChain_GatewayKeyPath(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	wsID := uuid.New()
	ownerID := uuid.New()
	keyID := uuid.New()

	mock.ExpectQuery("SELECT id, workspace_id").
		WithArgs(pgxmock.AnyArg()). // HMAC hash of the presented token
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "workspace_id", "name", "description", "owner_user_id", "owner_service_account_id",
			"enabled", "created_at", "last_used_at", "expires_at", "scopes",
		}).AddRow(keyID, wsID, "ci-key", "", uptr(ownerID), nil, true, time.Now(), nil, nil, []string{"chat:write"}))

	gkStore := NewGatewayKeyStore(mock, nil, []byte("test-secret"))

	owner := &models.User{ID: ownerID, Subject: "auth0|owner"}
	users := &mockUserStore{users: map[uuid.UUID]*models.User{ownerID: owner}}
	sessions := NewSessionStore()

	mw := Middleware(sessions, users, nil, nil, nil, gkStore)

	var captured *PrincipalContext
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = PrincipalFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer gk_testtoken")
	w := httptest.NewRecorder()

	mw(handler).ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, captured)
	assert.Equal(t, PrincipalUser, captured.PrincipalType)
	assert.Equal(t, AuthMethodGatewayKey, captured.AuthMethod)
	require.NotNil(t, captured.GatewayKeyID)
	assert.Equal(t, keyID, *captured.GatewayKeyID)
	require.NotNil(t, captured.GatewayKeyWorkspaceID)
	assert.Equal(t, wsID, *captured.GatewayKeyWorkspaceID)
	assert.Equal(t, []string{"chat:write"}, captured.Scopes, "key scopes must flow into the principal")
	require.NotNil(t, captured.UserID)
	assert.Equal(t, ownerID, *captured.UserID)
}

// TestMiddlewareChain_GatewayKeyDisabledWithoutStore proves a gk_ token is not
// accepted when no gateway-key store is wired (the safe production default).
func TestMiddlewareChain_GatewayKeyDisabledWithoutStore(t *testing.T) {
	users := &mockUserStore{}
	sessions := NewSessionStore()
	mw := Middleware(sessions, users, nil, nil, nil) // no gateway-key store

	var reached bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	})
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer gk_testtoken")
	w := httptest.NewRecorder()

	mw(handler).ServeHTTP(w, req)

	assert.False(t, reached, "gk_ token must not authenticate when no store is wired")
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

// TestMiddlewareChain_GatewayKeyServiceAccountOwned verifies a service-account-
// owned gateway key authenticates AS the service account (no user lookup).
func TestMiddlewareChain_GatewayKeyServiceAccountOwned(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	wsID := uuid.New()
	saID := uuid.New()
	keyID := uuid.New()
	mock.ExpectQuery("SELECT id, workspace_id").
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "workspace_id", "name", "description", "owner_user_id", "owner_service_account_id",
			"enabled", "created_at", "last_used_at", "expires_at", "scopes",
		}).AddRow(keyID, wsID, "sa-key", "", nil, uptr(saID), true, time.Now(), nil, nil, []string{"chat:write"}))

	gkStore := NewGatewayKeyStore(mock, nil, []byte("test-secret"))
	// A user store that would fail if consulted — an SA key must NOT look up a user.
	users := &mockUserStore{}
	mw := Middleware(NewSessionStore(), users, nil, nil, nil, gkStore)

	var captured *PrincipalContext
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = PrincipalFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer gk_sa_token")
	w := httptest.NewRecorder()

	mw(handler).ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, captured)
	assert.Equal(t, PrincipalServiceAccount, captured.PrincipalType)
	assert.Equal(t, AuthMethodGatewayKey, captured.AuthMethod)
	require.NotNil(t, captured.ServiceAccountID)
	assert.Equal(t, saID, *captured.ServiceAccountID)
	assert.Nil(t, captured.UserID, "SA-owned key must not resolve a user")
	require.NotNil(t, captured.GatewayKeyWorkspaceID)
	assert.Equal(t, wsID, *captured.GatewayKeyWorkspaceID)
	assert.Equal(t, []string{"chat:write"}, captured.Scopes)
}
