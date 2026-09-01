package auth

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrStepUpInvalid is returned when a state is unknown, expired, already
// consumed, or the fresh identity does not match. Fails closed.
var ErrStepUpInvalid = errors.New("invalid or expired step-up state")

// memorySessionRefresher is a narrow interface for session freshness updates.
// Required to fail closed if the session store cannot update freshness.
type memorySessionRefresher interface {
	Get(ctx context.Context, id string) (*SessionData, bool)
	UpdateStepUpFreshness(id string, stepUpAt time.Time, acr string) bool
}

type StepUpStore interface {
	// Begin persists a single-use state bound to sessionID + expectedSub with a TTL.
	Begin(ctx context.Context, state, sessionID, expectedSub, returnTo string, ttl time.Duration) error
	// Complete atomically consumes the state and refreshes the session's freshness
	// iff freshSub == expectedSub == session.UserSub. Returns the validated return_to.
	Complete(ctx context.Context, state, freshSub string, authTime time.Time, acr string) (string, error)
}

type memStepUpRecord struct {
	sessionID, expectedSub, returnTo string
	expiresAt                        time.Time
}

// MemoryStepUpStore backs step-up in dev/memory mode.
type MemoryStepUpStore struct {
	mu       sync.Mutex
	records  map[string]memStepUpRecord
	sessions memorySessionRefresher
}

func NewMemoryStepUpStore(sessions memorySessionRefresher) *MemoryStepUpStore {
	return &MemoryStepUpStore{records: map[string]memStepUpRecord{}, sessions: sessions}
}

func (m *MemoryStepUpStore) Begin(_ context.Context, state, sessionID, expectedSub, returnTo string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Opportunistic reap of expired records (sole cleanup mechanism).
	now := time.Now()
	for k, v := range m.records {
		if v.expiresAt.Before(now) {
			delete(m.records, k)
		}
	}
	// TM-034: bound outstanding states to one per session. Delete any existing
	// state for this session before inserting so a burst of Begin calls cannot
	// accumulate rows; only the latest state is valid.
	for k, v := range m.records {
		if v.sessionID == sessionID {
			delete(m.records, k)
		}
	}
	m.records[state] = memStepUpRecord{sessionID: sessionID, expectedSub: expectedSub, returnTo: returnTo, expiresAt: now.Add(ttl)}
	return nil
}

func (m *MemoryStepUpStore) Complete(ctx context.Context, state, freshSub string, authTime time.Time, acr string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Read and validate record (holding step-up lock throughout)
	rec, ok := m.records[state]
	if !ok || rec.expiresAt.Before(time.Now()) {
		// Not found or expired: don't delete, leave for opportunistic reap in Begin
		return "", ErrStepUpInvalid
	}

	// Check expectedSub match before consuming
	if rec.expectedSub != freshSub {
		return "", ErrStepUpInvalid
	}

	// Verify session and identity (session store lock is acquired inside Get/UpdateStepUpFreshness)
	// Lock ordering: step-up lock (held now) → session store lock (acquired inside these calls)
	// is safe; session store never takes the step-up lock.
	sess, ok := m.sessions.Get(ctx, rec.sessionID)
	if !ok || sess.UserSub != freshSub {
		return "", ErrStepUpInvalid
	}

	// Atomically record the completed step-up (StepUpAt, NOT AuthTime) via the
	// session store's lock (fail closed). TM-033: only this path sets StepUpAt.
	if !m.sessions.UpdateStepUpFreshness(rec.sessionID, authTime, acr) {
		return "", ErrStepUpInvalid
	}

	// Only on full success: delete the consumed state (single-use)
	// Still holding the step-up lock, so this is atomic with validation above.
	delete(m.records, state)

	return rec.returnTo, nil
}

// Compile-time assertion to ensure MemoryStepUpStore satisfies StepUpStore interface.
var _ StepUpStore = (*MemoryStepUpStore)(nil)
