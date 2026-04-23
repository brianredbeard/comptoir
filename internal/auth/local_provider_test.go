package auth

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocalAuthProvider(t *testing.T) {
	ctx := context.Background()

	t.Run("implements Provider interface", func(t *testing.T) {
		store := &mockLocalStore{}
		provider := NewLocalAuthProvider(store)
		var _ Provider = provider
	})

	t.Run("GetLoginURL returns empty for local login", func(t *testing.T) {
		store := &mockLocalStore{}
		provider := NewLocalAuthProvider(store)

		url, err := provider.GetLoginURL(ctx, "state")
		require.NoError(t, err)
		assert.Empty(t, url, "local login has no redirect URL")
	})

	t.Run("HandleCallback not used for local login", func(t *testing.T) {
		store := &mockLocalStore{}
		provider := NewLocalAuthProvider(store)

		req := httptest.NewRequest("GET", "/callback", nil)
		_, err := provider.HandleCallback(ctx, req)
		assert.Error(t, err, "local login does not use OAuth callback")
	})

	t.Run("GetLogoutURL returns empty", func(t *testing.T) {
		store := &mockLocalStore{}
		provider := NewLocalAuthProvider(store)

		req := httptest.NewRequest("GET", "/logout", nil)
		url, err := provider.GetLogoutURL(ctx, req)
		require.NoError(t, err)
		assert.Empty(t, url, "local logout has no redirect")
	})

	t.Run("ValidateBearerToken not supported for local mode", func(t *testing.T) {
		store := &mockLocalStore{}
		provider := NewLocalAuthProvider(store)

		_, err := provider.ValidateBearerToken(ctx, "some-token")
		assert.Error(t, err, "local mode uses cookie sessions, not bearer tokens")
	})
}

func TestLocalAuthProvider_Login(t *testing.T) {
	ctx := context.Background()

	t.Run("successful login returns user info", func(t *testing.T) {
		store := &mockLocalStore{
			user: &LocalUser{
				Subject:      "local|admin",
				Email:        "admin@local",
				DisplayName:  "Admin",
				PasswordHash: "$2a$10$validhash",
			},
			validatePass: true,
		}
		provider := NewLocalAuthProvider(store)

		userInfo, err := provider.Login(ctx, "admin", "password")
		require.NoError(t, err)
		assert.Equal(t, "local|admin", userInfo.Subject)
		assert.Equal(t, "admin@local", userInfo.Email)
		assert.Equal(t, "Admin", userInfo.DisplayName)
	})

	t.Run("invalid credentials return error", func(t *testing.T) {
		store := &mockLocalStore{
			user: &LocalUser{
				Subject:      "local|admin",
				PasswordHash: "$2a$10$validhash",
			},
			validatePass: false,
		}
		provider := NewLocalAuthProvider(store)

		_, err := provider.Login(ctx, "admin", "wrong-password")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "invalid credentials")
	})

	t.Run("nonexistent user returns error", func(t *testing.T) {
		store := &mockLocalStore{user: nil}
		provider := NewLocalAuthProvider(store)

		_, err := provider.Login(ctx, "nonexistent", "password")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "invalid credentials")
	})
}

// mockLocalStore for testing
type mockLocalStore struct {
	user         *LocalUser
	validatePass bool
	bootstrapped bool
}

func (m *mockLocalStore) GetByUsername(ctx context.Context, username string) (*LocalUser, error) {
	if m.user == nil {
		return nil, ErrUserNotFound
	}
	return m.user, nil
}

func (m *mockLocalStore) ValidatePassword(ctx context.Context, username, password string) (bool, error) {
	return m.validatePass, nil
}

func (m *mockLocalStore) EnsureBootstrapAdmin(ctx context.Context) error {
	m.bootstrapped = true
	return nil
}
