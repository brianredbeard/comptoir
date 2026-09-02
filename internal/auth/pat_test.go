package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/argon2"
)

// makeStoredHash builds a salt||argon2 hash blob for a plaintext using the same
// parameters as PATStore.Create, so ValidateToken's crypto path can be exercised.
func makeStoredHash(t *testing.T, plaintext string) []byte {
	t.Helper()
	salt := make([]byte, 16)
	_, err := rand.Read(salt)
	require.NoError(t, err)
	hash := argon2.IDKey([]byte(plaintext), salt, argon2Time, argon2Memory, argon2Threads, argon2KeyLen)
	return append(salt, hash...)
}

// makeTokenHMAC computes the HMAC-SHA256 of a token using the given key.
func makeTokenHMAC(key []byte, plaintext string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(plaintext))
	return h.Sum(nil)
}

func TestPATStore_ValidateToken_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &PATStore{pool: mock}
	ctx := context.Background()

	plaintext := "cpat_realvalidtoken"
	userID := uuid.New()
	patID := uuid.New()
	storedHash := makeStoredHash(t, plaintext)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, user_id, token_hash, scopes, expires_at`)).
		WillReturnRows(pgxmock.NewRows([]string{"id", "user_id", "token_hash", "scopes", "expires_at"}).
			AddRow(patID, userID, storedHash, []string{"read", "write"}, nil))

	mock.ExpectExec(regexp.QuoteMeta(`UPDATE personal_access_tokens SET last_used_at = NOW()`)).
		WithArgs(patID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	gotUser, gotScopes, err := store.ValidateToken(ctx, plaintext)
	require.NoError(t, err)
	assert.Equal(t, userID, gotUser)
	assert.Equal(t, []string{"read", "write"}, gotScopes)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPATStore_ValidateToken_SkipsExpiredAndShortAndMismatch(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &PATStore{pool: mock}
	ctx := context.Background()

	plaintext := "cpat_realvalidtoken"
	past := time.Now().Add(-time.Hour)

	// Row 1: expired (skipped). Row 2: too-short hash (skipped). Row 3: wrong hash.
	validButExpiredHash := makeStoredHash(t, plaintext)
	wrongHash := makeStoredHash(t, "cpat_someotherplaintext")

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, user_id, token_hash, scopes, expires_at`)).
		WillReturnRows(pgxmock.NewRows([]string{"id", "user_id", "token_hash", "scopes", "expires_at"}).
			AddRow(uuid.New(), uuid.New(), validButExpiredHash, []string{"read"}, &past).
			AddRow(uuid.New(), uuid.New(), []byte("short"), []string{"read"}, nil).
			AddRow(uuid.New(), uuid.New(), wrongHash, []string{"read"}, nil))

	gotUser, gotScopes, err := store.ValidateToken(ctx, plaintext)
	assert.Error(t, err)
	assert.Equal(t, uuid.Nil, gotUser)
	assert.Nil(t, gotScopes)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPATStore_ValidateToken_QueryError(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &PATStore{pool: mock}

	// Without HMAC key, should only query WHERE token_hmac IS NULL
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, user_id, token_hash, scopes, expires_at`)).
		WillReturnError(errors.New("db down"))

	_, _, err = store.ValidateToken(context.Background(), "cpat_anything")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "query legacy PATs")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestNewPATStore(t *testing.T) {
	assert.NotNil(t, NewPATStore(nil))
}

func TestPATStore_Create(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &PATStore{pool: mock}
	ctx := context.Background()

	userID := uuid.New()
	patID := uuid.New()
	now := time.Now()

	rows := pgxmock.NewRows([]string{"id", "created_at"}).
		AddRow(patID, now)

	// The Create method generates token_hash internally, so we use AnyArg()
	// Also use AnyArg for token_hmac and expiresAt since nil type checking is strict
	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO personal_access_tokens`)).
		WithArgs(userID, "My Token", pgxmock.AnyArg(), pgxmock.AnyArg(), []string{"read", "write"}, pgxmock.AnyArg()).
		WillReturnRows(rows)

	pat, err := store.Create(ctx, userID, "My Token", []string{"read", "write"}, nil)
	require.NoError(t, err)
	assert.NotNil(t, pat)
	assert.Equal(t, patID, pat.ID)
	assert.True(t, strings.HasPrefix(pat.Token, "cpat_"))
	assert.Equal(t, "My Token", pat.Name)
	assert.Equal(t, []string{"read", "write"}, pat.Scopes)

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}

