package crypto

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func testMaster() []byte {
	m := make([]byte, 32)
	for i := range m {
		m[i] = byte(i + 1)
	}
	return m
}

func sessionAAD(rowID string) AAD {
	return AAD{Purpose: PurposeSession, ObjectType: "session", RowID: rowID, Column: "data"}
}

func mustKeyring(t *testing.T) *Keyring {
	t.Helper()
	kr, err := LoadKeyring(KeyringConfig{Master: testMaster(), MasterKid: "m1", RequireKey: true})
	if err != nil {
		t.Fatalf("LoadKeyring: %v", err)
	}
	return kr
}

func TestSealOpen_BinaryRoundTrip(t *testing.T) {
	kr := mustKeyring(t)
	aad := AAD{Purpose: PurposeContent, ObjectType: "message", RowID: "m1", Column: "content", Tenant: "ws1"}
	pt := []byte("hello binary world")

	sealed, err := Seal(kr, aad, pt)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if !IsEnvelope(sealed) {
		t.Fatal("sealed bytes must be an envelope")
	}
	if bytes.Contains(sealed, pt) {
		t.Fatal("plaintext must not appear in ciphertext")
	}
	got, err := Open(kr, aad, sealed)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if !bytes.Equal(got, pt) {
		t.Fatalf("round-trip mismatch: %q", got)
	}
}

func TestSealOpen_JSONRoundTrip(t *testing.T) {
	kr := mustKeyring(t)
	aad := sessionAAD("sess-1")
	pt := []byte(`{"secret":"tok"}`)

	sealed, err := SealJSON(kr, aad, pt)
	if err != nil {
		t.Fatalf("SealJSON: %v", err)
	}
	if !IsEnvelope(sealed) {
		t.Fatal("sealed json must be an envelope")
	}
	if bytes.Contains(sealed, []byte("tok")) {
		t.Fatal("plaintext must not appear in json envelope")
	}
	// Confirm framing shape.
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(sealed, &shape); err != nil {
		t.Fatalf("json envelope not valid json: %v", err)
	}
	for _, k := range []string{"kid", "p", "n", "ct"} {
		if _, ok := shape[k]; !ok {
			t.Fatalf("json envelope missing key %q", k)
		}
	}
	got, err := OpenJSON(kr, aad, sealed)
	if err != nil {
		t.Fatalf("OpenJSON: %v", err)
	}
	if !bytes.Equal(got, pt) {
		t.Fatalf("round-trip mismatch: %q", got)
	}
}

func TestOpen_AADMismatchFails(t *testing.T) {
	kr := mustKeyring(t)
	base := AAD{Purpose: PurposeContent, ObjectType: "message", RowID: "rowA", Column: "content", Tenant: "ws1"}
	sealed, err := Seal(kr, base, []byte("data"))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	// One negative per axis.
	mismatches := map[string]AAD{
		"rowID":      {Purpose: PurposeContent, ObjectType: "message", RowID: "rowB", Column: "content", Tenant: "ws1"},
		"column":     {Purpose: PurposeContent, ObjectType: "message", RowID: "rowA", Column: "extracted_content", Tenant: "ws1"},
		"objectType": {Purpose: PurposeContent, ObjectType: "attachment", RowID: "rowA", Column: "content", Tenant: "ws1"},
		"tenant":     {Purpose: PurposeContent, ObjectType: "message", RowID: "rowA", Column: "content", Tenant: "ws2"},
	}
	for name, aad := range mismatches {
		if _, err := Open(kr, aad, sealed); err == nil {
			t.Fatalf("expected Open to fail on %s mismatch", name)
		}
	}
	// Sanity: exact AAD opens.
	if _, err := Open(kr, base, sealed); err != nil {
		t.Fatalf("exact AAD must open: %v", err)
	}
}

func TestPurposeMismatchFails(t *testing.T) {
	kr := mustKeyring(t)
	// Seal as session, attempt to open with a content-purpose AAD.
	sealed, err := SealJSON(kr, sessionAAD("s1"), []byte("x"))
	if err != nil {
		t.Fatalf("SealJSON: %v", err)
	}
	badAAD := AAD{Purpose: PurposeContent, ObjectType: "session", RowID: "s1", Column: "data"}
	if _, err := OpenJSON(kr, badAAD, sealed); err == nil {
		t.Fatal("expected purpose mismatch to fail")
	}
}

func TestPerPurposeKeysDiffer(t *testing.T) {
	kr := mustKeyring(t)
	ks, err := kr.Primary(PurposeSession)
	if err != nil {
		t.Fatal(err)
	}
	kc, err := kr.Primary(PurposeContent)
	if err != nil {
		t.Fatal(err)
	}
	if ks.Kid == kc.Kid {
		t.Fatal("per-purpose kids must differ")
	}
	if bytes.Equal(ks.secret, kc.secret) {
		t.Fatal("per-purpose derived keys must differ (HKDF domain separation)")
	}
}

