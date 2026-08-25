package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"sync"
)

var (
	encKeyMu sync.RWMutex
	encKey   []byte
)

// SetEncryptionKey installs the resolved 32-byte AES-256 key used by Encrypt and
// Decrypt. Called once at startup after secret resolution (Vault-preferred, env
// fallback). Callers that never set it fall back to CHATPLATFORM_ENCRYPTION_KEY
// (dev/tests). TM-008.
func SetEncryptionKey(key []byte) {
	encKeyMu.Lock()
	encKey = key
	encKeyMu.Unlock()
}

// resolveKey returns the installed key, or decodes CHATPLATFORM_ENCRYPTION_KEY
// as a fallback. It enforces the 32-byte length in both paths.
func resolveKey() ([]byte, error) {
	encKeyMu.RLock()
	k := encKey
	encKeyMu.RUnlock()
	if len(k) == 32 {
		return k, nil
	}
	keyHex := os.Getenv("CHATPLATFORM_ENCRYPTION_KEY")
	if keyHex == "" {
		return nil, fmt.Errorf("CHATPLATFORM_ENCRYPTION_KEY not set")
	}
	key, err := hex.DecodeString(keyHex)
	if err != nil {
		return nil, fmt.Errorf("invalid encryption key: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("encryption key must be 32 bytes (64 hex chars)")
	}
	return key, nil
}

// Encrypt encrypts data with AES-256-GCM using the key from CHATPLATFORM_ENCRYPTION_KEY
func Encrypt(plaintext []byte) ([]byte, error) {
	key, err := resolveKey()
	if err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}

	ciphertext := gcm.Seal(nonce, nonce, plaintext, nil)
	return ciphertext, nil
}

// Decrypt decrypts data encrypted with Encrypt
func Decrypt(ciphertext []byte) ([]byte, error) {
	key, err := resolveKey()
	if err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, fmt.Errorf("ciphertext too short")
	}

	nonce, ciphertext := ciphertext[:nonceSize], ciphertext[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt failed: %w", err)
	}

	return plaintext, nil
}
