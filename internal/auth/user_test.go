package auth

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewUserStore(t *testing.T) {
	assert.NotNil(t, NewUserStore(nil))
}

func TestUserStore_UpsertFromOIDC(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &UserStore{pool: mock}
	ctx := context.Background()

	userID := uuid.New()
	now := time.Now()
	avatarURL := "https://example.com/avatar.jpg"

	rows := pgxmock.NewRows([]string{"id", "keycloak_sub", "email", "display_name", "avatar_url", "status", "created_at", "last_login_at"}).
		AddRow(userID, "auth0|123", "alice@example.com", "Alice", &avatarURL, "active", now, &now)

	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO users`)).
		WithArgs("auth0|123", "alice@example.com", "Alice", pgxmock.AnyArg()).
		WillReturnRows(rows)

	user, err := store.UpsertFromOIDC(ctx, "auth0|123", "alice@example.com", "Alice")
	require.NoError(t, err)
	assert.NotNil(t, user)
	assert.Equal(t, userID, user.ID)
	assert.Equal(t, "alice@example.com", user.Email)

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}

func TestUserStore_GetByID(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &UserStore{pool: mock}
	ctx := context.Background()

	userID := uuid.New()
	now := time.Now()

	rows := pgxmock.NewRows([]string{"id", "keycloak_sub", "email", "display_name", "avatar_url", "status", "created_at", "last_login_at"}).
		AddRow(userID, "sub-123", "test@example.com", "Test", nil, "active", now, &now)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, keycloak_sub, email`)).
		WithArgs(userID).
		WillReturnRows(rows)

	user, err := store.GetByID(ctx, userID)
	require.NoError(t, err)
	assert.NotNil(t, user)
	assert.Equal(t, "test@example.com", user.Email)

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}

func TestUserStore_GetBySub(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &UserStore{pool: mock}
	ctx := context.Background()

	userID := uuid.New()
	now := time.Now()

	rows := pgxmock.NewRows([]string{"id", "keycloak_sub", "email", "display_name", "avatar_url", "status", "created_at", "last_login_at"}).
		AddRow(userID, "auth0|456", "bob@example.com", "Bob", nil, "active", now, nil)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, keycloak_sub, email`)).
		WithArgs("auth0|456").
		WillReturnRows(rows)

	user, err := store.GetBySub(ctx, "auth0|456")
	require.NoError(t, err)
	assert.NotNil(t, user)
	assert.Equal(t, "bob@example.com", user.Email)

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}
