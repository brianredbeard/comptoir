package crypto

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// magic prefixes the binary framing and doubles as the format version and the
// legacy sniff. Any BYTEA value not starting with this is treated as legacy.
var magic = []byte("CPE1")

// Envelope is the on-the-wire form of one sealed value. The AAD is deliberately
// NOT carried here: it is reconstructed from the row at open time, which is what
// binds a ciphertext to its location.
type Envelope struct {
	Kid     string // key identifier, selects the key (NOT a version int)
	Purpose string // domain separator: "session" | "content" | "provider-cred"
	Nonce   []byte // 12-byte GCM nonce
	CT      []byte // ciphertext || GCM tag
}

// MarshalBinary encodes the envelope in the binary framing:
//
//	magic "CPE1" (4) | kidLen (1) | kid | purposeLen (1) | purpose | nonce (12) | ct...
func (e *Envelope) MarshalBinary() []byte {
	var b bytes.Buffer
	b.Write(magic)
	b.WriteByte(byte(len(e.Kid)))
	b.WriteString(e.Kid)
	b.WriteByte(byte(len(e.Purpose)))
	b.WriteString(e.Purpose)
	b.Write(e.Nonce)
	b.Write(e.CT)
	return b.Bytes()
}

// unmarshalBinaryEnvelope parses the binary framing. It returns ErrNotEnvelope
// for input that does not carry the CPE1 magic (legacy plaintext / nonce||ct).
func unmarshalBinaryEnvelope(b []byte) (*Envelope, error) {
	if len(b) < len(magic) || !bytes.Equal(b[:len(magic)], magic) {
		return nil, ErrNotEnvelope
	}
	p := b[len(magic):]
	if len(p) < 1 {
		return nil, errors.New("crypto: truncated envelope (kid len)")
	}
	kidLen := int(p[0])
	p = p[1:]
	if len(p) < kidLen {
		return nil, errors.New("crypto: truncated envelope (kid)")
	}
	kid := string(p[:kidLen])
	p = p[kidLen:]
	if len(p) < 1 {
		return nil, errors.New("crypto: truncated envelope (purpose len)")
	}
	purposeLen := int(p[0])
	p = p[1:]
	if len(p) < purposeLen {
		return nil, errors.New("crypto: truncated envelope (purpose)")
	}
	purpose := string(p[:purposeLen])
	p = p[purposeLen:]
	const nonceLen = 12
	if len(p) < nonceLen {
		return nil, errors.New("crypto: truncated envelope (nonce)")
	}
	nonce := append([]byte(nil), p[:nonceLen]...)
	ct := append([]byte(nil), p[nonceLen:]...)
	if len(ct) == 0 {
		return nil, errors.New("crypto: truncated envelope (ciphertext)")
	}
	return &Envelope{Kid: kid, Purpose: purpose, Nonce: nonce, CT: ct}, nil
}

// jsonEnvelope is the JSON framing. []byte fields are base64-encoded by
// encoding/json automatically.
type jsonEnvelope struct {
	Kid string `json:"kid"`
	P   string `json:"p"`
	N   []byte `json:"n"`
	CT  []byte `json:"ct"`
}

// MarshalJSONEnvelope encodes the envelope as {"kid","p","n","ct"} JSON.
func (e *Envelope) MarshalJSONEnvelope() (json.RawMessage, error) {
	return json.Marshal(jsonEnvelope{Kid: e.Kid, P: e.Purpose, N: e.Nonce, CT: e.CT})
}

// unmarshalJSONEnvelope parses the JSON framing. A legacy row is bare
// SessionData JSON with no "kid" key → ErrNotEnvelope. A row that DOES claim to
// be an envelope (has a "kid") but is otherwise malformed returns a real error
// (fail closed) rather than ErrNotEnvelope, so a corrupted encrypted row can
// never be silently misread as legacy plaintext.
func unmarshalJSONEnvelope(b []byte) (*Envelope, error) {
	trimmed := bytes.TrimLeft(b, " \t\r\n")
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, ErrNotEnvelope
	}
	// Probe for the "kid" discriminator without failing on non-envelope JSON.
	var probe struct {
		Kid *string `json:"kid"`
	}
	if err := json.Unmarshal(b, &probe); err != nil || probe.Kid == nil {
		return nil, ErrNotEnvelope
	}
	// It claims to be an envelope: from here, any defect is a real error.
	var je jsonEnvelope
	if err := json.Unmarshal(b, &je); err != nil {
		return nil, fmt.Errorf("crypto: malformed json envelope: %w", err)
	}
	if je.Kid == "" || len(je.CT) == 0 {
		return nil, errors.New("crypto: incomplete json envelope")
	}
	if len(je.N) == 0 {
		return nil, errors.New("crypto: json envelope missing nonce")
	}
	return &Envelope{Kid: je.Kid, Purpose: je.P, Nonce: je.N, CT: je.CT}, nil
}

// IsEnvelope reports whether b is a CPE1 binary or JSON envelope (vs legacy
// plaintext). Callers use it to drive the dual-read fallback.
func IsEnvelope(b []byte) bool {
	if len(b) >= len(magic) && bytes.Equal(b[:len(magic)], magic) {
		return true
	}
	_, err := unmarshalJSONEnvelope(b)
	return err == nil
}
