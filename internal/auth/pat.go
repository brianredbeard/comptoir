package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"log/slog"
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
	pool    PATPoolInterface
	hmacKey []byte
}

// NewPATStore creates a new PAT store
func NewPATStore(pool *pgxpool.Pool) *PATStore {
	return &PATStore{pool: pool}
}

// WithHMACSecret sets the HMAC key for fast token lookup (chainable)
func (s *PATStore) WithHMACSecret(key []byte) *PATStore {
	s.hmacKey = key
	return s
}

// tokenHMAC computes the HMAC-SHA256 of a plaintext token for indexed lookup.
// Returns nil if hmacKey is empty (legacy mode).
func (s *PATStore) tokenHMAC(plaintext string) []byte {
	if len(s.hmacKey) == 0 {
		return nil
	}
	h := hmac.New(sha256.New, s.hmacKey)
	h.Write([]byte(plaintext))
	return h.Sum(nil)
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
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}
	hash := argon2.IDKey([]byte(plaintext), salt, argon2Time, argon2Memory, argon2Threads, argon2KeyLen)

	// Store salt+hash together
	storedHash := append(salt, hash...)

	// Compute token HMAC for indexed lookup (nil if no HMAC key set)
	tokenHmac := s.tokenHMAC(plaintext)

	pat := &PATWithToken{}
	pat.Token = plaintext

	err := s.pool.QueryRow(ctx, `
		INSERT INTO personal_access_tokens (user_id, name, token_hash, token_hmac, scopes, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at
	`, userID, name, storedHash, tokenHmac, scopes, expiresAt).Scan(&pat.ID, &pat.CreatedAt)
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

// ValidateToken checks a plaintext PAT against stored hashes.
// If HMAC key is set: fast indexed lookup by token_hmac, then argon2 verify.
// If no HMAC key (legacy mode): scans rows with token_hmac IS NULL and argon2-verifies.
// Returns userID, scopes, and error
func (s *PATStore) ValidateToken(ctx context.Context, plaintext string) (uuid.UUID, []string, error) {
	// Fast path: HMAC-indexed lookup if key is set
	if len(s.hmacKey) > 0 {
		tokenHmac := s.tokenHMAC(plaintext)
		rows, err := s.pool.Query(ctx, `
			SELECT id, user_id, token_hash, scopes, expires_at
			FROM personal_access_tokens
			WHERE token_hmac = $1
		`, tokenHmac)
		if err != nil {
			return uuid.Nil, nil, fmt.Errorf("query PATs by HMAC: %w", err)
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

			// Constant-time comparison to avoid a timing side channel.
			if subtle.ConstantTimeCompare(computed, expectedHash) == 1 {
				// Update last_used_at
				s.pool.Exec(ctx, `UPDATE personal_access_tokens SET last_used_at = NOW() WHERE id = $1`, id)
				return userID, scopes, nil
			}
		}
		// HMAC lookup found no match; fall through to legacy scan
	}

	// Legacy fallback: scan rows with NULL token_hmac (pre-migration tokens)
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, token_hash, scopes, expires_at
		FROM personal_access_tokens
		WHERE token_hmac IS NULL
	`)
	if err != nil {
		return uuid.Nil, nil, fmt.Errorf("query legacy PATs: %w", err)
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

		// Constant-time comparison to avoid a timing side channel.
		if subtle.ConstantTimeCompare(computed, expectedHash) == 1 {
			// Update last_used_at
			s.pool.Exec(ctx, `UPDATE personal_access_tokens SET last_used_at = NOW() WHERE id = $1`, id)

			// Opportunistic migration: if an HMAC key is configured, backfill
			// token_hmac for this legacy row so a repeatedly-used token migrates to
			// the indexed fast path and stops hitting the full-table legacy scan.
			// Best-effort: a failure here must NOT fail validation.
			//
			// NOTE (operational follow-up): legacy (token_hmac IS NULL) rows should
			// be given an expiry/revocation deadline so the legacy scan path can be
			// retired. Rotating the gateway HMAC key requires a dual-key migration
			// (validate against old+new, rewrite token_hmac with the new key) — that
			// is documented here but intentionally NOT implemented in this path.
			if len(s.hmacKey) > 0 {
				if tokenHmac := s.tokenHMAC(plaintext); tokenHmac != nil {
					if _, err := s.pool.Exec(ctx,
						`UPDATE personal_access_tokens SET token_hmac = $1 WHERE id = $2`,
						tokenHmac, id); err != nil {
						slog.Warn("PAT legacy token_hmac backfill failed", "id", id, "error", err)
					}
				}
			}
			return userID, scopes, nil
		}
	}

	return uuid.Nil, nil, fmt.Errorf("invalid token")
}

// IsPAT checks if a token has the PAT prefix
func IsPAT(token string) bool {
	return len(token) > len(patPrefix) && token[:len(patPrefix)] == patPrefix
}
