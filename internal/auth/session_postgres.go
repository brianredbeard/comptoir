package auth

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SessionPoolInterface abstracts pgxpool for testing
type SessionPoolInterface interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// PostgresSessionStore stores sessions in a PostgreSQL database
type PostgresSessionStore struct {
	pool  SessionPoolInterface
	codec *SessionCodec
}

// NewPostgresSessionStore creates a postgres-backed session store
func NewPostgresSessionStore(pool *pgxpool.Pool) *PostgresSessionStore {
	return &PostgresSessionStore{pool: pool}
}

// NewPostgresSessionStoreWithPool creates a postgres session store with a custom pool (for testing)
func NewPostgresSessionStoreWithPool(pool SessionPoolInterface) *PostgresSessionStore {
	return &PostgresSessionStore{pool: pool}
}

// SetCodec installs the SessionCodec used to seal/open sessions.data. Wired at
// boot from the platform keyring (TM-019). If never set, the store falls back to
// plaintext JSON (dev / legacy).
func (s *PostgresSessionStore) SetCodec(c *SessionCodec) { s.codec = c }

// Create generates a new session ID and stores the data in the database
func (s *PostgresSessionStore) Create(ctx context.Context, data *SessionData) (string, error) {
	id, err := generateSessionID()
	if err != nil {
		return "", err
	}

	data.CreatedAt = time.Now()
	expiresAt := data.CreatedAt.Add(time.Duration(sessionMaxAge) * time.Second)

	// Seal (or, in dev, plaintext-encode) the session data bound to id.
	jsonData, err := effectiveSessionCodec(s.codec).Encode(id, data)
	if err != nil {
		return "", err
	}

	_, err = s.pool.Exec(ctx, `
		INSERT INTO sessions (id, data, created_at, expires_at)
		VALUES ($1, $2, $3, $4)
	`, id, jsonData, data.CreatedAt, expiresAt)
	if err != nil {
		return "", fmt.Errorf("insert session: %w", err)
	}

	return id, nil
}

// Get retrieves session data by ID from the database
func (s *PostgresSessionStore) Get(ctx context.Context, id string) (*SessionData, bool) {
	var jsonData []byte
	var expiresAt time.Time

	err := s.pool.QueryRow(ctx, `
		SELECT data, expires_at FROM sessions WHERE id = $1
	`, id).Scan(&jsonData, &expiresAt)
	if err != nil {
		return nil, false
	}

	// Check expiry
	if time.Now().After(expiresAt) {
		return nil, false
	}

	data, err := effectiveSessionCodec(s.codec).Decode(id, jsonData)
	if err != nil {
		return nil, false
	}

	return data, true
}

// Delete removes a session from the database.
func (s *PostgresSessionStore) Delete(ctx context.Context, id string) {
	// Must use Exec: QueryRow defers execution to Scan (never called here), so
	// the DELETE would not run and the pooled connection would leak — leaving
	// logged-out sessions valid server-side until expiry.
	if _, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, id); err != nil {
		slog.Error("failed to delete session", "error", err)
	}
}
