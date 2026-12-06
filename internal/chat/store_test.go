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

// conversationColumns are the columns returned by conversation SELECT queries, in scan order.
var conversationColumns = []string{
	"id", "workspace_id", "owner_id", "title", "model_id",
	"system_prompt", "metadata", "created_at", "updated_at",
}

func TestStore_Create(t *testing.T) {
	t.Run("inserts and scans returned columns", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		conv := &models.Conversation{
			OwnerID:      uuid.New(),
			Title:        "My chat",
			ModelID:      "openai/gpt-4",
			SystemPrompt: "be helpful",
			Metadata:     json.RawMessage(`{"a":1}`),
		}

		newID := uuid.New()
		created := time.Now()
		updated := created.Add(time.Second)

		mock.ExpectQuery("INSERT INTO conversations").
			WithArgs(conv.WorkspaceID, conv.OwnerID, "My chat", "openai/gpt-4", "be helpful", conv.Metadata).
			WillReturnRows(pgxmock.NewRows([]string{"id", "created_at", "updated_at"}).
				AddRow(newID, created, updated))

		require.NoError(t, store.Create(context.Background(), conv))
		assert.Equal(t, newID, conv.ID)
		assert.WithinDuration(t, created, conv.CreatedAt, time.Second)
		assert.WithinDuration(t, updated, conv.UpdatedAt, time.Second)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("propagates insert error", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		conv := &models.Conversation{OwnerID: uuid.New(), Title: "x"}

		mock.ExpectQuery("INSERT INTO conversations").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnError(errors.New("insert failed"))

		require.Error(t, store.Create(context.Background(), conv))
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestStore_GetByID(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		id := uuid.New()
		ownerID := uuid.New()
		wsID := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM conversations WHERE id = ").
			WithArgs(id).
			WillReturnRows(pgxmock.NewRows(conversationColumns).AddRow(
				id, &wsID, ownerID, "Title", "model", "prompt",
				json.RawMessage(`{}`), time.Now(), time.Now(),
			))

		conv, err := store.GetByID(context.Background(), id)
		require.NoError(t, err)
		require.NotNil(t, conv)
		assert.Equal(t, id, conv.ID)
		assert.Equal(t, ownerID, conv.OwnerID)
		require.NotNil(t, conv.WorkspaceID)
		assert.Equal(t, wsID, *conv.WorkspaceID)
		assert.Equal(t, "Title", conv.Title)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("no rows returns nil, nil", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		id := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM conversations WHERE id = ").
			WithArgs(id).
			WillReturnError(pgx.ErrNoRows)

		conv, err := store.GetByID(context.Background(), id)
		require.NoError(t, err)
		assert.Nil(t, conv)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("db error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		id := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM conversations WHERE id = ").
			WithArgs(id).
			WillReturnError(errors.New("boom"))

		conv, err := store.GetByID(context.Background(), id)
		require.Error(t, err)
		assert.Nil(t, conv)
		assert.Contains(t, err.Error(), "get conversation")
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestStore_GetByIDs(t *testing.T) {
	t.Run("empty input short-circuits without DB call", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		convs, err := store.GetByIDs(context.Background(), nil)
		require.NoError(t, err)
		assert.Nil(t, convs)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("returns conversations for ids", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ids := []uuid.UUID{uuid.New(), uuid.New()}
		owner := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM conversations WHERE id = ANY").
			WithArgs(ids).
			WillReturnRows(pgxmock.NewRows(conversationColumns).
				AddRow(ids[0], nil, owner, "A", "m1", "", json.RawMessage(`{}`), time.Now(), time.Now()).
				AddRow(ids[1], nil, owner, "B", "m2", "", json.RawMessage(`{}`), time.Now(), time.Now()))

		convs, err := store.GetByIDs(context.Background(), ids)
		require.NoError(t, err)
		require.Len(t, convs, 2)
		assert.Equal(t, "A", convs[0].Title)
		assert.Equal(t, "B", convs[1].Title)
		assert.Nil(t, convs[0].WorkspaceID)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("query error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ids := []uuid.UUID{uuid.New()}

		mock.ExpectQuery("SELECT (.+) FROM conversations WHERE id = ANY").
			WithArgs(ids).
			WillReturnError(errors.New("boom"))

		convs, err := store.GetByIDs(context.Background(), ids)
		require.Error(t, err)
		assert.Nil(t, convs)
		assert.Contains(t, err.Error(), "get conversations by IDs")
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("scan error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ids := []uuid.UUID{uuid.New()}

		// Wrong column count triggers a scan error.
		mock.ExpectQuery("SELECT (.+) FROM conversations WHERE id = ANY").
			WithArgs(ids).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(ids[0]))

		convs, err := store.GetByIDs(context.Background(), ids)
		require.Error(t, err)
		assert.Nil(t, convs)
		assert.Contains(t, err.Error(), "scan conversation")
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestStore_List(t *testing.T) {
	t.Run("filters by owner and clamps default limit", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		owner := uuid.New()

		// limit <= 0 becomes 50
		mock.ExpectQuery("SELECT (.+) FROM conversations WHERE owner_id = (.+) ORDER BY updated_at DESC LIMIT").
			WithArgs(owner, 50).
			WillReturnRows(pgxmock.NewRows(conversationColumns).
				AddRow(uuid.New(), nil, owner, "Only", "m", "", json.RawMessage(`{}`), time.Now(), time.Now()))

		convs, err := store.List(context.Background(), owner, nil, 0)
		require.NoError(t, err)
		require.Len(t, convs, 1)
		assert.Equal(t, owner, convs[0].OwnerID)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("honors explicit in-range limit", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		owner := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM conversations WHERE owner_id = ").
			WithArgs(owner, 10).
			WillReturnRows(pgxmock.NewRows(conversationColumns))

		convs, err := store.List(context.Background(), owner, nil, 10)
		require.NoError(t, err)
		assert.Empty(t, convs)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("query error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		owner := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM conversations WHERE owner_id = ").
			WithArgs(owner, 50).
			WillReturnError(errors.New("boom"))

		convs, err := store.List(context.Background(), owner, nil, 0)
		require.Error(t, err)
		assert.Nil(t, convs)
		assert.Contains(t, err.Error(), "list conversations")
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestStore_UpdateModelID(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	id := uuid.New()

	mock.ExpectExec("UPDATE conversations SET model_id = (.+) WHERE id = ").
		WithArgs(id, "anthropic/claude").
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	require.NoError(t, store.UpdateModelID(context.Background(), id, "anthropic/claude"))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_UpdateTitle(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	id := uuid.New()

	mock.ExpectExec("UPDATE conversations SET title = (.+), updated_at = NOW\\(\\) WHERE id = ").
		WithArgs(id, "New Title").
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	require.NoError(t, store.UpdateTitle(context.Background(), id, "New Title"))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_SetWorkspace(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	convID := uuid.New()
	wsID := uuid.New()

	mock.ExpectExec("UPDATE conversations SET workspace_id = (.+), updated_at = NOW\\(\\) WHERE id = ").
		WithArgs(convID, &wsID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	require.NoError(t, store.SetWorkspace(context.Background(), convID, &wsID))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_DeleteByID(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		id := uuid.New()

		mock.ExpectExec("DELETE FROM conversations WHERE id = ").
			WithArgs(id).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))

		require.NoError(t, store.DeleteByID(context.Background(), id))
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		id := uuid.New()

		mock.ExpectExec("DELETE FROM conversations WHERE id = ").
			WithArgs(id).
			WillReturnError(errors.New("boom"))

		err = store.DeleteByID(context.Background(), id)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "delete conversation")
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestStore_Fork(t *testing.T) {
	t.Run("copies all messages when fromMessageID is nil", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		sourceID := uuid.New()
		newOwner := uuid.New()
		sourceOwner := uuid.New()
		wsID := uuid.New()

		// 1. GetByID(source)
		mock.ExpectQuery("SELECT (.+) FROM conversations WHERE id = ").
			WithArgs(sourceID).
			WillReturnRows(pgxmock.NewRows(conversationColumns).AddRow(
				sourceID, &wsID, sourceOwner, "Original", "model-x", "sys",
				json.RawMessage(`{}`), time.Now(), time.Now(),
			))

		// 2. Create(newConv) — title gets " (fork)" suffix, owner is newOwner
		newConvID := uuid.New()
		mock.ExpectQuery("INSERT INTO conversations").
			WithArgs(pgxmock.AnyArg(), newOwner, "Original (fork)", "model-x", "sys", pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{"id", "created_at", "updated_at"}).
				AddRow(newConvID, time.Now(), time.Now()))

		// 3. Copy all messages
		mock.ExpectExec("INSERT INTO messages (.+) SELECT (.+) FROM messages WHERE conversation_id = ").
			WithArgs(newConvID, sourceID).
			WillReturnResult(pgxmock.NewResult("INSERT", 3))

		conv, count, err := store.Fork(context.Background(), sourceID, newOwner, nil)
		require.NoError(t, err)
		require.NotNil(t, conv)
		assert.Equal(t, newConvID, conv.ID)
		assert.Equal(t, newOwner, conv.OwnerID)
		assert.Equal(t, "Original (fork)", conv.Title)
		assert.Equal(t, 3, count)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("copies up to fromMessageID when provided", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		sourceID := uuid.New()
		newOwner := uuid.New()
		fromMsg := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM conversations WHERE id = ").
			WithArgs(sourceID).
			WillReturnRows(pgxmock.NewRows(conversationColumns).AddRow(
				sourceID, nil, uuid.New(), "Src", "m", "",
				json.RawMessage(`{}`), time.Now(), time.Now(),
			))

		newConvID := uuid.New()
		mock.ExpectQuery("INSERT INTO conversations").
			WithArgs(pgxmock.AnyArg(), newOwner, "Src (fork)", "m", "", pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{"id", "created_at", "updated_at"}).
				AddRow(newConvID, time.Now(), time.Now()))

		// Bounded copy references the fromMessageID in the subquery.
		mock.ExpectExec("INSERT INTO messages (.+) created_at <= (.+) WHERE id = ").
			WithArgs(newConvID, sourceID, &fromMsg).
			WillReturnResult(pgxmock.NewResult("INSERT", 2))

		conv, count, err := store.Fork(context.Background(), sourceID, newOwner, &fromMsg)
		require.NoError(t, err)
		require.NotNil(t, conv)
		assert.Equal(t, 2, count)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("fails when source conversation missing", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		sourceID := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM conversations WHERE id = ").
			WithArgs(sourceID).
			WillReturnError(errors.New("db down"))

		conv, count, err := store.Fork(context.Background(), sourceID, uuid.New(), nil)
		require.Error(t, err)
		assert.Nil(t, conv)
		assert.Zero(t, count)
		assert.Contains(t, err.Error(), "get source conversation")
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("fails when message copy errors", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		sourceID := uuid.New()
		newOwner := uuid.New()

		mock.ExpectQuery("SELECT (.+) FROM conversations WHERE id = ").
			WithArgs(sourceID).
			WillReturnRows(pgxmock.NewRows(conversationColumns).AddRow(
				sourceID, nil, uuid.New(), "Src", "m", "",
				json.RawMessage(`{}`), time.Now(), time.Now(),
			))

		newConvID := uuid.New()
		mock.ExpectQuery("INSERT INTO conversations").
			WithArgs(pgxmock.AnyArg(), newOwner, "Src (fork)", "m", "", pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{"id", "created_at", "updated_at"}).
				AddRow(newConvID, time.Now(), time.Now()))

		mock.ExpectExec("INSERT INTO messages").
			WithArgs(newConvID, sourceID).
			WillReturnError(errors.New("copy boom"))

		conv, count, err := store.Fork(context.Background(), sourceID, newOwner, nil)
		require.Error(t, err)
		assert.Nil(t, conv)
		assert.Zero(t, count)
		assert.Contains(t, err.Error(), "copy messages")
		require.NoError(t, mock.ExpectationsWereMet())
	})
}
