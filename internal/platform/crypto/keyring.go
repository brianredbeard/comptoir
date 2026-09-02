package crypto

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"sync"

	"golang.org/x/crypto/hkdf"
)

// derivedPurposes are the purposes a single provisioned master derives at load.
var derivedPurposes = []string{PurposeSession, PurposeContent, PurposeProviderCred}

// hkdfInfoPrefix domain-separates the derivation namespace.
const hkdfInfoPrefix = "chatplatform/crypto/v1/"

// Key is one AES-256 key with a stable identifier and a purpose.
type Key struct {
	Kid     string // stable identifier
	Purpose string // "session" | "content" | "provider-cred"
	secret  []byte // 32 bytes, AES-256
	Primary bool   // the single write key for its purpose
}

// Keyring holds keys addressable by kid and, per purpose, the current write kid.
// Multiple kids per purpose coexist so a dual-read window survives rotation.
type Keyring struct {
	mu      sync.RWMutex
	keys    map[string]Key    // kid -> Key
	primary map[string]string // purpose -> primary kid
}

// KeyringConfig configures LoadKeyring.
type KeyringConfig struct {
	// Master is a 32-byte provisioned master secret; per-purpose keys are
	// HKDF-derived from it. If empty, LoadKeyring returns a nil keyring unless
	// RequireKey is set (dev fall-through to plaintext).
	Master []byte
	// MasterKid names the master generation; it becomes part of each derived
	// kid so rotation to a new master is a kid transition. Defaults to "m1".
	MasterKid string
	// RequireKey makes LoadKeyring fail closed when no key material is present.
	RequireKey bool
}

// derivedKid returns the purpose-scoped kid for a master generation, e.g.
// "session-m1". Purpose-scoped kids match the design's own examples
// (kid="sess-...") and keep the by-kid map unambiguous.
func derivedKid(masterKid, purpose string) string {
	return purpose + "-" + masterKid
}

// deriveKey derives a 32-byte AES-256 key via HKDF-SHA256:
//
//	secret(kid, purpose) = HKDF(ikm=master, salt=kid, info="chatplatform/crypto/v1/"+purpose)[:32]
func deriveKey(master []byte, kid, purpose string) ([]byte, error) {
	r := hkdf.New(sha256.New, master, []byte(kid), []byte(hkdfInfoPrefix+purpose))
	out := make([]byte, 32)
	if _, err := io.ReadFull(r, out); err != nil {
		return nil, fmt.Errorf("crypto: hkdf: %w", err)
	}
	return out, nil
}

func newKeyring() *Keyring {
	return &Keyring{keys: make(map[string]Key), primary: make(map[string]string)}
}

// LoadKeyring builds a Keyring from a resolved master secret. Called once at
// boot after vault.ResolveSecret. Returns (nil, nil) in dev when no master is
// present and RequireKey is false, so callers fall back to plaintext dual-read.
func LoadKeyring(cfg KeyringConfig) (*Keyring, error) {
	if len(cfg.Master) == 0 {
		if cfg.RequireKey {
			return nil, errors.New("crypto: no key material and RequireKey set")
		}
		return nil, nil
	}
	if len(cfg.Master) != 32 {
		return nil, fmt.Errorf("crypto: master key must be 32 bytes, got %d", len(cfg.Master))
	}
	kr := newKeyring()
	if err := kr.AddMasterKey(cfg.Master, cfg.MasterKid, true); err != nil {
		return nil, err
	}
	return kr, nil
}

// AddMasterKey derives per-purpose keys for a master generation and adds them to
// the keyring. When makePrimary is true (or no primary exists yet for a purpose)
// the derived kid becomes the write key for that purpose — this is how rotation
// flips to a new generation while old kids stay resident for dual-read.
func (kr *Keyring) AddMasterKey(master []byte, masterKid string, makePrimary bool) error {
	if len(master) != 32 {
		return fmt.Errorf("crypto: master key must be 32 bytes, got %d", len(master))
	}
	if masterKid == "" {
		masterKid = "m1"
	}
	kr.mu.Lock()
	defer kr.mu.Unlock()
	for _, purpose := range derivedPurposes {
		kid := derivedKid(masterKid, purpose)
		secret, err := deriveKey(master, kid, purpose)
		if err != nil {
			return err
		}
		primary := makePrimary || kr.primary[purpose] == ""
		kr.keys[kid] = Key{Kid: kid, Purpose: purpose, secret: secret, Primary: primary}
		if primary {
			// Demote any previous primary for this purpose.
			if prev, ok := kr.primary[purpose]; ok && prev != kid {
				k := kr.keys[prev]
				k.Primary = false
				kr.keys[prev] = k
			}
			kr.primary[purpose] = kid
		}
	}
	return nil
}

// Primary returns the current write key for a purpose.
func (kr *Keyring) Primary(purpose string) (Key, error) {
	kr.mu.RLock()
	defer kr.mu.RUnlock()
	kid, ok := kr.primary[purpose]
	if !ok {
		return Key{}, fmt.Errorf("crypto: no primary key for purpose %q", purpose)
	}
	return kr.keys[kid], nil
}

// ByKid returns the key for a kid (used on the read/dual-read path).
func (kr *Keyring) ByKid(kid string) (Key, error) {
	kr.mu.RLock()
	defer kr.mu.RUnlock()
	k, ok := kr.keys[kid]
	if !ok {
		return Key{}, fmt.Errorf("crypto: unknown kid %q", kid)
	}
	return k, nil
}
