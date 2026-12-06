package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// StepUpTxPool defines the minimal interface needed for Postgres step-up store.
type StepUpTxPool interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// PostgresStepUpStore backs step-up authentication using Postgres with transactions.
type PostgresStepUpStore struct {
	pool  StepUpTxPool
	codec *SessionCodec
}

// NewPostgresStepUpStore creates a new Postgres step-up store from a pgxpool.Pool.
func NewPostgresStepUpStore(pool *pgxpool.Pool) *PostgresStepUpStore {
	return NewPostgresStepUpStoreWithPool(pool)
}

// NewPostgresStepUpStoreWithPool creates a new Postgres step-up store from a StepUpTxPool (used for testing).
func NewPostgresStepUpStoreWithPool(pool StepUpTxPool) *PostgresStepUpStore {
	return &PostgresStepUpStore{pool: pool}
}

// SetCodec installs the SAME SessionCodec used by PostgresSessionStore so
// Complete reads and re-writes sessions.data through the identical seal/open
// path (TM-019 BLOCKING fix). If never set, falls back to plaintext (dev).
func (p *PostgresStepUpStore) SetCodec(c *SessionCodec) { p.codec = c }

// Begin persists a single-use state bound to sessionID + expectedSub with a TTL.
func (p *PostgresStepUpStore) Begin(ctx context.Context, state, sessionID, expectedSub, returnTo string, ttl time.Duration) error {
	// Opportunistic reap of expired records.
	_, err := p.pool.Exec(ctx, "DELETE FROM step_up_states WHERE expires_at < now()")
	if err != nil {
		return fmt.Errorf("reap expired states: %w", err)
	}

	// TM-034: bound outstanding states to one per session. Delete any existing
	// state for this session before inserting so a burst of Begin calls cannot
	// accumulate rows; only the latest state is valid.
	_, err = p.pool.Exec(ctx, "DELETE FROM step_up_states WHERE session_id = $1", sessionID)
	if err != nil {
		return fmt.Errorf("delete prior session states: %w", err)
	}

	// Insert the new state.
	expiresAt := time.Now().Add(ttl)
	_, err = p.pool.Exec(ctx,
		"INSERT INTO step_up_states (state, session_id, expected_sub, return_to, expires_at) VALUES ($1, $2, $3, $4, $5)",
		state, sessionID, expectedSub, returnTo, expiresAt)
	if err != nil {
		return fmt.Errorf("insert step-up state: %w", err)
	}

	return nil
}

// Complete atomically consumes the state and refreshes the session's freshness
// iff freshSub == expectedSub == session.UserSub. Returns the validated return_to.
// Fails closed: any error rolls back the transaction via deferred rollback.
func (p *PostgresStepUpStore) Complete(ctx context.Context, state, freshSub string, authTime time.Time, acr string) (string, error) {
	returnTo, _, err := p.complete(ctx, state, freshSub, authTime, acr, false)
	return returnTo, err
}

// CompleteWithRotation is Complete plus a session-ID rotation performed in the
// same transaction. Session data is re-sealed with the new ID as AAD before the
// old row is deleted, closing the "stolen pre-step-up cookie inherits the
// step-up marker" window without changing the StepUpStore interface.
func (p *PostgresStepUpStore) CompleteWithRotation(ctx context.Context, state, freshSub string, authTime time.Time, acr string) (string, string, error) {
	return p.complete(ctx, state, freshSub, authTime, acr, true)
}

func (p *PostgresStepUpStore) complete(ctx context.Context, state, freshSub string, authTime time.Time, acr string, rotate bool) (returnTo, newSessionID string, err error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return "", "", fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	// DELETE ... RETURNING to atomically consume the state (expired rows left for opportunistic reap).
	var sessionID, expectedSub string
	err = tx.QueryRow(ctx,
		"DELETE FROM step_up_states WHERE state = $1 AND expires_at > now() RETURNING session_id, expected_sub, return_to",
		state).Scan(&sessionID, &expectedSub, &returnTo)
	if err != nil {
		return "", "", ErrStepUpInvalid
	}

	if expectedSub != freshSub {
		return "", "", ErrStepUpInvalid
	}

	// SELECT the session data with FOR UPDATE (row-level lock for read-modify-write).
	var data []byte
	err = tx.QueryRow(ctx,
		"SELECT data FROM sessions WHERE id = $1 AND expires_at > now() FOR UPDATE",
		sessionID).Scan(&data)
	if err != nil {
		return "", "", ErrStepUpInvalid
	}

	sess, err := effectiveSessionCodec(p.codec).Decode(sessionID, data)
	if err != nil {
		return "", "", fmt.Errorf("decode session: %w", err)
	}
	if sess.UserSub != freshSub {
		return "", "", ErrStepUpInvalid
	}

	sess.StepUpAt = authTime
	sess.Acr = acr

	if rotate {
		newSessionID, err = generateSessionID()
		if err != nil {
			return "", "", fmt.Errorf("generate rotated session id: %w", err)
		}
		newData, err := effectiveSessionCodec(p.codec).Encode(newSessionID, sess)
		if err != nil {
			return "", "", fmt.Errorf("encode rotated session: %w", err)
		}
		// Copy the row's timestamps while re-sealing with the new AAD, then
		// remove the old row, all in the same transaction.
		_, err = tx.Exec(ctx,
			"INSERT INTO sessions (id, data, created_at, expires_at) SELECT $1, $2, created_at, expires_at FROM sessions WHERE id = $3",
			newSessionID, newData, sessionID)
		if err != nil {
			return "", "", fmt.Errorf("insert rotated session: %w", err)
		}
		_, err = tx.Exec(ctx, "DELETE FROM sessions WHERE id = $1", sessionID)
		if err != nil {
			return "", "", fmt.Errorf("delete old session: %w", err)
		}
	} else {
		newData, err := effectiveSessionCodec(p.codec).Encode(sessionID, sess)
		if err != nil {
			return "", "", fmt.Errorf("encode session: %w", err)
		}
		_, err = tx.Exec(ctx,
			"UPDATE sessions SET data = $1 WHERE id = $2",
			newData, sessionID)
		if err != nil {
			return "", "", fmt.Errorf("update session: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return "", "", fmt.Errorf("commit tx: %w", err)
	}
	return returnTo, newSessionID, nil
}

// Compile-time assertion to ensure PostgresStepUpStore satisfies StepUpStore interface.
var _ StepUpStore = (*PostgresStepUpStore)(nil)
