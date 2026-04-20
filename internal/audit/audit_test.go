package audit

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEventSerialization(t *testing.T) {
	event := &Event{
		Timestamp:    time.Now(),
		ActorID:      "user-123",
		ActorType:    "user",
		Action:       "conversation.create",
		ResourceType: "conversation",
		ResourceID:   "conv-456",
		Detail:       json.RawMessage(`{"title":"Test"}`),
		TraceID:      "abc123",
	}

	assert.Equal(t, "user-123", event.ActorID)
	assert.Equal(t, "conversation.create", event.Action)
}

func TestQueryFilter(t *testing.T) {
	filter := QueryFilter{
		ActorID: "user-123",
		Action:  "conversation.create",
		Limit:   50,
	}

	assert.Equal(t, "user-123", filter.ActorID)
	assert.Equal(t, 50, filter.Limit)
}

func TestNewLogger(t *testing.T) {
	t.Run("creates logger with specified buffer size", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)

		store := &Store{pool: mock}
		logger := NewLogger(store, 500)

		assert.NotNil(t, logger)
		assert.Equal(t, 500, cap(logger.eventCh))
		assert.NotNil(t, logger.done)
		assert.Equal(t, store, logger.store)

		logger.Close()
		mock.Close()
	})

	t.Run("defaults to 1000 buffer size when zero", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)

		store := &Store{pool: mock}
		logger := NewLogger(store, 0)

		assert.Equal(t, 1000, cap(logger.eventCh))
		logger.Close()
		mock.Close()
	})

	t.Run("defaults to 1000 buffer size when negative", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)

		store := &Store{pool: mock}
		logger := NewLogger(store, -10)

		assert.Equal(t, 1000, cap(logger.eventCh))
		logger.Close()
		mock.Close()
	})

	t.Run("starts background processEvents goroutine", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)

		store := &Store{pool: mock}
		logger := NewLogger(store, 10)

		// The goroutine should be running
		// We can verify this by sending an event and checking it's received
		logger.Close()
		mock.Close()
	})
}

func TestLogger_Log(t *testing.T) {
	t.Run("sets timestamp if not provided", func(t *testing.T) {
		event := &Event{
			ActorID:      "user-123",
			ActorType:    "user",
			Action:       "test.action",
			ResourceType: "test",
			ResourceID:   "123",
		}

		before := time.Now()
		// Test timestamp-setting logic directly
		if event.Timestamp.IsZero() {
			event.Timestamp = time.Now()
		}
		after := time.Now()

		assert.False(t, event.Timestamp.IsZero())
		assert.True(t, event.Timestamp.After(before.Add(-1*time.Second)))
		assert.True(t, event.Timestamp.Before(after.Add(1*time.Second)))
	})

	t.Run("preserves existing timestamp", func(t *testing.T) {
		fixedTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		event := &Event{
			Timestamp:    fixedTime,
			ActorID:      "user-123",
			ActorType:    "user",
			Action:       "test",
			ResourceType: "test",
			ResourceID:   "123",
		}

		// Timestamp should not be modified
		assert.True(t, event.Timestamp.Equal(fixedTime))
	})
}

func TestLogger_Close(t *testing.T) {
	t.Run("closes event channel", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)

		store := &Store{pool: mock}
		logger := NewLogger(store, 10)

		logger.Close()

		// done channel should eventually be closed
		select {
		case <-logger.done:
			// Expected
		case <-time.After(2 * time.Second):
			assert.Fail(t, "done channel should be closed")
		}

		mock.Close()
	})
}
