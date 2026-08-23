package chat

import (
	"context"
	"encoding/json"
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

// messageColumns are the columns returned by message SELECT queries, in scan order.
var messageColumns = []string{
	"id", "conversation_id", "role", "content", "token_count",
	"model_id", "tool_calls", "parent_id", "created_at",
}

func TestMessageStore_Create(t *testing.T) {
	t.Run("inserts and scans id/created_at", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &MessageStore{pool: mock}
		tokens := 12
		parent := uuid.New()
		msg := &models.Message{
			ConversationID: uuid.New(),
			Role:           "user",
			Content:        "hello",
			TokenCount:     &tokens,
			ModelID:        "openai/gpt-4",
			ToolCalls:      json.RawMessage(`[]`),
			ParentID:       &parent,
		}

		newID := uuid.New()
		created := time.Now()
		mock.ExpectQuery("INSERT INTO messages").
			WithArgs(msg.ConversationID, "user", "hello", &tokens, "openai/gpt-4", msg.ToolCalls, &parent).
			WillReturnRows(pgxmock.NewRows([]string{"id", "created_at"}).AddRow(newID, created))

		require.NoError(t, store.Create(context.Background(), msg))
		assert.Equal(t, newID, msg.ID)
		assert.WithinDuration(t, created, msg.CreatedAt, time.Second)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("propagates insert error", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &MessageStore{pool: mock}
		msg := &models.Message{ConversationID: uuid.New(), Role: "user", Content: "x"}

		mock.ExpectQuery("INSERT INTO messages").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnError(errors.New("insert failed"))

		require.Error(t, store.Create(context.Background(), msg))
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestMessageStore_ListByConversation(t *testing.T) {
	t.Run("returns non-deleted messages with default limit", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &MessageStore{pool: mock}
		convID := uuid.New()
		id1, id2 := uuid.New(), uuid.New()
		tokens := 5

		mock.ExpectQuery("SELECT (.+) FROM messages WHERE conversation_id = (.+) AND deleted_at IS NULL").
			WithArgs(convID, 100).
			WillReturnRows(pgxmock.NewRows(messageColumns).
				AddRow(id1, convID, "user", "hi", &tokens, "m", json.RawMessage(`[]`), nil, time.Now()).
				AddRow(id2, convID, "assistant", "yo", nil, "m", nil, nil, time.Now()))

		msgs, err := store.ListByConversation(context.Background(), convID, nil, 0)
		require.NoError(t, err)
		require.Len(t, msgs, 2)
		assert.Equal(t, "user", msgs[0].Role)
		assert.Equal(t, "assistant", msgs[1].Role)
		require.NotNil(t, msgs[0].TokenCount)
		assert.Equal(t, 5, *msgs[0].TokenCount)
		assert.Nil(t, msgs[1].TokenCount)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("clamps over-large limit to 100", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &MessageStore{pool: mock}
		convID := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM messages WHERE conversation_id = ").
			WithArgs(convID, 100).
			WillReturnRows(pgxmock.NewRows(messageColumns))

		msgs, err := store.ListByConversation(context.Background(), convID, nil, 5000)
		require.NoError(t, err)
		assert.Empty(t, msgs)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("query error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &MessageStore{pool: mock}
		convID := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM messages WHERE conversation_id = ").
			WithArgs(convID, 100).
			WillReturnError(errors.New("boom"))

		msgs, err := store.ListByConversation(context.Background(), convID, nil, 0)
		require.Error(t, err)
		assert.Nil(t, msgs)
		assert.Contains(t, err.Error(), "list messages")
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("scan error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &MessageStore{pool: mock}
		convID := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM messages WHERE conversation_id = ").
			WithArgs(convID, 100).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(uuid.New()))

		msgs, err := store.ListByConversation(context.Background(), convID, nil, 0)
		require.Error(t, err)
		assert.Nil(t, msgs)
		assert.Contains(t, err.Error(), "scan message")
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestMessageStore_BelongsToConversation(t *testing.T) {
	t.Run("true when conversation matches", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &MessageStore{pool: mock}
		msgID := uuid.New()
		convID := uuid.New()

		mock.ExpectQuery("SELECT conversation_id FROM messages WHERE id = ").
			WithArgs(msgID).
			WillReturnRows(pgxmock.NewRows([]string{"conversation_id"}).AddRow(convID))

		ok, err := store.BelongsToConversation(context.Background(), msgID, convID)
		require.NoError(t, err)
		assert.True(t, ok)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("false when conversation differs", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &MessageStore{pool: mock}
		msgID := uuid.New()

		mock.ExpectQuery("SELECT conversation_id FROM messages WHERE id = ").
			WithArgs(msgID).
			WillReturnRows(pgxmock.NewRows([]string{"conversation_id"}).AddRow(uuid.New()))

		ok, err := store.BelongsToConversation(context.Background(), msgID, uuid.New())
		require.NoError(t, err)
		assert.False(t, ok)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("propagates error (e.g. no rows)", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &MessageStore{pool: mock}
		msgID := uuid.New()

		mock.ExpectQuery("SELECT conversation_id FROM messages WHERE id = ").
			WithArgs(msgID).
			WillReturnError(pgx.ErrNoRows)

		ok, err := store.BelongsToConversation(context.Background(), msgID, uuid.New())
		require.Error(t, err)
		assert.False(t, ok)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestMessageStore_SoftDelete(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &MessageStore{pool: mock}
	id := uuid.New()

	mock.ExpectExec("UPDATE messages SET deleted_at = NOW\\(\\) WHERE id = ").
		WithArgs(id).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	require.NoError(t, store.SoftDelete(context.Background(), id))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestMessageStore_GetConversationUsage(t *testing.T) {
	t.Run("returns summed token count", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &MessageStore{pool: mock}
		convID := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM messages WHERE conversation_id = (.+) AND deleted_at IS NULL").
			WithArgs(convID).
			WillReturnRows(pgxmock.NewRows([]string{"total"}).AddRow(1234))

		total, err := store.GetConversationUsage(context.Background(), convID)
		require.NoError(t, err)
		assert.Equal(t, 1234, total)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("propagates error", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &MessageStore{pool: mock}
		convID := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM messages WHERE conversation_id = ").
			WithArgs(convID).
			WillReturnError(errors.New("boom"))

		total, err := store.GetConversationUsage(context.Background(), convID)
		require.Error(t, err)
		assert.Zero(t, total)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestMessageStore_ListDeletedMessages(t *testing.T) {
	t.Run("returns count and paginated results", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &MessageStore{pool: mock}
		msgID := uuid.New()
		convID := uuid.New()
		modelID := "openai/gpt-4"

		mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM messages WHERE deleted_at IS NOT NULL").
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(7))

		mock.ExpectQuery("SELECT (.+) FROM messages m LEFT JOIN conversations c (.+) WHERE m.deleted_at IS NOT NULL").
			WithArgs(10, 20).
			WillReturnRows(pgxmock.NewRows([]string{
				"id", "conversation_id", "title", "role", "content", "model_id", "deleted_at", "user_email",
			}).AddRow(msgID, convID, "Conv Title", "user", "secret", &modelID, "2026-01-02T03:04:05Z", ""))

		results, total, err := store.ListDeletedMessages(context.Background(), 10, 20)
		require.NoError(t, err)
		assert.Equal(t, 7, total)
		require.Len(t, results, 1)
		assert.Equal(t, msgID, results[0].ID)
		assert.Equal(t, convID, results[0].ConversationID)
		assert.Equal(t, "Conv Title", results[0].ConversationTitle)
		assert.Equal(t, "user", results[0].Role)
		require.NotNil(t, results[0].ModelID)
		assert.Equal(t, modelID, *results[0].ModelID)
		assert.Equal(t, "2026-01-02T03:04:05Z", results[0].DeletedAt)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("count error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &MessageStore{pool: mock}

		mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM messages WHERE deleted_at IS NOT NULL").
			WillReturnError(errors.New("boom"))

		results, total, err := store.ListDeletedMessages(context.Background(), 10, 0)
		require.Error(t, err)
		assert.Nil(t, results)
		assert.Zero(t, total)
		assert.Contains(t, err.Error(), "count deleted messages")
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("list query error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &MessageStore{pool: mock}

		mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM messages WHERE deleted_at IS NOT NULL").
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(1))
		mock.ExpectQuery("SELECT (.+) FROM messages m LEFT JOIN conversations c").
			WithArgs(10, 0).
			WillReturnError(errors.New("boom"))

		results, total, err := store.ListDeletedMessages(context.Background(), 10, 0)
		require.Error(t, err)
		assert.Nil(t, results)
		assert.Zero(t, total)
		assert.Contains(t, err.Error(), "list deleted messages")
		require.NoError(t, mock.ExpectationsWereMet())
	})
}
