package auth

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/redhat/chatplatform/internal/platform/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
)

func testKeyring(t *testing.T) *crypto.Keyring {
	t.Helper()
	master := make([]byte, 32)
	for i := range master {
		master[i] = byte(i + 7)
	}
	kr, err := crypto.LoadKeyring(crypto.KeyringConfig{Master: master, MasterKid: "m1", RequireKey: true})
	require.NoError(t, err)
	return kr
}

func sampleSession() *SessionData {
	return &SessionData{
		UserSub:     "auth0|abc",
		Email:       "user@example.com",
		DisplayName: "User",
		Groups:      []string{"admins", "eng"},
		Token: &oauth2.Token{
			AccessToken:  "super-secret-access-token",
			RefreshToken: "super-secret-refresh-token",
			TokenType:    "Bearer",
			Expiry:       time.Now().Add(time.Hour).UTC(),
		},
		CreatedAt: time.Now().UTC(),
		AuthTime:  time.Now().Add(-time.Minute).UTC(),
		StepUpAt:  time.Now().Add(-30 * time.Second).UTC(),
		Acr:       "urn:acr:mfa",
	}
}

func TestSessionCodec_RoundTrip_AllFields(t *testing.T) {
	c := NewSessionCodec(testKeyring(t))
	in := sampleSession()

	enc, err := c.Encode("sess-1", in)
	require.NoError(t, err)
	require.True(t, crypto.IsEnvelope(enc), "encoded bytes must be an envelope")

	out, err := c.Decode("sess-1", enc)
	require.NoError(t, err)
	assert.Equal(t, in.UserSub, out.UserSub)
	assert.Equal(t, in.Email, out.Email)
	assert.Equal(t, in.Groups, out.Groups)
	assert.Equal(t, in.Acr, out.Acr)
	require.NotNil(t, out.Token)
	assert.Equal(t, in.Token.AccessToken, out.Token.AccessToken)
	assert.Equal(t, in.Token.RefreshToken, out.Token.RefreshToken)
	assert.True(t, in.AuthTime.Equal(out.AuthTime))
	assert.True(t, in.StepUpAt.Equal(out.StepUpAt))
}

func TestSessionCodec_EncryptedNotPlaintextReadable(t *testing.T) {
	c := NewSessionCodec(testKeyring(t))
	enc, err := c.Encode("sess-1", sampleSession())
	require.NoError(t, err)
	assert.False(t, bytes.Contains(enc, []byte("super-secret-access-token")), "access token must not be readable")
	assert.False(t, bytes.Contains(enc, []byte("super-secret-refresh-token")), "refresh token must not be readable")
	assert.False(t, bytes.Contains(enc, []byte("user@example.com")), "email must not be readable")
}

func TestSessionCodec_DualReadLegacyPlaintext(t *testing.T) {
	c := NewSessionCodec(testKeyring(t))
	// A legacy row is bare SessionData JSON with no envelope.
	legacy, err := json.Marshal(sampleSession())
	require.NoError(t, err)
	require.False(t, crypto.IsEnvelope(legacy))

	out, err := c.Decode("sess-1", legacy)
	require.NoError(t, err, "legacy plaintext must still decode (dual-read)")
	assert.Equal(t, "auth0|abc", out.UserSub)
	assert.Equal(t, "super-secret-access-token", out.Token.AccessToken)
}

func TestSessionCodec_AADBoundToSessionID(t *testing.T) {
	c := NewSessionCodec(testKeyring(t))
	enc, err := c.Encode("sess-A", sampleSession())
	require.NoError(t, err)

	// Same blob under a different session id must fail to decode.
	_, err = c.Decode("sess-B", enc)
	require.Error(t, err, "envelope must not decode under a different session id")

	// Same id decodes fine.
	_, err = c.Decode("sess-A", enc)
	require.NoError(t, err)
}

func TestSessionCodec_NilKeyringPlaintextFallback(t *testing.T) {
	c := NewSessionCodec(nil)
	in := sampleSession()

	enc, err := c.Encode("sess-1", in)
	require.NoError(t, err)
	assert.False(t, crypto.IsEnvelope(enc), "nil keyring must write plaintext JSON")

	out, err := c.Decode("sess-1", enc)
	require.NoError(t, err)
	assert.Equal(t, in.UserSub, out.UserSub)
}

func TestSessionCodec_CorruptEnvelopeErrors(t *testing.T) {
	c := NewSessionCodec(testKeyring(t))
	enc, err := c.Encode("sess-1", sampleSession())
	require.NoError(t, err)
	enc[len(enc)-3] ^= 0xFF // corrupt inside the base64 ct

	_, err = c.Decode("sess-1", enc)
	require.Error(t, err, "corrupt envelope must not decode")
}
