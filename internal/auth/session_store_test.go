package auth

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSessionStoreInterface(t *testing.T) {
	t.Run("MemorySessionStore implements interface", func(t *testing.T) {
		var _ SessionStoreInterface = (*MemorySessionStore)(nil)
	})

	t.Run("PostgresSessionStore implements interface", func(t *testing.T) {
		var _ SessionStoreInterface = (*PostgresSessionStore)(nil)
	})
}

func TestMemorySessionStore(t *testing.T) {
	ctx := context.Background()
	store := NewMemorySessionStore()

	t.Run("creates and retrieves session", func(t *testing.T) {
		data := &SessionData{
			UserSub:     "user-123",
			Email:       "test@example.com",
			DisplayName: "Test User",
			Groups:      []string{"engineering"},
		}

		id, err := store.Create(ctx, data)
		require.NoError(t, err)
		assert.NotEmpty(t, id)

		retrieved, ok := store.Get(ctx, id)
		require.True(t, ok)
		assert.Equal(t, data.UserSub, retrieved.UserSub)
		assert.Equal(t, data.Email, retrieved.Email)
	})

	t.Run("deletes session", func(t *testing.T) {
		data := &SessionData{UserSub: "user-456"}
		id, _ := store.Create(ctx, data)

		store.Delete(ctx, id)

		_, ok := store.Get(ctx, id)
		assert.False(t, ok)
	})

	t.Run("returns false for expired session", func(t *testing.T) {
		data := &SessionData{
			UserSub:   "user-789",
			CreatedAt: time.Now().Add(-20 * time.Minute), // Expired (15min max)
		}
		// Manually insert expired session for testing
		store.mu.Lock()
		store.sessions["expired-id"] = data
		store.mu.Unlock()

		_, ok := store.Get(ctx, "expired-id")
		assert.False(t, ok, "expired session should return false")
	})
}
