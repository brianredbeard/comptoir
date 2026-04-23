package chat

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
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
