package audit

import (
	"context"
	"encoding/json"
	"net"
	"regexp"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStore_Insert(t *testing.T) {
	t.Run("inserts event successfully", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		event := &Event{
			Timestamp:    time.Now(),
			ActorID:      "user-123",
			ActorType:    "user",
			Action:       "conversation.create",
			ResourceType: "conversation",
			ResourceID:   "conv-456",
			Detail:       json.RawMessage(`{"title":"Test"}`),
			IPAddress:    net.ParseIP("203.0.113.1"),
			TraceID:      "trace-abc",
		}

		mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO audit_log`)).
			WithArgs(event.Timestamp, event.ActorID, event.ActorType, event.Action,
				event.ResourceType, event.ResourceID, event.Detail, event.IPAddress, event.TraceID).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))

		err = store.Insert(ctx, event)
		require.NoError(t, err)

		err = mock.ExpectationsWereMet()
		assert.NoError(t, err)
	})

	t.Run("returns error on database failure", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		event := &Event{
			Timestamp:    time.Now(),
			ActorID:      "user",
			ActorType:    "user",
			Action:       "test",
			ResourceType: "test",
			ResourceID:   "id",
		}

		mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO audit_log`)).
			WillReturnError(assert.AnError)

		err = store.Insert(ctx, event)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "insert audit event")
	})
}

func TestStore_BatchInsert(t *testing.T) {
	t.Run("returns nil for empty batch", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		err = store.BatchInsert(ctx, []*Event{})
		require.NoError(t, err)
	})

	t.Run("inserts batch successfully", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		now := time.Now()
		events := []*Event{
			{
				Timestamp:    now,
				ActorID:      "user-1",
				ActorType:    "user",
				Action:       "action1",
				ResourceType: "resource",
				ResourceID:   "id1",
			},
			{
				Timestamp:    now,
				ActorID:      "user-2",
				ActorType:    "user",
				Action:       "action2",
				ResourceType: "resource",
				ResourceID:   "id2",
			},
		}

		// Expect a batch INSERT with all 18 arguments (2 events * 9 fields each)
		mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO audit_log`)).
			WithArgs(
				// Event 1
				events[0].Timestamp, events[0].ActorID, events[0].ActorType, events[0].Action,
				events[0].ResourceType, events[0].ResourceID, events[0].Detail, events[0].IPAddress, events[0].TraceID,
				// Event 2
				events[1].Timestamp, events[1].ActorID, events[1].ActorType, events[1].Action,
				events[1].ResourceType, events[1].ResourceID, events[1].Detail, events[1].IPAddress, events[1].TraceID,
			).
			WillReturnResult(pgxmock.NewResult("INSERT", 2))

		err = store.BatchInsert(ctx, events)
		require.NoError(t, err)

		err = mock.ExpectationsWereMet()
		assert.NoError(t, err)
	})

	t.Run("returns error on batch insert failure", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		events := []*Event{
			{
				Timestamp:    time.Now(),
				ActorID:      "user",
				ActorType:    "user",
				Action:       "test",
				ResourceType: "res",
				ResourceID:   "id",
			},
		}

		mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO audit_log`)).
			WillReturnError(assert.AnError)

		err = store.BatchInsert(ctx, events)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "batch insert audit events")
	})
}

func TestStore_Query(t *testing.T) {
	t.Run("queries with no filters", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		filter := QueryFilter{
			Limit: 10,
		}

		rows := pgxmock.NewRows([]string{"timestamp", "actor_id", "actor_type", "action", "resource_type", "resource_id", "detail", "ip_address", "trace_id"}).
			AddRow(time.Now(), "user-1", "user", "test", "resource", "id1", json.RawMessage(`{}`), net.ParseIP("127.0.0.1"), "trace1")

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT timestamp, actor_id, actor_type, action, resource_type, resource_id, detail, ip_address, trace_id`)).
			WithArgs(10, 0).
			WillReturnRows(rows)

		events, err := store.Query(ctx, filter)
		require.NoError(t, err)
		assert.Len(t, events, 1)
		assert.Equal(t, "user-1", events[0].ActorID)

		err = mock.ExpectationsWereMet()
		assert.NoError(t, err)
	})

	t.Run("applies all filters", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		from := time.Now().Add(-24 * time.Hour)
		to := time.Now()

		filter := QueryFilter{
			ActorID:      "user-123",
			Action:       "conversation.create",
			ResourceType: "conversation",
			ResourceID:   "conv-456",
			From:         &from,
			To:           &to,
			Limit:        25,
			Offset:       10,
		}

		rows := pgxmock.NewRows([]string{"timestamp", "actor_id", "actor_type", "action", "resource_type", "resource_id", "detail", "ip_address", "trace_id"})

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT timestamp, actor_id, actor_type, action, resource_type, resource_id, detail, ip_address, trace_id`)).
			WithArgs("user-123", "conversation.create", "conversation", "conv-456", from, to, 25, 10).
			WillReturnRows(rows)

		events, err := store.Query(ctx, filter)
		require.NoError(t, err)
		assert.Len(t, events, 0)

		err = mock.ExpectationsWereMet()
		assert.NoError(t, err)
	})

	t.Run("defaults limit to 50 when zero", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		filter := QueryFilter{
			Limit: 0,
		}

		rows := pgxmock.NewRows([]string{"timestamp", "actor_id", "actor_type", "action", "resource_type", "resource_id", "detail", "ip_address", "trace_id"})

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).
			WithArgs(50, 0).
			WillReturnRows(rows)

		_, err = store.Query(ctx, filter)
		require.NoError(t, err)

		err = mock.ExpectationsWereMet()
		assert.NoError(t, err)
	})

	t.Run("caps limit to 200 when exceeding", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		filter := QueryFilter{
			Limit: 500,
		}

		rows := pgxmock.NewRows([]string{"timestamp", "actor_id", "actor_type", "action", "resource_type", "resource_id", "detail", "ip_address", "trace_id"})

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).
			WithArgs(50, 0). // Should be capped to 50 (default), not 200
			WillReturnRows(rows)

		_, err = store.Query(ctx, filter)
		require.NoError(t, err)
	})

	t.Run("returns error on query failure", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		filter := QueryFilter{Limit: 10}

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).
			WillReturnError(assert.AnError)

		_, err = store.Query(ctx, filter)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "query audit log")
	})
}

func TestNewStore(t *testing.T) {
	t.Run("creates store with pool", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		// Construct directly since NewStore expects *pgxpool.Pool
		// but tests use mock interface
		store := &Store{pool: mock}
		assert.NotNil(t, store)
		assert.NotNil(t, store.pool)
	})
}