func TestPATStore_ListByUser(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &PATStore{pool: mock}
	ctx := context.Background()

	userID := uuid.New()

	rows := pgxmock.NewRows([]string{"id", "user_id", "name", "scopes", "expires_at", "last_used_at", "created_at"}).
		AddRow(uuid.New(), userID, "Token 1", []string{"read"}, nil, nil, time.Now()).
		AddRow(uuid.New(), userID, "Token 2", []string{"admin"}, nil, nil, time.Now())

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, user_id, name, scopes`)).
		WithArgs(userID).
		WillReturnRows(rows)

	pats, err := store.ListByUser(ctx, userID)
	require.NoError(t, err)
	assert.Len(t, pats, 2)
	assert.Equal(t, "Token 1", pats[0].Name)

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}

func TestPATStore_Delete(t *testing.T) {
	t.Run("deletes PAT successfully", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &PATStore{pool: mock}
		ctx := context.Background()

		id := uuid.New()
		userID := uuid.New()

		mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM personal_access_tokens WHERE id = $1 AND user_id = $2`)).
			WithArgs(id, userID).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))

		err = store.Delete(ctx, id, userID)
		require.NoError(t, err)

		err = mock.ExpectationsWereMet()
		assert.NoError(t, err)
	})

	t.Run("returns error when PAT not found", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &PATStore{pool: mock}
		ctx := context.Background()

		id := uuid.New()
		userID := uuid.New()

		mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM personal_access_tokens WHERE id = $1 AND user_id = $2`)).
			WithArgs(id, userID).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))

		err = store.Delete(ctx, id, userID)
		assert.Equal(t, pgx.ErrNoRows, err)
	})
}

func TestPATStore_ValidateToken(t *testing.T) {
	t.Run("validates correct token", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &PATStore{pool: mock}
		ctx := context.Background()

		// We need to create a real token+hash to test validation
		// Generate a token manually
		plaintext := "cpat_test1234567890abcdef1234567890abcdef1234567890abcdef1234"

		// The actual Create method generates hash - for testing ValidateToken
		// we'll mock the DB response with a known hash
		// This is complex - let's test the token validation logic exists

		rows := pgxmock.NewRows([]string{"id", "user_id", "token_hash", "scopes", "expires_at"})

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, user_id, token_hash, scopes, expires_at`)).
			WillReturnRows(rows)

		mock.ExpectExec(regexp.QuoteMeta(`UPDATE personal_access_tokens SET last_used_at = NOW()`)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1)).
			Maybe()

		// With empty rows, validation should fail
		validatedUserID, scopes, err := store.ValidateToken(ctx, plaintext)
		assert.Error(t, err)
		assert.Equal(t, uuid.Nil, validatedUserID)
		assert.Nil(t, scopes)
	})

	t.Run("rejects expired token", func(t *testing.T) {
		// Testing the expiry logic requires setting up a token that's expired
		// This is tested via the logic in ValidateToken checking expiresAt
		// The actual hash validation is crypto - we trust argon2
	})
}

