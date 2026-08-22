package auth

import (
	"context"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPostgresSessionStore_Create(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := NewPostgresSessionStoreWithPool(mock)
	ctx := context.Background()

	t.Run("creates session in database", func(t *testing.T) {
		data := &SessionData{
			UserSub:     "user-123",
			Email:       "test@example.com",
			DisplayName: "Test",
		}

		mock.ExpectExec("INSERT INTO sessions").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))

		id, err := store.Create(ctx, data)
		require.NoError(t, err)
		assert.NotEmpty(t, id)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestPostgresSessionStore_Get(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := NewPostgresSessionStoreWithPool(mock)
	ctx := context.Background()

	t.Run("retrieves valid session", func(t *testing.T) {
		jsonData := `{"UserSub":"user-123","Email":"test@example.com","DisplayName":"Test","Groups":[],"Token":null,"CreatedAt":"2026-04-23T00:00:00Z"}`
		expiresAt := time.Now().Add(10 * time.Minute)

		mock.ExpectQuery("SELECT data, expires_at FROM sessions").
			WithArgs("session-id").
			WillReturnRows(pgxmock.NewRows([]string{"data", "expires_at"}).
				AddRow([]byte(jsonData), expiresAt))

		data, ok := store.Get(ctx, "session-id")
		require.True(t, ok)
		assert.Equal(t, "user-123", data.UserSub)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("returns false for expired session", func(t *testing.T) {
		jsonData := `{"UserSub":"user-456","Email":"old@example.com"}`
		expiresAt := time.Now().Add(-10 * time.Minute) // Expired

		mock.ExpectQuery("SELECT data, expires_at FROM sessions").
			WithArgs("expired-id").
			WillReturnRows(pgxmock.NewRows([]string{"data", "expires_at"}).
				AddRow([]byte(jsonData), expiresAt))

		_, ok := store.Get(ctx, "expired-id")
		assert.False(t, ok, "expired session should return false")
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestPostgresSessionStore_Delete(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := NewPostgresSessionStoreWithPool(mock)
	ctx := context.Background()

	t.Run("deletes session from database", func(t *testing.T) {
		// Delete must issue an Exec (not QueryRow) so the DELETE actually runs.
		mock.ExpectExec("DELETE FROM sessions").
			WithArgs("session-id").
			WillReturnResult(pgxmock.NewResult("DELETE", 1))

		store.Delete(ctx, "session-id")
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}
