package documents

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStore_Create(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	wsID := uuid.New()
	userID := uuid.New()
	doc := &models.Document{
		WorkspaceID: wsID,
		Filename:    "test.pdf",
		MimeType:    "application/pdf",
		SizeBytes:   1024,
		Status:      "pending",
		UploadedBy:  &userID,
	}

	docID := uuid.New()
	now := time.Now()

	rows := pgxmock.NewRows([]string{"id", "created_at"}).
		AddRow(docID, now)

	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO documents`)).
		WithArgs(doc.WorkspaceID, doc.Filename, doc.MimeType, doc.SizeBytes, doc.StoragePath, doc.Status, doc.UploadedBy).
		WillReturnRows(rows)

	err = store.Create(ctx, doc)
	require.NoError(t, err)
	assert.Equal(t, docID, doc.ID)

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}

func TestStore_GetByID(t *testing.T) {
	t.Run("returns document", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		id := uuid.New()
		wsID := uuid.New()
		userID := uuid.New()
		now := time.Now()

		rows := pgxmock.NewRows([]string{"id", "workspace_id", "filename", "mime_type", "size_bytes", "storage_path", "status", "chunk_count", "uploaded_by", "created_at"}).
			AddRow(id, wsID, "test.pdf", "application/pdf", int64(1024), "/path", "ready", 5, userID, now)

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, workspace_id, filename`)).
			WithArgs(id).
			WillReturnRows(rows)

		doc, err := store.GetByID(ctx, id)
		require.NoError(t, err)
		assert.NotNil(t, doc)
		assert.Equal(t, "test.pdf", doc.Filename)

		err = mock.ExpectationsWereMet()
		assert.NoError(t, err)
	})

	t.Run("returns nil when not found", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		id := uuid.New()

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, workspace_id, filename`)).
			WithArgs(id).
			WillReturnError(pgx.ErrNoRows)

		doc, err := store.GetByID(ctx, id)
		require.NoError(t, err)
		assert.Nil(t, doc)
	})

	t.Run("returns error on query failure", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		id := uuid.New()

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, workspace_id, filename`)).
			WithArgs(id).
			WillReturnError(assert.AnError)

		doc, err := store.GetByID(ctx, id)
		assert.Error(t, err)
		assert.Nil(t, doc)
	})
}

func TestStore_ListByWorkspace(t *testing.T) {
	t.Run("lists documents successfully", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		wsID := uuid.New()
		user1 := uuid.New()
		user2 := uuid.New()

		rows := pgxmock.NewRows([]string{"id", "workspace_id", "filename", "mime_type", "size_bytes", "storage_path", "status", "chunk_count", "uploaded_by", "created_at"}).
			AddRow(uuid.New(), wsID, "doc1.pdf", "application/pdf", int64(1024), "/path1", "ready", 3, &user1, time.Now()).
			AddRow(uuid.New(), wsID, "doc2.txt", "text/plain", int64(512), "/path2", "pending", 0, &user2, time.Now())

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, workspace_id, filename`)).
			WithArgs(wsID).
			WillReturnRows(rows)

		docs, err := store.ListByWorkspace(ctx, wsID)
		require.NoError(t, err)
		assert.Len(t, docs, 2)
		assert.Equal(t, "doc1.pdf", docs[0].Filename)
		assert.Equal(t, "doc2.txt", docs[1].Filename)

		err = mock.ExpectationsWereMet()
		assert.NoError(t, err)
	})

	t.Run("returns error on query failure", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		wsID := uuid.New()

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, workspace_id, filename`)).
			WithArgs(wsID).
			WillReturnError(assert.AnError)

		docs, err := store.ListByWorkspace(ctx, wsID)
		assert.Error(t, err)
		assert.Nil(t, docs)
	})

	t.Run("returns error on scan failure", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		wsID := uuid.New()

		// Create a row with wrong type to trigger scan error
		rows := pgxmock.NewRows([]string{"id", "workspace_id", "filename", "mime_type", "size_bytes", "storage_path", "status", "chunk_count", "uploaded_by", "created_at"}).
			AddRow("not-a-uuid", wsID, "doc1.pdf", "application/pdf", int64(1024), "/path1", "ready", 3, nil, time.Now()).
			RowError(0, assert.AnError)

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, workspace_id, filename`)).
			WithArgs(wsID).
			WillReturnRows(rows)

		docs, err := store.ListByWorkspace(ctx, wsID)
		assert.Error(t, err)
		assert.Nil(t, docs)
	})
}

func TestStore_UpdateStatus(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	id := uuid.New()

	mock.ExpectExec(regexp.QuoteMeta(`UPDATE documents SET status=$2, chunk_count=$3 WHERE id=$1`)).
		WithArgs(id, "ready", 10).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.UpdateStatus(ctx, id, "ready", 10)
	require.NoError(t, err)

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}

func TestStore_Delete(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	id := uuid.New()

	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM documents WHERE id = $1`)).
		WithArgs(id).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	err = store.Delete(ctx, id)
	require.NoError(t, err)

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}
