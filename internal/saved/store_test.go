package saved

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/require"
)

func TestStore_Create(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	userID := uuid.New()
	queryID := uuid.New()
	now := time.Now()

	query := &models.SavedQuery{
		UserID:  userID,
		Name:    "Code review prompt",
		Content: "Please review this code",
	}

	rows := pgxmock.NewRows([]string{"id", "created_at"}).
		AddRow(queryID, now)
	mock.ExpectQuery("INSERT INTO saved_queries").
		WithArgs(userID, "Code review prompt", "Please review this code", false).
		WillReturnRows(rows)

	err = store.Create(ctx, query)
	require.NoError(t, err)
	require.Equal(t, queryID, query.ID)
	require.Equal(t, now, query.CreatedAt)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ListByUser(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	userID := uuid.New()
	now := time.Now()

	rows := pgxmock.NewRows([]string{"id", "user_id", "name", "content", "is_pinned", "created_at"}).
		AddRow(uuid.New(), userID, "Query 1", "Content 1", true, now).
		AddRow(uuid.New(), userID, "Query 2", "Content 2", false, now)
	mock.ExpectQuery("SELECT (.+) FROM saved_queries WHERE user_id").
		WithArgs(userID).
		WillReturnRows(rows)

	queries, err := store.ListByUser(ctx, userID)
	require.NoError(t, err)
	require.Len(t, queries, 2)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ListPinnedByUser(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	userID := uuid.New()
	now := time.Now()

	rows := pgxmock.NewRows([]string{"id", "user_id", "name", "content", "is_pinned", "created_at"}).
		AddRow(uuid.New(), userID, "Pinned Query", "Content", true, now)
	mock.ExpectQuery("SELECT (.+) FROM saved_queries WHERE user_id (.+) AND is_pinned").
		WithArgs(userID, true).
		WillReturnRows(rows)

	queries, err := store.ListPinnedByUser(ctx, userID)
	require.NoError(t, err)
	require.Len(t, queries, 1)
	require.True(t, queries[0].IsPinned)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_Update(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	queryID := uuid.New()
	userID := uuid.New()

	mock.ExpectExec("UPDATE saved_queries SET name").
		WithArgs("New Name", true, queryID, userID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.Update(ctx, queryID, userID, "New Name", true)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_Delete(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	queryID := uuid.New()
	userID := uuid.New()

	mock.ExpectExec("DELETE FROM saved_queries WHERE id").
		WithArgs(queryID, userID).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	err = store.Delete(ctx, queryID, userID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}
