package auth

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/internal/platform/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// captureArg is a pgxmock.Argument that records the bytes passed for a column
// while always matching, so tests can inspect what was written to sessions.data.
type captureArg struct{ got *[]byte }

func (c captureArg) Match(v interface{}) bool {
	if b, ok := v.([]byte); ok {
		*c.got = append([]byte(nil), b...)
	}
	return true
}

func TestPostgresSessionStore_Create_WritesEnvelope(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := NewPostgresSessionStoreWithPool(mock)
	store.SetCodec(NewSessionCodec(testKeyring(t)))

	var written []byte
	mock.ExpectExec("INSERT INTO sessions").
		WithArgs(pgxmock.AnyArg(), captureArg{&written}, pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	id, err := store.Create(context.Background(), sampleSession())
	require.NoError(t, err)
	require.NotEmpty(t, id)
	require.NoError(t, mock.ExpectationsWereMet())

	require.True(t, crypto.IsEnvelope(written), "persisted data must be an envelope")
	assert.False(t, bytes.Contains(written, []byte("super-secret-access-token")), "token must not be plaintext at rest")

	// The captured envelope must decode back under the generated id.
	out, err := store.codec.Decode(id, written)
	require.NoError(t, err)
	assert.Equal(t, "auth0|abc", out.UserSub)
	assert.Equal(t, "super-secret-access-token", out.Token.AccessToken)
}

func TestPostgresSessionStore_Get_DecodesEnvelope(t *testing.T) {
	codec := NewSessionCodec(testKeyring(t))
	sealed, err := codec.Encode("sess-1", sampleSession())
	require.NoError(t, err)

	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := NewPostgresSessionStoreWithPool(mock)
	store.SetCodec(codec)

	mock.ExpectQuery("SELECT data, expires_at FROM sessions").
		WithArgs("sess-1").
		WillReturnRows(pgxmock.NewRows([]string{"data", "expires_at"}).
			AddRow(sealed, time.Now().Add(10*time.Minute)))

	data, ok := store.Get(context.Background(), "sess-1")
	require.True(t, ok)
	assert.Equal(t, "auth0|abc", data.UserSub)
	assert.Equal(t, "super-secret-access-token", data.Token.AccessToken)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresSessionStore_Get_CorruptEnvelopeFails(t *testing.T) {
	codec := NewSessionCodec(testKeyring(t))
	sealed, err := codec.Encode("sess-1", sampleSession())
	require.NoError(t, err)
	sealed[len(sealed)-3] ^= 0xFF // corrupt ciphertext

	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := NewPostgresSessionStoreWithPool(mock)
	store.SetCodec(codec)

	mock.ExpectQuery("SELECT data, expires_at FROM sessions").
		WithArgs("sess-1").
		WillReturnRows(pgxmock.NewRows([]string{"data", "expires_at"}).
			AddRow(sealed, time.Now().Add(10*time.Minute)))

	_, ok := store.Get(context.Background(), "sess-1")
	assert.False(t, ok, "corrupt envelope must be treated as invalid session")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresSessionStore_Get_AADCrossBindingFails(t *testing.T) {
	codec := NewSessionCodec(testKeyring(t))
	// Seal for session A, then serve it in session B's row.
	sealedForA, err := codec.Encode("sess-A", sampleSession())
	require.NoError(t, err)

	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := NewPostgresSessionStoreWithPool(mock)
	store.SetCodec(codec)

	mock.ExpectQuery("SELECT data, expires_at FROM sessions").
		WithArgs("sess-B").
		WillReturnRows(pgxmock.NewRows([]string{"data", "expires_at"}).
			AddRow(sealedForA, time.Now().Add(10*time.Minute)))

	_, ok := store.Get(context.Background(), "sess-B")
	assert.False(t, ok, "blob sealed for another session id must not decode")
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestPostgresStepUp_Complete_ReSealsEnvelope is the direct regression for the
// BLOCKING dual-writer: Complete must read an ENCRYPTED session and write it
// back ENCRYPTED (no silent plaintext downgrade), bound to the same session id.
func TestPostgresStepUp_Complete_ReSealsEnvelope(t *testing.T) {
	codec := NewSessionCodec(testKeyring(t))
	orig := sampleSession()
	orig.UserSub = "sub-1"
	orig.StepUpAt = time.Time{} // not yet stepped up
	sealed, err := codec.Encode("sid", orig)
	require.NoError(t, err)
	require.True(t, crypto.IsEnvelope(sealed))

	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := NewPostgresStepUpStoreWithPool(mock)
	store.SetCodec(codec)

	authTime := time.Now().UTC().Truncate(time.Second)

	var written []byte
	mock.ExpectBegin()
	mock.ExpectQuery("DELETE FROM step_up_states WHERE state = \\$1 AND expires_at > now\\(\\)").
		WithArgs("st-1").
		WillReturnRows(pgxmock.NewRows([]string{"session_id", "expected_sub", "return_to"}).AddRow("sid", "sub-1", "/admin"))
	mock.ExpectQuery("SELECT data FROM sessions").
		WithArgs("sid").
		WillReturnRows(pgxmock.NewRows([]string{"data"}).AddRow(sealed))
	mock.ExpectExec("UPDATE sessions SET data").
		WithArgs(captureArg{&written}, "sid").
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	mock.ExpectCommit()

	returnTo, err := store.Complete(context.Background(), "st-1", "sub-1", authTime, "urn:acr:mfa")
	require.NoError(t, err)
	assert.Equal(t, "/admin", returnTo)
	require.NoError(t, mock.ExpectationsWereMet())

	// The re-written data must still be an envelope (no downgrade)...
	require.True(t, crypto.IsEnvelope(written), "step-up must re-seal, not downgrade to plaintext")
	assert.False(t, bytes.Contains(written, []byte("super-secret-access-token")))

	// ...and must decode under the SAME session id with updated freshness.
	updated, err := codec.Decode("sid", written)
	require.NoError(t, err)
	assert.True(t, authTime.Equal(updated.StepUpAt), "StepUpAt must be updated")
	assert.Equal(t, "urn:acr:mfa", updated.Acr)
	assert.Equal(t, "super-secret-access-token", updated.Token.AccessToken, "token preserved through re-seal")
}
