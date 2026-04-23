package chat

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/require"
)

func TestDocumentScopeStore_Save(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &DocumentScopeStore{pool: mock}
	ctx := context.Background()

	messageID := uuid.New()
	docID1 := uuid.New()
	docID2 := uuid.New()

	// Expect batch insert
	mock.ExpectExec("INSERT INTO message_document_scopes").
		WithArgs(messageID, docID1).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	mock.ExpectExec("INSERT INTO message_document_scopes").
		WithArgs(messageID, docID2).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	err = store.Save(ctx, messageID, []uuid.UUID{docID1, docID2})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestDocumentScopeStore_Save_EmptyArray(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &DocumentScopeStore{pool: mock}
	ctx := context.Background()

	messageID := uuid.New()

	// No DB calls expected for empty array
	err = store.Save(ctx, messageID, []uuid.UUID{})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestDocumentScopeStore_GetByMessage(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &DocumentScopeStore{pool: mock}
	ctx := context.Background()

	messageID := uuid.New()
	docID1 := uuid.New()
	docID2 := uuid.New()

	rows := pgxmock.NewRows([]string{"document_id"}).
		AddRow(docID1).
		AddRow(docID2)

	mock.ExpectQuery("SELECT document_id FROM message_document_scopes").
		WithArgs(messageID).
		WillReturnRows(rows)

	ids, err := store.GetByMessage(ctx, messageID)
	require.NoError(t, err)
	require.Len(t, ids, 2)
	require.Equal(t, docID1, ids[0])
	require.Equal(t, docID2, ids[1])
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestDocumentScopeStore_GetByMessage_Empty(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &DocumentScopeStore{pool: mock}
	ctx := context.Background()

	messageID := uuid.New()

	rows := pgxmock.NewRows([]string{"document_id"})

	mock.ExpectQuery("SELECT document_id FROM message_document_scopes").
		WithArgs(messageID).
		WillReturnRows(rows)

	ids, err := store.GetByMessage(ctx, messageID)
	require.NoError(t, err)
	require.Len(t, ids, 0)
	require.NoError(t, mock.ExpectationsWereMet())
}
