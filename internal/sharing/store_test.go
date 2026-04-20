package sharing

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

	conversationID := uuid.New()
	createdBy := uuid.New()
	token := "test-token-123"
	linkID := uuid.New()
	now := time.Now()

	link := &models.SharedLink{
		ConversationID: conversationID,
		CreatedBy:      createdBy,
		Token:          token,
		Visibility:     "public",
	}

	rows := pgxmock.NewRows([]string{"id", "created_at"}).
		AddRow(linkID, now)
	mock.ExpectQuery("INSERT INTO shared_links").
		WithArgs(conversationID, (*uuid.UUID)(nil), createdBy, token, "public", (*time.Time)(nil)).
		WillReturnRows(rows)

	err = store.Create(ctx, link)
	require.NoError(t, err)
	require.Equal(t, linkID, link.ID)
	require.Equal(t, now, link.CreatedAt)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetByToken(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	conversationID := uuid.New()
	createdBy := uuid.New()
	linkID := uuid.New()
	token := "test-token-456"
	now := time.Now()

	rows := pgxmock.NewRows([]string{"id", "conversation_id", "message_id", "created_by", "token", "visibility", "expires_at", "created_at"}).
		AddRow(linkID, conversationID, nil, createdBy, token, "authenticated", nil, now)
	mock.ExpectQuery("SELECT (.+) FROM shared_links WHERE token").
		WithArgs(token).
		WillReturnRows(rows)

	retrieved, err := store.GetByToken(ctx, token)
	require.NoError(t, err)
	require.Equal(t, linkID, retrieved.ID)
	require.Equal(t, conversationID, retrieved.ConversationID)
	require.Equal(t, "authenticated", retrieved.Visibility)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ListByConversation(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	conversationID := uuid.New()
	createdBy := uuid.New()
	now := time.Now()

	rows := pgxmock.NewRows([]string{"id", "conversation_id", "message_id", "created_by", "token", "visibility", "expires_at", "created_at"}).
		AddRow(uuid.New(), conversationID, nil, createdBy, "token-1", "public", nil, now).
		AddRow(uuid.New(), conversationID, nil, createdBy, "token-2", "authenticated", nil, now)
	mock.ExpectQuery("SELECT (.+) FROM shared_links WHERE conversation_id").
		WithArgs(conversationID).
		WillReturnRows(rows)

	links, err := store.ListByConversation(ctx, conversationID)
	require.NoError(t, err)
	require.Len(t, links, 2)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_Delete(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	linkID := uuid.New()

	mock.ExpectExec("DELETE FROM shared_links WHERE id").
		WithArgs(linkID).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	err = store.Delete(ctx, linkID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetByToken_Expired(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	token := "expired-token"

	// Query returns no rows because expired filter in WHERE clause
	mock.ExpectQuery("SELECT (.+) FROM shared_links WHERE token").
		WithArgs(token).
		WillReturnError(pgx.ErrNoRows)

	// Expired link should not be returned
	_, err = store.GetByToken(ctx, token)
	require.Error(t, err)
	require.Contains(t, err.Error(), "not found or expired")
	require.NoError(t, mock.ExpectationsWereMet())
}
