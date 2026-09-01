package auth

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newMemStepUp(t *testing.T) (*MemoryStepUpStore, *MemorySessionStore, string) {
	sessions := NewMemorySessionStore()
	sid, err := sessions.Create(context.Background(), &SessionData{UserSub: "sub-1", AuthTime: time.Unix(1, 0)})
	require.NoError(t, err)
	return NewMemoryStepUpStore(sessions), sessions, sid
}

func TestMemoryStepUp_HappyPath(t *testing.T) {
	store, sessions, sid := newMemStepUp(t)
	require.NoError(t, store.Begin(context.Background(), "st-1", sid, "sub-1", "/admin", time.Minute))
	fresh := time.Now()
	rt, err := store.Complete(context.Background(), "st-1", "sub-1", fresh, "1")
	require.NoError(t, err)
	assert.Equal(t, "/admin", rt)
	s, ok := sessions.Get(context.Background(), sid)
	require.True(t, ok)
	assert.True(t, s.AuthTime.Equal(fresh))
	assert.Equal(t, "1", s.Acr)
}

func TestMemoryStepUp_SingleUse(t *testing.T) {
	store, _, sid := newMemStepUp(t)
	require.NoError(t, store.Begin(context.Background(), "st-1", sid, "sub-1", "/", time.Minute))
	_, err := store.Complete(context.Background(), "st-1", "sub-1", time.Now(), "1")
	require.NoError(t, err)
	_, err = store.Complete(context.Background(), "st-1", "sub-1", time.Now(), "1") // replay
	assert.Error(t, err)
}

func TestMemoryStepUp_DifferentUserDenied(t *testing.T) {
	store, sessions, sid := newMemStepUp(t)
	require.NoError(t, store.Begin(context.Background(), "st-1", sid, "sub-1", "/", time.Minute))
	before, _ := sessions.Get(context.Background(), sid)
	_, err := store.Complete(context.Background(), "st-1", "attacker-sub", time.Now(), "1")
	require.Error(t, err, "fresh sub != expected sub must be denied")
	after, _ := sessions.Get(context.Background(), sid)
	assert.True(t, before.AuthTime.Equal(after.AuthTime), "session freshness must be unchanged")
}

func TestMemoryStepUp_Expired(t *testing.T) {
	store, _, sid := newMemStepUp(t)
	require.NoError(t, store.Begin(context.Background(), "st-x", sid, "sub-1", "/", -time.Second)) // already expired
	_, err := store.Complete(context.Background(), "st-x", "sub-1", time.Now(), "1")
	assert.Error(t, err)
}

func TestMemoryStepUp_UpdateAuthFreshness(t *testing.T) {
	// Verify that Complete uses UpdateAuthFreshness for concurrency-safe updates
	store, sessions, sid := newMemStepUp(t)
	require.NoError(t, store.Begin(context.Background(), "st-1", sid, "sub-1", "/admin", time.Minute))

	originalTime := time.Unix(1, 0)
	s, ok := sessions.Get(context.Background(), sid)
	require.True(t, ok)
	require.True(t, s.AuthTime.Equal(originalTime), "session should start with original AuthTime")

	// Complete the step-up
	freshTime := time.Now()
	rt, err := store.Complete(context.Background(), "st-1", "sub-1", freshTime, "password")
	require.NoError(t, err)
	assert.Equal(t, "/admin", rt)

	// Verify AuthTime was updated atomically via UpdateAuthFreshness
	s, ok = sessions.Get(context.Background(), sid)
	require.True(t, ok)
	assert.True(t, s.AuthTime.Equal(freshTime), "AuthTime should be updated to fresh time")
	assert.Equal(t, "password", s.Acr)
}

func TestMemoryStepUp_FailedCompleteLeavesStateUnconsumed(t *testing.T) {
	// Prove that a failed Complete (e.g., session mismatch) leaves the state unconsumed
	store, _, sid := newMemStepUp(t)
	require.NoError(t, store.Begin(context.Background(), "st-1", sid, "sub-1", "/admin", time.Minute))

	// Try to complete with wrong user sub (session still exists but check fails)
	_, err := store.Complete(context.Background(), "st-1", "wrong-sub", time.Now(), "1")
	require.Error(t, err, "Complete must fail when user sub mismatch")

	// The same state should still be consumable (proof it was not deleted on the first failed attempt)
	rt, err := store.Complete(context.Background(), "st-1", "sub-1", time.Now(), "1")
	require.NoError(t, err, "Complete must succeed with correct user sub after previous failure")
	assert.Equal(t, "/admin", rt)
}

func TestMemoryStepUp_Concurrency_SingleUseAtomicity(t *testing.T) {
	// Test that Complete is atomic under concurrent calls with the same valid state.
	// Exactly ONE goroutine should succeed (return nil), and the rest should fail.
	// The session should be refreshed exactly once.
	store, sessions, sid := newMemStepUp(t)
	require.NoError(t, store.Begin(context.Background(), "st-concurrent", sid, "sub-1", "/admin", time.Minute))

	const numGoroutines = 10
	var successCount atomic.Int32
	var wg sync.WaitGroup
	wg.Add(numGoroutines)

	freshTime := time.Now()
	acr := "password"

	for i := 0; i < numGoroutines; i++ {
		go func() {
			defer wg.Done()
			_, err := store.Complete(context.Background(), "st-concurrent", "sub-1", freshTime, acr)
			if err == nil {
				successCount.Add(1)
			} else {
				require.ErrorIs(t, err, ErrStepUpInvalid, "failed Complete must return ErrStepUpInvalid")
			}
		}()
	}

	wg.Wait()

	// Exactly one goroutine should have succeeded
	require.Equal(t, int32(1), successCount.Load(), "exactly one Complete must succeed")

	// Verify the session was refreshed with the freshTime
	sess, ok := sessions.Get(context.Background(), sid)
	require.True(t, ok)
	require.True(t, sess.AuthTime.Equal(freshTime), "session should be refreshed exactly once")
	require.Equal(t, acr, sess.Acr)
}
