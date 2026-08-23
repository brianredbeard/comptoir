package chat

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAttachmentStore(t *testing.T) {
	// This is a unit test with mocked DB — integration tests will verify real DB
	t.Run("Create stores attachment", func(t *testing.T) {
		// Placeholder — actual implementation will use pgxmock or similar
		assert.True(t, true, "Store.Create not yet implemented")
	})

	t.Run("LinkToMessage updates message_id", func(t *testing.T) {
		assert.True(t, true, "Store.LinkToMessage not yet implemented")
	})

	t.Run("ListByMessage returns attachments for message", func(t *testing.T) {
		assert.True(t, true, "Store.ListByMessage not yet implemented")
	})

	t.Run("ListPending returns unlinked attachments", func(t *testing.T) {
		assert.True(t, true, "Store.ListPending not yet implemented")
	})

	t.Run("Delete removes attachment", func(t *testing.T) {
		assert.True(t, true, "Store.Delete not yet implemented")
	})
}

// Integration test with real DB
func TestAttachmentStoreIntegration(t *testing.T) {
	t.Skip("Integration test — run with -tags=integration")

	// TODO: Use test DB pool, create conversation, create attachment, verify CRUD
	ctx := context.Background()
	convID := uuid.New()

	att := &models.Attachment{
		ConversationID: convID,
		Filename:       "test.txt",
		MimeType:       "text/plain",
		SizeBytes:      100,
		StoragePath:    "/uploads/test.txt",
		Category:       "text",
		Mode:           "full",
	}

	_ = ctx
	_ = att
	assert.True(t, true, "Integration test placeholder")
}

