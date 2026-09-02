// Package crypto provides the shared encryption-at-rest foundation for the
// platform: a self-describing AEAD envelope, a keyring with HKDF-derived
// per-purpose keys, and AAD-context binding so a ciphertext cannot be moved
// between rows, columns, tenants, or object types.
//
// It is additive to internal/platform/vault (which retains the legacy no-AAD
// single-key Encrypt/Decrypt used by provider credentials). New encryption-at-
// rest work (TM-019 sessions, TM-018 content) builds on this package.
//
// Two interchangeable serializations exist over the same Envelope:
//   - binary framing (Seal/Open) for BYTEA columns, files, etc.
//   - JSON framing (SealJSON/OpenJSON) for existing JSONB columns.
//
// Both fold an AAD (purpose + location tuple) into the GCM tag. Because GCM
// authenticates but does not encrypt the AAD, the AAD is never stored: callers
// rebuild it from the surrounding row at open time, which is precisely what
// binds a ciphertext to exactly one logical location.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Purpose domain separators. Each derives a cryptographically independent key.
const (
	PurposeSession      = "session"
	PurposeContent      = "content"
	PurposeProviderCred = "provider-cred"
)

// ErrNotEnvelope is returned by Open/OpenJSON when handed legacy plaintext (not
// a CPE1 binary or JSON envelope), so callers can drive a dual-read fallback and
// distinguish "legacy row" from "tampered ciphertext".
var ErrNotEnvelope = errors.New("crypto: not an envelope")

// seal builds an Envelope for plaintext using the primary key for aad.Purpose.
func seal(kr *Keyring, aad AAD, plaintext []byte) (*Envelope, error) {
	if kr == nil {
		return nil, errors.New("crypto: nil keyring")
	}
	key, err := kr.Primary(aad.Purpose)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key.secret)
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
	ct := gcm.Seal(nil, nonce, plaintext, aad.Bytes())
	return &Envelope{Kid: key.Kid, Purpose: aad.Purpose, Nonce: nonce, CT: ct}, nil
}

// open decrypts an already-parsed Envelope using the AAD rebuilt from the row.
func open(kr *Keyring, aad AAD, env *Envelope) ([]byte, error) {
	if kr == nil {
		return nil, errors.New("crypto: nil keyring")
	}
	if env.Purpose != aad.Purpose {
		return nil, fmt.Errorf("crypto: envelope purpose %q != aad purpose %q", env.Purpose, aad.Purpose)
	}
	key, err := kr.ByKid(env.Kid)
	if err != nil {
		return nil, err
	}
	if key.Purpose != env.Purpose {
		return nil, fmt.Errorf("crypto: key purpose %q != envelope purpose %q", key.Purpose, env.Purpose)
	}
	block, err := aes.NewCipher(key.secret)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(env.Nonce) != gcm.NonceSize() {
		return nil, fmt.Errorf("crypto: bad nonce length %d", len(env.Nonce))
	}
	pt, err := gcm.Open(nil, env.Nonce, env.CT, aad.Bytes())
	if err != nil {
		return nil, fmt.Errorf("crypto: open failed: %w", err)
	}
	return pt, nil
}

// Seal encrypts plaintext into a CPE1 binary envelope bound to aad. It uses the
// primary key for aad.Purpose.
func Seal(kr *Keyring, aad AAD, plaintext []byte) ([]byte, error) {
	env, err := seal(kr, aad, plaintext)
	if err != nil {
		return nil, err
	}
	return env.MarshalBinary(), nil
}

// Open decrypts a CPE1 binary envelope, rebuilding the AAD from the caller's
// row. Returns ErrNotEnvelope for legacy plaintext input.
func Open(kr *Keyring, aad AAD, envelope []byte) ([]byte, error) {
	env, err := unmarshalBinaryEnvelope(envelope)
	if err != nil {
		return nil, err // ErrNotEnvelope or a parse error
	}
	return open(kr, aad, env)
}

// SealJSON encrypts plaintext into a JSON envelope bound to aad, for JSONB
// columns (e.g. sessions.data).
func SealJSON(kr *Keyring, aad AAD, plaintext []byte) (json.RawMessage, error) {
	env, err := seal(kr, aad, plaintext)
	if err != nil {
		return nil, err
	}
	return env.MarshalJSONEnvelope()
}

// OpenJSON decrypts a JSON envelope, rebuilding the AAD from the caller's row.
// Returns ErrNotEnvelope for a legacy bare-JSON row (no "kid" key).
func OpenJSON(kr *Keyring, aad AAD, envelope json.RawMessage) ([]byte, error) {
	env, err := unmarshalJSONEnvelope(envelope)
	if err != nil {
		return nil, err // ErrNotEnvelope or a parse error
	}
	return open(kr, aad, env)
}
