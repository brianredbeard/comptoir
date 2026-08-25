package admin

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserStore_ListUsers(t *testing.T) {
	cols := []string{"id", "keycloak_sub", "email", "display_name", "avatar_url", "status", "created_at", "last_login_at"}

	t.Run("returns scanned users", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		id := uuid.New()
		avatar := "https://example.com/a.png"
		now := time.Now()

		mock.ExpectQuery("SELECT id, keycloak_sub, email").
			WillReturnRows(pgxmock.NewRows(cols).
				AddRow(id, "kc-sub", "a@example.com", "Alice", &avatar, "active", now, &now))

		users, err := store.ListUsers(context.Background())
		require.NoError(t, err)
		require.Len(t, users, 1)
		assert.Equal(t, id, users[0].ID)
		assert.Equal(t, "kc-sub", users[0].Subject)
		assert.Equal(t, "a@example.com", users[0].Email)
		assert.Equal(t, "active", users[0].Status)
		require.NotNil(t, users[0].AvatarURL)
		assert.Equal(t, avatar, *users[0].AvatarURL)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("query error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		mock.ExpectQuery("SELECT id, keycloak_sub").WillReturnError(assert.AnError)

		_, err = store.ListUsers(context.Background())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "list users")
	})

	t.Run("scan error is returned", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		mock.ExpectQuery("SELECT id, keycloak_sub").
			WillReturnRows(pgxmock.NewRows(cols).
				AddRow("not-a-uuid", "s", "e", "d", (*string)(nil), "active", time.Now(), (*time.Time)(nil)))

		_, err = store.ListUsers(context.Background())
		require.Error(t, err)
	})
}

func TestUserStore_UpdateStatus(t *testing.T) {
	t.Run("updates status with args", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		id := uuid.New()
		mock.ExpectExec("UPDATE users SET status = \\$2 WHERE id = \\$1").
			WithArgs(id, "suspended").
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		err = store.UpdateStatus(context.Background(), id, "suspended")
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("exec error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		mock.ExpectExec("UPDATE users SET status").WillReturnError(assert.AnError)

		err = store.UpdateStatus(context.Background(), uuid.New(), "active")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "update user status")
	})
}

func TestUserStore_DeleteUser(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &UserStore{pool: mock}
	id := uuid.New()
	// DeleteUser delegates to UpdateStatus with "deleted".
	mock.ExpectExec("UPDATE users SET status = \\$2 WHERE id = \\$1").
		WithArgs(id, "deleted").
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.DeleteUser(context.Background(), id)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUserStore_GetByIDs(t *testing.T) {
	cols := []string{"id", "email", "display_name"}

	t.Run("empty ids short-circuits without db", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		result, err := store.GetByIDs(context.Background(), nil)
		require.NoError(t, err)
		assert.Empty(t, result)
		// No expectation registered; nothing should have been called.
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("returns map keyed by id", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		id1 := uuid.New()
		id2 := uuid.New()
		ids := []uuid.UUID{id1, id2}

		mock.ExpectQuery("FROM users WHERE id = ANY\\(\\$1\\)").
			WithArgs(ids).
			WillReturnRows(pgxmock.NewRows(cols).
				AddRow(id1, "a@example.com", "Alice").
				AddRow(id2, "b@example.com", "Bob"))

		result, err := store.GetByIDs(context.Background(), ids)
		require.NoError(t, err)
		require.Len(t, result, 2)
		require.Contains(t, result, id1)
		assert.Equal(t, "a@example.com", result[id1].Email)
		assert.Equal(t, "Bob", result[id2].DisplayName)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("query error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		ids := []uuid.UUID{uuid.New()}
		mock.ExpectQuery("FROM users WHERE id = ANY").WithArgs(ids).WillReturnError(assert.AnError)

		_, err = store.GetByIDs(context.Background(), ids)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "get users by IDs")
	})
}

func TestUserStore_UpdateUserProfile(t *testing.T) {
	t.Run("updates default cost center", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		id := uuid.New()
		mock.ExpectExec("UPDATE users SET default_cost_center = \\$2 WHERE id = \\$1").
			WithArgs(id, "cc-42").
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		err = store.UpdateUserProfile(context.Background(), id, "cc-42")
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("exec error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		mock.ExpectExec("UPDATE users SET default_cost_center").WillReturnError(assert.AnError)

		err = store.UpdateUserProfile(context.Background(), uuid.New(), "cc")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "update user profile")
	})
}

// TM-003: exact-match lookup for the invite flow — no substring enumeration.
func TestUserStore_FindActiveByEmail(t *testing.T) {
	cols := []string{"id", "keycloak_sub", "email", "display_name", "avatar_url", "status", "created_at", "last_login_at"}

	t.Run("returns the exact match", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		id := uuid.New()
		now := time.Now()

		mock.ExpectQuery("WHERE lower\\(email\\) = lower\\(\\$1\\) AND status = 'active'").
			WithArgs("alice@example.com").
			WillReturnRows(pgxmock.NewRows(cols).
				AddRow(id, "kc", "alice@example.com", "Alice", (*string)(nil), "active", now, (*time.Time)(nil)))

		u, err := store.FindActiveByEmail(context.Background(), "alice@example.com")
		require.NoError(t, err)
		require.NotNil(t, u)
		assert.Equal(t, id, u.ID)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("returns nil when no match", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		mock.ExpectQuery("WHERE lower\\(email\\) = lower\\(\\$1\\)").
			WithArgs("nobody@example.com").
			WillReturnError(pgx.ErrNoRows)

		u, err := store.FindActiveByEmail(context.Background(), "nobody@example.com")
		require.NoError(t, err)
		assert.Nil(t, u)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestUserStore_SearchByEmail(t *testing.T) {
	cols := []string{"id", "keycloak_sub", "email", "display_name", "avatar_url", "status", "created_at", "last_login_at"}

	t.Run("short query short-circuits without db", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		users, err := store.SearchByEmail(context.Background(), "ab", 10)
		require.NoError(t, err)
		assert.Empty(t, users)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("uses ILIKE pattern and given limit", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		id := uuid.New()
		now := time.Now()

		mock.ExpectQuery("WHERE email ILIKE \\$1 AND status = 'active'").
			WithArgs("%alice%", 5).
			WillReturnRows(pgxmock.NewRows(cols).
				AddRow(id, "kc", "alice@example.com", "Alice", (*string)(nil), "active", now, (*time.Time)(nil)))

		users, err := store.SearchByEmail(context.Background(), "alice", 5)
		require.NoError(t, err)
		require.Len(t, users, 1)
		assert.Equal(t, "alice@example.com", users[0].Email)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("out-of-range limit defaults to 10", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		mock.ExpectQuery("WHERE email ILIKE \\$1").
			WithArgs("%bob%", 10).
			WillReturnRows(pgxmock.NewRows(cols))

		users, err := store.SearchByEmail(context.Background(), "bob", 999)
		require.NoError(t, err)
		assert.Empty(t, users)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("query error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &UserStore{pool: mock}
		mock.ExpectQuery("WHERE email ILIKE").
			WithArgs("%carol%", 10).
			WillReturnError(assert.AnError)

		_, err = store.SearchByEmail(context.Background(), "carol", 0)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "search users")
	})
}
