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
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	// DELETE ... RETURNING to atomically consume the state (expired rows left for opportunistic reap).
	var sessionID, expectedSub, returnTo string
	err = tx.QueryRow(ctx,
		"DELETE FROM step_up_states WHERE state = $1 AND expires_at > now() RETURNING session_id, expected_sub, return_to",
		state).Scan(&sessionID, &expectedSub, &returnTo)
	if err != nil {
		// No row found or expired.
		return "", ErrStepUpInvalid
	}

	// Check that freshSub matches expectedSub.
	if expectedSub != freshSub {
		return "", ErrStepUpInvalid
	}

	// SELECT the session data with FOR UPDATE (row-level lock for read-modify-write).
	var data []byte
	err = tx.QueryRow(ctx,
		"SELECT data FROM sessions WHERE id = $1 AND expires_at > now() FOR UPDATE",
		sessionID).Scan(&data)
	if err != nil {
		// Session not found or expired.
		return "", ErrStepUpInvalid
	}

	// Open (dual-read) the session data bound to its row id, via the SAME codec
	// the session store uses — so an encrypted row is read correctly and the
	// re-write below cannot silently downgrade it to plaintext.
	sess, err := effectiveSessionCodec(p.codec).Decode(sessionID, data)
	if err != nil {
		return "", fmt.Errorf("decode session: %w", err)
	}

	// Check that UserSub in session matches freshSub.
	if sess.UserSub != freshSub {
		return "", ErrStepUpInvalid
	}

	// Record the completed step-up: set StepUpAt and Acr, NOT AuthTime. TM-033
	// requires a step-up marker distinct from ordinary login recency, so only this
	// callback path may set StepUpAt.
	sess.StepUpAt = authTime
	sess.Acr = acr

	// Re-seal (bound to the same row id) before writing back.
	newData, err := effectiveSessionCodec(p.codec).Encode(sessionID, sess)
	if err != nil {
		return "", fmt.Errorf("encode session: %w", err)
	}

	// UPDATE the session with new data.
	_, err = tx.Exec(ctx,
		"UPDATE sessions SET data = $1 WHERE id = $2",
		newData, sessionID)
	if err != nil {
		return "", fmt.Errorf("update session: %w", err)
	}

	// Commit the transaction.
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit tx: %w", err)
	}

	return returnTo, nil
}

// Compile-time assertion to ensure PostgresStepUpStore satisfies StepUpStore interface.
var _ StepUpStore = (*PostgresStepUpStore)(nil)
