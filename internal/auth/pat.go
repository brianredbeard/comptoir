package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/argon2"
)

const (
	patPrefix     = "cpat_"
	patTokenLen   = 32
	argon2Time    = 1
	argon2Memory  = 64 * 1024
	argon2Threads = 4
	argon2KeyLen  = 32
)

// PAT represents a personal access token (metadata only — no plaintext)
type PAT struct {
	ID         uuid.UUID  `json:"id"`
	UserID     uuid.UUID  `json:"user_id"`
	Name       string     `json:"name"`
	Scopes     []string   `json:"scopes"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// PATWithToken includes the plaintext token (returned only on create)
type PATWithToken struct {
	PAT
	Token string `json:"token"`
}

// PATPoolInterface abstracts pgxpool for testing
type PATPoolInterface interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// PATStore handles PAT persistence
type PATStore struct {
	pool PATPoolInterface
}

// NewPATStore creates a new PAT store
func NewPATStore(pool *pgxpool.Pool) *PATStore {
	return &PATStore{pool: pool}
}

// Create generates a new PAT, stores its hash, returns plaintext once
func (s *PATStore) Create(ctx context.Context, userID uuid.UUID, name string, scopes []string, expiresAt *time.Time) (*PATWithToken, error) {
	// Generate random token
	tokenBytes := make([]byte, patTokenLen)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, fmt.Errorf("generate token: %w", err)
	}
	plaintext := patPrefix + hex.EncodeToString(tokenBytes)

	// Hash with argon2
	salt := make([]byte, 16)
	rand.Read(salt)
	hash := argon2.IDKey([]byte(plaintext), salt, argon2Time, argon2Memory, argon2Threads, argon2KeyLen)

	// Store salt+hash together
	storedHash := append(salt, hash...)

	pat := &PATWithToken{}
	pat.Token = plaintext

	err := s.pool.QueryRow(ctx, `
		INSERT INTO personal_access_tokens (user_id, name, token_hash, scopes, expires_at)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at
	`, userID, name, storedHash, scopes, expiresAt).Scan(&pat.ID, &pat.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("create PAT: %w", err)
	}

	pat.UserID = userID
	pat.Name = name
	pat.Scopes = scopes
	pat.ExpiresAt = expiresAt

	return pat, nil
}

// ListByUser returns PAT metadata for a user (no token values)
func (s *PATStore) ListByUser(ctx context.Context, userID uuid.UUID) ([]*PAT, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, name, scopes, expires_at, last_used_at, created_at
		FROM personal_access_tokens WHERE user_id = $1 ORDER BY created_at DESC
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("list PATs: %w", err)
	}
	defer rows.Close()

	var pats []*PAT
	for rows.Next() {
		p := &PAT{}
		if err := rows.Scan(&p.ID, &p.UserID, &p.Name, &p.Scopes, &p.ExpiresAt, &p.LastUsedAt, &p.CreatedAt); err != nil {
			return nil, err
		}
		pats = append(pats, p)
	}
	return pats, rows.Err()
}

// Delete revokes a PAT
func (s *PATStore) Delete(ctx context.Context, id, userID uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM personal_access_tokens WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// ValidateToken checks a plaintext PAT against stored hashes
// Returns userID, scopes, and error
func (s *PATStore) ValidateToken(ctx context.Context, plaintext string) (uuid.UUID, []string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, token_hash, scopes, expires_at
		FROM personal_access_tokens
	`)
	if err != nil {
		return uuid.Nil, nil, fmt.Errorf("query PATs: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var id, userID uuid.UUID
		var storedHash []byte
		var scopes []string
		var expiresAt *time.Time

		if err := rows.Scan(&id, &userID, &storedHash, &scopes, &expiresAt); err != nil {
			continue
		}

		// Check expiry
		if expiresAt != nil && time.Now().After(*expiresAt) {
			continue
		}

		// Verify hash: first 16 bytes are salt, rest is hash
		if len(storedHash) < 17 {
			continue
		}
		salt := storedHash[:16]
		expectedHash := storedHash[16:]

		computed := argon2.IDKey([]byte(plaintext), salt, argon2Time, argon2Memory, argon2Threads, argon2KeyLen)

		// Constant-time comparison to avoid a timing side channel. ConstantTimeCompare
		// returns 0 (not 1) when the lengths differ, so the length check is implicit.
		if subtle.ConstantTimeCompare(computed, expectedHash) == 1 {
			// Update last_used_at
			s.pool.Exec(ctx, `UPDATE personal_access_tokens SET last_used_at = NOW() WHERE id = $1`, id)
			return userID, scopes, nil
		}
	}

	return uuid.Nil, nil, fmt.Errorf("invalid token")
}

// IsPAT checks if a token has the PAT prefix
func IsPAT(token string) bool {
	return len(token) > len(patPrefix) && token[:len(patPrefix)] == patPrefix
}
