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
	// TM-033: Complete records StepUpAt, NOT AuthTime.
	assert.True(t, s.StepUpAt.Equal(fresh))
	assert.True(t, s.AuthTime.Equal(time.Unix(1, 0)), "AuthTime must be left untouched by step-up")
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
	assert.True(t, before.StepUpAt.Equal(after.StepUpAt), "session step-up freshness must be unchanged")
	assert.True(t, after.StepUpAt.IsZero(), "no step-up may be recorded on a denied Complete")
}

func TestMemoryStepUp_Expired(t *testing.T) {
	store, _, sid := newMemStepUp(t)
	require.NoError(t, store.Begin(context.Background(), "st-x", sid, "sub-1", "/", -time.Second)) // already expired
	_, err := store.Complete(context.Background(), "st-x", "sub-1", time.Now(), "1")
	assert.Error(t, err)
}

func TestMemoryStepUp_UpdateStepUpFreshness(t *testing.T) {
	// Verify that Complete records StepUpAt (the distinct step-up marker, TM-033)
	// via the concurrency-safe UpdateStepUpFreshness path — and leaves AuthTime alone.
	store, sessions, sid := newMemStepUp(t)
	require.NoError(t, store.Begin(context.Background(), "st-1", sid, "sub-1", "/admin", time.Minute))

	originalTime := time.Unix(1, 0)
	s, ok := sessions.Get(context.Background(), sid)
	require.True(t, ok)
	require.True(t, s.AuthTime.Equal(originalTime), "session should start with original AuthTime")
	require.True(t, s.StepUpAt.IsZero(), "session should start with no step-up recorded")

	// Complete the step-up
	freshTime := time.Now()
	rt, err := store.Complete(context.Background(), "st-1", "sub-1", freshTime, "password")
	require.NoError(t, err)
	assert.Equal(t, "/admin", rt)

	// Verify StepUpAt was updated atomically; AuthTime remains untouched.
	s, ok = sessions.Get(context.Background(), sid)
	require.True(t, ok)
	assert.True(t, s.StepUpAt.Equal(freshTime), "StepUpAt should be updated to fresh time")
	assert.True(t, s.AuthTime.Equal(originalTime), "AuthTime must NOT be changed by step-up")
	assert.Equal(t, "password", s.Acr)
}

func TestMemoryStepUp_Begin_ReplacesPriorSessionState(t *testing.T) {
	// TM-034: a second Begin for the same session replaces the first, so only the
	// latest state is valid (the first can no longer be completed).
	store, _, sid := newMemStepUp(t)
	require.NoError(t, store.Begin(context.Background(), "st-1", sid, "sub-1", "/admin", time.Minute))
	require.NoError(t, store.Begin(context.Background(), "st-2", sid, "sub-1", "/admin", time.Minute))

	// The superseded state must be gone.
	_, err := store.Complete(context.Background(), "st-1", "sub-1", time.Now(), "1")
	require.ErrorIs(t, err, ErrStepUpInvalid, "first state must be replaced by the second Begin")

	// The latest state still works.
	rt, err := store.Complete(context.Background(), "st-2", "sub-1", time.Now(), "1")
	require.NoError(t, err)
	assert.Equal(t, "/admin", rt)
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

	// Verify the session step-up was recorded exactly once with the freshTime
	sess, ok := sessions.Get(context.Background(), sid)
	require.True(t, ok)
	require.True(t, sess.StepUpAt.Equal(freshTime), "session step-up should be recorded exactly once")
	require.True(t, sess.AuthTime.Equal(time.Unix(1, 0)), "AuthTime must be left untouched")
	require.Equal(t, acr, sess.Acr)
}