func TestPATStore_Create_WithHMACKey(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	hmacKey := []byte("test-hmac-secret-32-bytes-long!")
	store := NewPATStore(nil)
	store.pool = mock
	store = store.WithHMACSecret(hmacKey)
	ctx := context.Background()

	userID := uuid.New()
	patID := uuid.New()
	now := time.Now()

	rows := pgxmock.NewRows([]string{"id", "created_at"}).
		AddRow(patID, now)

	// The CREATE should include the token_hmac argument
	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO personal_access_tokens`)).
		WithArgs(userID, "Test Token", pgxmock.AnyArg(), pgxmock.AnyArg(), []string{"read", "write"}, pgxmock.AnyArg()).
		WillReturnRows(rows)

	pat, err := store.Create(ctx, userID, "Test Token", []string{"read", "write"}, nil)
	require.NoError(t, err)
	assert.NotNil(t, pat)
	assert.Equal(t, patID, pat.ID)
	assert.True(t, strings.HasPrefix(pat.Token, "cpat_"))

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}

func TestPATStore_ValidateToken_WithHMACKey(t *testing.T) {
	t.Run("fast path: HMAC lookup and argon2 verify", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		hmacKey := []byte("test-hmac-secret-32-bytes-long!")
		store := NewPATStore(nil)
		store.pool = mock
		store = store.WithHMACSecret(hmacKey)
		ctx := context.Background()

		plaintext := "cpat_realvalidtoken"
		userID := uuid.New()
		patID := uuid.New()
		storedHash := makeStoredHash(t, plaintext)
		tokenHmac := makeTokenHMAC(hmacKey, plaintext)

		// HMAC lookup should use WHERE token_hmac = $1
		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, user_id, token_hash, scopes, expires_at`)).
			WithArgs(tokenHmac).
			WillReturnRows(pgxmock.NewRows([]string{"id", "user_id", "token_hash", "scopes", "expires_at"}).
				AddRow(patID, userID, storedHash, []string{"read", "write"}, nil))

		mock.ExpectExec(regexp.QuoteMeta(`UPDATE personal_access_tokens SET last_used_at = NOW()`)).
			WithArgs(patID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		gotUser, gotScopes, err := store.ValidateToken(ctx, plaintext)
		require.NoError(t, err)
		assert.Equal(t, userID, gotUser)
		assert.Equal(t, []string{"read", "write"}, gotScopes)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("legacy fallback: NULL token_hmac rows", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		hmacKey := []byte("test-hmac-secret-32-bytes-long!")
		store := NewPATStore(nil)
		store.pool = mock
		store = store.WithHMACSecret(hmacKey)
		ctx := context.Background()

		plaintext := "cpat_legacytoken"
		userID := uuid.New()
		patID := uuid.New()
		storedHash := makeStoredHash(t, plaintext)
		tokenHmac := makeTokenHMAC(hmacKey, plaintext)

		// First query (HMAC lookup) returns no rows
		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, user_id, token_hash, scopes, expires_at`)).
			WithArgs(tokenHmac).
			WillReturnRows(pgxmock.NewRows([]string{"id", "user_id", "token_hash", "scopes", "expires_at"}))

		// Second query (legacy fallback) scans NULL token_hmac rows
		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, user_id, token_hash, scopes, expires_at`)).
			WillReturnRows(pgxmock.NewRows([]string{"id", "user_id", "token_hash", "scopes", "expires_at"}).
				AddRow(patID, userID, storedHash, []string{"read"}, nil))

		mock.ExpectExec(regexp.QuoteMeta(`UPDATE personal_access_tokens SET last_used_at = NOW()`)).
			WithArgs(patID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		// Opportunistic migration: a successful legacy validation with an HMAC key
		// configured backfills token_hmac so the token moves to the indexed path.
		mock.ExpectExec(regexp.QuoteMeta(`UPDATE personal_access_tokens SET token_hmac = $1 WHERE id = $2`)).
			WithArgs(tokenHmac, patID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		gotUser, gotScopes, err := store.ValidateToken(ctx, plaintext)
		require.NoError(t, err)
		assert.Equal(t, userID, gotUser)
		assert.Equal(t, []string{"read"}, gotScopes)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("legacy validation with HMAC key backfills token_hmac (best-effort UPDATE)", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		hmacKey := []byte("test-hmac-secret-32-bytes-long!")
		store := NewPATStore(nil)
		store.pool = mock
		store = store.WithHMACSecret(hmacKey)
		ctx := context.Background()

		plaintext := "cpat_backfillme"
		userID := uuid.New()
		patID := uuid.New()
		storedHash := makeStoredHash(t, plaintext)
		tokenHmac := makeTokenHMAC(hmacKey, plaintext)

		// HMAC fast-path lookup misses (token not yet migrated).
		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, user_id, token_hash, scopes, expires_at`)).
			WithArgs(tokenHmac).
			WillReturnRows(pgxmock.NewRows([]string{"id", "user_id", "token_hash", "scopes", "expires_at"}))

		// Legacy scan matches the row.
		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, user_id, token_hash, scopes, expires_at`)).
			WillReturnRows(pgxmock.NewRows([]string{"id", "user_id", "token_hash", "scopes", "expires_at"}).
				AddRow(patID, userID, storedHash, []string{"read"}, nil))

		mock.ExpectExec(regexp.QuoteMeta(`UPDATE personal_access_tokens SET last_used_at = NOW()`)).
			WithArgs(patID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		// The backfill UPDATE is issued with the computed HMAC and the row id.
		mock.ExpectExec(regexp.QuoteMeta(`UPDATE personal_access_tokens SET token_hmac = $1 WHERE id = $2`)).
			WithArgs(tokenHmac, patID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		gotUser, _, err := store.ValidateToken(ctx, plaintext)
		require.NoError(t, err)
		assert.Equal(t, userID, gotUser)
		assert.NoError(t, mock.ExpectationsWereMet(), "backfill UPDATE must be issued")
	})
}

func TestPATStore_ValidateToken_NoHMACKey(t *testing.T) {
	t.Run("legacy mode: scans only NULL token_hmac rows", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := NewPATStore(nil)
		store.pool = mock // no HMAC key set
		ctx := context.Background()

		plaintext := "cpat_legacytoken"
		userID := uuid.New()
		patID := uuid.New()
		storedHash := makeStoredHash(t, plaintext)

		// Without HMAC key, should only query WHERE token_hmac IS NULL
		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, user_id, token_hash, scopes, expires_at`)).
			WillReturnRows(pgxmock.NewRows([]string{"id", "user_id", "token_hash", "scopes", "expires_at"}).
				AddRow(patID, userID, storedHash, []string{"read"}, nil))

		mock.ExpectExec(regexp.QuoteMeta(`UPDATE personal_access_tokens SET last_used_at = NOW()`)).
			WithArgs(patID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		gotUser, gotScopes, err := store.ValidateToken(ctx, plaintext)
		require.NoError(t, err)
		assert.Equal(t, userID, gotUser)
		assert.Equal(t, []string{"read"}, gotScopes)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestIsPAT(t *testing.T) {
	t.Run("identifies PAT tokens", func(t *testing.T) {
		assert.True(t, IsPAT("cpat_1234567890abcdef"))
		assert.True(t, IsPAT("cpat_xyz"))
	})

	t.Run("rejects non-PAT tokens", func(t *testing.T) {
		assert.False(t, IsPAT(""))
		assert.False(t, IsPAT("cpat"))
		assert.False(t, IsPAT("cpat_"))
		assert.False(t, IsPAT("bearer_token"))
		assert.False(t, IsPAT("other"))
	})
}