func TestDualReadRotation(t *testing.T) {
	kr := mustKeyring(t)
	aad := sessionAAD("s1")
	oldKid, _ := kr.Primary(PurposeSession)
	oldSealed, err := SealJSON(kr, aad, []byte("old"))
	if err != nil {
		t.Fatalf("SealJSON old: %v", err)
	}

	// Rotate: add a new master generation and flip primary.
	newMaster := make([]byte, 32)
	for i := range newMaster {
		newMaster[i] = byte(200 - i)
	}
	if err := kr.AddMasterKey(newMaster, "m2", true); err != nil {
		t.Fatalf("AddMasterKey: %v", err)
	}
	newKid, _ := kr.Primary(PurposeSession)
	if newKid.Kid == oldKid.Kid {
		t.Fatal("primary kid must change after rotation")
	}

	// New write uses the new kid.
	newSealed, err := SealJSON(kr, aad, []byte("new"))
	if err != nil {
		t.Fatalf("SealJSON new: %v", err)
	}

	// Old-kid ciphertext still opens (dual-read).
	got, err := OpenJSON(kr, aad, oldSealed)
	if err != nil {
		t.Fatalf("dual-read of old kid failed: %v", err)
	}
	if string(got) != "old" {
		t.Fatalf("old round-trip mismatch: %q", got)
	}
	got2, err := OpenJSON(kr, aad, newSealed)
	if err != nil {
		t.Fatalf("open new failed: %v", err)
	}
	if string(got2) != "new" {
		t.Fatalf("new round-trip mismatch: %q", got2)
	}
}

func TestUnknownKidFails(t *testing.T) {
	kr := mustKeyring(t)
	if _, err := kr.ByKid("does-not-exist"); err == nil {
		t.Fatal("expected error for unknown kid")
	}
}

func TestOpen_MalformedInput(t *testing.T) {
	kr := mustKeyring(t)
	aad := sessionAAD("s1")

	// Legacy plaintext (bare JSON) → ErrNotEnvelope on JSON path.
	if _, err := OpenJSON(kr, aad, []byte(`{"UserSub":"u"}`)); !errors.Is(err, ErrNotEnvelope) {
		t.Fatalf("expected ErrNotEnvelope for bare JSON, got %v", err)
	}
	// Legacy nonce||ct (no magic) → ErrNotEnvelope on binary path.
	if _, err := Open(kr, aad, []byte("random-not-magic-bytes")); !errors.Is(err, ErrNotEnvelope) {
		t.Fatalf("expected ErrNotEnvelope for non-magic binary, got %v", err)
	}
	// Truncated CPE1 envelope → parse error (not ErrNotEnvelope).
	trunc := append([]byte{}, magic...)
	if _, err := Open(kr, aad, trunc); err == nil {
		t.Fatal("expected error for truncated envelope")
	}
	// Tampered ciphertext → open failure (auth tag).
	sealed, _ := Seal(kr, aad, []byte("data"))
	sealed[len(sealed)-1] ^= 0xFF
	if _, err := Open(kr, aad, sealed); err == nil {
		t.Fatal("expected open failure on tampered ciphertext")
	}
}

func TestIsEnvelope_LegacySniff(t *testing.T) {
	if IsEnvelope([]byte(`{"UserSub":"u","Email":"e"}`)) {
		t.Fatal("bare SessionData JSON must not be an envelope")
	}
	if IsEnvelope([]byte("plain nonce||ct bytes")) {
		t.Fatal("bare bytes must not be an envelope")
	}
	if IsEnvelope(nil) {
		t.Fatal("nil must not be an envelope")
	}
	kr := mustKeyring(t)
	sealedBin, _ := Seal(kr, sessionAAD("s1"), []byte("x"))
	if !IsEnvelope(sealedBin) {
		t.Fatal("binary envelope must sniff true")
	}
	sealedJSON, _ := SealJSON(kr, sessionAAD("s1"), []byte("x"))
	if !IsEnvelope(sealedJSON) {
		t.Fatal("json envelope must sniff true")
	}
}

func TestLoadKeyring_DevAndValidation(t *testing.T) {
	// Dev: empty master, RequireKey false → nil keyring, no error.
	kr, err := LoadKeyring(KeyringConfig{})
	if err != nil || kr != nil {
		t.Fatalf("dev load: kr=%v err=%v", kr, err)
	}
	// Fail-closed: empty master, RequireKey true → error.
	if _, err := LoadKeyring(KeyringConfig{RequireKey: true}); err == nil {
		t.Fatal("expected fail-closed error for missing key")
	}
	// Wrong length master → error.
	if _, err := LoadKeyring(KeyringConfig{Master: []byte("short")}); err == nil {
		t.Fatal("expected error for short master")
	}
}

func TestAAD_Bytes_Injective(t *testing.T) {
	// Field-boundary shifting must not collide.
	a := AAD{Purpose: "p", ObjectType: "ab", RowID: "c"}
	b := AAD{Purpose: "p", ObjectType: "a", RowID: "bc"}
	if bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("AAD.Bytes must be injective across field boundaries")
	}
}