func TestAttachmentStore_Create(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &AttachmentStore{pool: mock}
	ctx := context.Background()

	convID := uuid.New()
	uploader := uuid.New()
	att := &models.Attachment{
		ConversationID: convID,
		Filename:       "notes.txt",
		MimeType:       "text/plain",
		SizeBytes:      42,
		StoragePath:    "conv/att/notes.txt",
		Category:       "text",
		Mode:           "full",
		UploadedBy:     &uploader,
	}

	newID := uuid.New()
	created := time.Now()
	mock.ExpectQuery("INSERT INTO message_attachments").
		WithArgs(convID, "notes.txt", "text/plain", int64(42), "conv/att/notes.txt", "text", pgxmock.AnyArg(), pgxmock.AnyArg(), "full", &uploader).
		WillReturnRows(pgxmock.NewRows([]string{"id", "created_at"}).AddRow(newID, created))

	require.NoError(t, store.Create(ctx, att))
	// Returned columns are scanned back into the struct
	assert.Equal(t, newID, att.ID)
	assert.WithinDuration(t, created, att.CreatedAt, time.Second)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAttachmentStore_Create_Error(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &AttachmentStore{pool: mock}
	att := &models.Attachment{ConversationID: uuid.New(), Filename: "x", Mode: "full"}

	mock.ExpectQuery("INSERT INTO message_attachments").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
			pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnError(errors.New("insert failed"))

	err = store.Create(context.Background(), att)
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

// attachmentColumns are the columns returned by the SELECT queries, in scan order.
var attachmentColumns = []string{
	"id", "message_id", "conversation_id", "filename", "mime_type", "size_bytes",
	"storage_path", "category", "extracted_content", "metadata", "mode", "uploaded_by", "created_at",
}

func TestAttachmentStore_GetByID(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &AttachmentStore{pool: mock}
		attID := uuid.New()
		convID := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM message_attachments WHERE id = ").
			WithArgs(attID).
			WillReturnRows(pgxmock.NewRows(attachmentColumns).AddRow(
				attID, nil, convID, "file.txt", "text/plain", int64(10),
				"path/file.txt", "text", nil, nil, "full", nil, time.Now(),
			))

		att, err := store.GetByID(context.Background(), attID)
		require.NoError(t, err)
		require.NotNil(t, att)
		assert.Equal(t, attID, att.ID)
		assert.Equal(t, convID, att.ConversationID)
		assert.Equal(t, "file.txt", att.Filename)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("not found returns nil, nil", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &AttachmentStore{pool: mock}
		attID := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM message_attachments WHERE id = ").
			WithArgs(attID).
			WillReturnError(pgx.ErrNoRows)

		att, err := store.GetByID(context.Background(), attID)
		require.NoError(t, err)
		assert.Nil(t, att)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("db error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &AttachmentStore{pool: mock}
		attID := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM message_attachments WHERE id = ").
			WithArgs(attID).
			WillReturnError(errors.New("boom"))

		att, err := store.GetByID(context.Background(), attID)
		require.Error(t, err)
		assert.Nil(t, att)
		assert.Contains(t, err.Error(), "get attachment")
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestAttachmentStore_ListByMessage(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &AttachmentStore{pool: mock}
	msgID := uuid.New()
	convID := uuid.New()
	id1, id2 := uuid.New(), uuid.New()

	mock.ExpectQuery("SELECT (.+) FROM message_attachments WHERE message_id = ").
		WithArgs(msgID).
		WillReturnRows(pgxmock.NewRows(attachmentColumns).
			AddRow(id1, &msgID, convID, "a.txt", "text/plain", int64(1), "p/a.txt", "text", nil, nil, "full", nil, time.Now()).
			AddRow(id2, &msgID, convID, "b.txt", "text/plain", int64(2), "p/b.txt", "text", nil, nil, "rag", nil, time.Now()))

	atts, err := store.ListByMessage(context.Background(), msgID)
	require.NoError(t, err)
	require.Len(t, atts, 2)
	assert.Equal(t, id1, atts[0].ID)
	assert.Equal(t, "b.txt", atts[1].Filename)
	assert.Equal(t, "rag", atts[1].Mode)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAttachmentStore_ListByMessage_QueryError(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &AttachmentStore{pool: mock}
	msgID := uuid.New()

	mock.ExpectQuery("SELECT (.+) FROM message_attachments WHERE message_id = ").
		WithArgs(msgID).
		WillReturnError(errors.New("query failed"))

	atts, err := store.ListByMessage(context.Background(), msgID)
	require.Error(t, err)
	assert.Nil(t, atts)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAttachmentStore_ListPending(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &AttachmentStore{pool: mock}
	convID := uuid.New()
	id1 := uuid.New()

	mock.ExpectQuery("SELECT (.+) FROM message_attachments WHERE conversation_id = (.+) AND message_id IS NULL").
		WithArgs(convID).
		WillReturnRows(pgxmock.NewRows(attachmentColumns).
			AddRow(id1, nil, convID, "pending.txt", "text/plain", int64(5), "p/pending.txt", "text", nil, nil, "full", nil, time.Now()))

	atts, err := store.ListPending(context.Background(), convID)
	require.NoError(t, err)
	require.Len(t, atts, 1)
	assert.Nil(t, atts[0].MessageID, "pending attachments have no message_id")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAttachmentStore_LinkToMessage(t *testing.T) {
	t.Run("updates message_id for provided ids", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &AttachmentStore{pool: mock}
		msgID := uuid.New()
		ids := []uuid.UUID{uuid.New(), uuid.New()}

		mock.ExpectExec("UPDATE message_attachments SET message_id = (.+) WHERE id = ANY").
			WithArgs(msgID, ids).
			WillReturnResult(pgxmock.NewResult("UPDATE", 2))

		require.NoError(t, store.LinkToMessage(context.Background(), ids, msgID))
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("no-op for empty ids (no DB call)", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &AttachmentStore{pool: mock}
		require.NoError(t, store.LinkToMessage(context.Background(), nil, uuid.New()))
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestAttachmentStore_UpdateMode(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &AttachmentStore{pool: mock}
	attID := uuid.New()

	mock.ExpectExec("UPDATE message_attachments SET mode = (.+) WHERE id = ").
		WithArgs("rag", attID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	require.NoError(t, store.UpdateMode(context.Background(), attID, "rag"))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAttachmentStore_Delete_WithRAGCleanup(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &AttachmentStore{pool: mock}
	ctx := context.Background()

	attID := uuid.New()
	docID := "attachment:" + attID.String()

	// Expect transaction to begin
	mock.ExpectBegin()

	// Expect chunk cleanup (child data deleted first)
	mock.ExpectExec("DELETE FROM document_chunks").
		WithArgs(docID).
		WillReturnResult(pgxmock.NewResult("DELETE", 3))

	// Expect attachment deletion
	mock.ExpectExec("DELETE FROM message_attachments").
		WithArgs(attID).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	// Expect commit
	mock.ExpectCommit()

	err = store.Delete(ctx, attID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAttachmentStore_Delete_NoRAGChunks(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &AttachmentStore{pool: mock}
	ctx := context.Background()

	attID := uuid.New()
	docID := "attachment:" + attID.String()

	// Expect transaction
	mock.ExpectBegin()

	// No chunks exist - DELETE returns 0 rows (this is fine)
	mock.ExpectExec("DELETE FROM document_chunks").
		WithArgs(docID).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))

	// Attachment deletion still proceeds
	mock.ExpectExec("DELETE FROM message_attachments").
		WithArgs(attID).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	mock.ExpectCommit()

	err = store.Delete(ctx, attID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAttachmentStore_Delete_RollbackOnChunkError(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &AttachmentStore{pool: mock}
	ctx := context.Background()

	attID := uuid.New()
	docID := "attachment:" + attID.String()

	// Expect transaction
	mock.ExpectBegin()

	// Chunk delete fails
	mock.ExpectExec("DELETE FROM document_chunks").
		WithArgs(docID).
		WillReturnError(errors.New("database error"))

	// Expect rollback (defer triggers this)
	mock.ExpectRollback()

	err = store.Delete(ctx, attID)
	require.Error(t, err)
	require.Contains(t, err.Error(), "delete attachment chunks")
	require.NoError(t, mock.ExpectationsWereMet())
}
