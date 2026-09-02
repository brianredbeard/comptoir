package auth

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/redhat/chatplatform/internal/platform/crypto"
)

// SessionCodec centralizes encode/decode of SessionData for the sessions.data
// JSONB column. It is the single place that seals/opens session blobs, and is
// used by BOTH PostgresSessionStore (Create/Get) and PostgresStepUpStore
// (Complete) so a step-up write cannot silently downgrade an encrypted row to
// plaintext (TM-019 BLOCKING fix).
//
// AAD binds the session id, so a session blob cannot be moved to another row.
// The codec is dual-read: a legacy bare-JSON row (no envelope) still decodes,
// aging out within one sessionMaxAge window; no backfill is required.
//
// A nil keyring (dev, no provisioned key) makes Encode write plaintext JSON and
// Decode read plaintext — the same dual-read fallback, so nothing crashes when
// the key is absent.
type SessionCodec struct {
	kr *crypto.Keyring
}

// NewSessionCodec builds a codec over the boot-time keyring. kr may be nil in
// dev (plaintext fallback).
func NewSessionCodec(kr *crypto.Keyring) *SessionCodec {
	return &SessionCodec{kr: kr}
}

// sessionAAD binds a session blob to its row id (sessions are global; Tenant="").
func sessionAAD(id string) crypto.AAD {
	return crypto.AAD{
		Purpose:    crypto.PurposeSession,
		ObjectType: "session",
		RowID:      id,
		Column:     "data",
		Tenant:     "",
	}
}

// Encode marshals SessionData and seals it as a JSON envelope bound to id. With
// a nil keyring it returns plaintext JSON (dev fallback).
func (c *SessionCodec) Encode(id string, d *SessionData) ([]byte, error) {
	blob, err := json.Marshal(d)
	if err != nil {
		return nil, fmt.Errorf("marshal session data: %w", err)
	}
	if c.kr == nil {
		return blob, nil
	}
	sealed, err := crypto.SealJSON(c.kr, sessionAAD(id), blob)
	if err != nil {
		return nil, fmt.Errorf("seal session data: %w", err)
	}
	return sealed, nil
}

// Decode opens an envelope bound to id; during the dual-read window it accepts a
// legacy plaintext row (ErrNotEnvelope → unmarshal the bytes directly).
func (c *SessionCodec) Decode(id string, raw []byte) (*SessionData, error) {
	pt := raw
	if c.kr != nil {
		opened, err := crypto.OpenJSON(c.kr, sessionAAD(id), raw)
		switch {
		case errors.Is(err, crypto.ErrNotEnvelope):
			pt = raw // legacy plaintext row
		case err != nil:
			return nil, err
		default:
			pt = opened
		}
	} else if crypto.IsEnvelope(raw) {
		// An envelope exists but no key is configured to open it.
		return nil, errors.New("session: encrypted row but no keyring configured")
	}
	var d SessionData
	if err := json.Unmarshal(pt, &d); err != nil {
		return nil, fmt.Errorf("unmarshal session data: %w", err)
	}
	return &d, nil
}

// effectiveSessionCodec returns c if non-nil, else a plaintext-only codec. This
// lets stores constructed without an explicit codec (e.g. legacy tests, dev)
// still round-trip via the same path.
func effectiveSessionCodec(c *SessionCodec) *SessionCodec {
	if c != nil {
		return c
	}
	return &SessionCodec{}
}
