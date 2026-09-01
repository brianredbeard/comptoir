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
	sessions SessionStoreInterface
}

func NewMemoryStepUpStore(sessions SessionStoreInterface) *MemoryStepUpStore {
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
	m.records[state] = memStepUpRecord{sessionID: sessionID, expectedSub: expectedSub, returnTo: returnTo, expiresAt: now.Add(ttl)}
	return nil
}

func (m *MemoryStepUpStore) Complete(ctx context.Context, state, freshSub string, authTime time.Time, acr string) (string, error) {
	m.mu.Lock()
	rec, ok := m.records[state]
	if !ok || rec.expiresAt.Before(time.Now()) {
		delete(m.records, state)
		m.mu.Unlock()
		return "", ErrStepUpInvalid
	}
	delete(m.records, state) // single-use consume
	if rec.expectedSub != freshSub {
		m.mu.Unlock()
		return "", ErrStepUpInvalid
	}
	m.mu.Unlock()

	// Verify session and identity without holding the step-up lock
	sess, ok := m.sessions.Get(ctx, rec.sessionID)
	if !ok || sess.UserSub != freshSub {
		return "", ErrStepUpInvalid
	}

	// Atomically update session freshness via the session store's lock
	ms, ok := m.sessions.(*MemorySessionStore)
	if ok {
		if !ms.UpdateAuthFreshness(rec.sessionID, authTime, acr) {
			return "", ErrStepUpInvalid
		}
	}
	return rec.returnTo, nil
}

// Compile-time assertion to ensure MemoryStepUpStore satisfies StepUpStore interface.
var _ StepUpStore = (*MemoryStepUpStore)(nil)
