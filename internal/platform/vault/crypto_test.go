package vault

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	// Set encryption key (32 bytes = 64 hex chars)
	key := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	os.Setenv("CHATPLATFORM_ENCRYPTION_KEY", key)
	defer os.Unsetenv("CHATPLATFORM_ENCRYPTION_KEY")

	plaintext := []byte("my-super-secret-api-key")

	encrypted, err := Encrypt(plaintext)
	require.NoError(t, err)
	assert.NotNil(t, encrypted)
	assert.NotEqual(t, plaintext, encrypted, "encrypted should differ from plaintext")

	decrypted, err := Decrypt(encrypted)
	require.NoError(t, err)
	assert.Equal(t, plaintext, decrypted, "decrypt should recover original")
}

func TestEncryptNoKey(t *testing.T) {
	os.Unsetenv("CHATPLATFORM_ENCRYPTION_KEY")

	_, err := Encrypt([]byte("test"))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not set")
}

func TestDecryptShortCiphertext(t *testing.T) {
	key := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	os.Setenv("CHATPLATFORM_ENCRYPTION_KEY", key)
	defer os.Unsetenv("CHATPLATFORM_ENCRYPTION_KEY")

	_, err := Decrypt([]byte("short"))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "too short")
}
