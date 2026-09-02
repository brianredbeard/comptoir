package crypto

import "encoding/binary"

// AAD binds a ciphertext to exactly one logical location. It is passed as GCM
// additional data at both seal and open; a mismatch on any axis makes open fail,
// so a ciphertext cannot be moved between rows, columns, tenants, or object
// types. The AAD is never stored in the envelope — it is always reconstructed
// from the surrounding row.
type AAD struct {
	Purpose    string // MUST equal the key's purpose and the envelope Purpose
	ObjectType string // "session" | "message" | "attachment" | ...
	RowID      string // primary key of the row (or document_id:chunk_index)
	Column     string // "data" | "content" | "extracted_content" | "file"
	Tenant     string // workspace/scoping id where available; else ""
}

// Bytes is a canonical, injective encoding (fixed field order, each field
// length-prefixed with a 4-byte big-endian length) so distinct tuples never
// collide. Used verbatim as the GCM AAD.
func (a AAD) Bytes() []byte {
	fields := []string{a.Purpose, a.ObjectType, a.RowID, a.Column, a.Tenant}
	n := 0
	for _, f := range fields {
		n += 4 + len(f)
	}
	out := make([]byte, 0, n)
	var lp [4]byte
	for _, f := range fields {
		binary.BigEndian.PutUint32(lp[:], uint32(len(f)))
		out = append(out, lp[:]...)
		out = append(out, f...)
	}
	return out
}
