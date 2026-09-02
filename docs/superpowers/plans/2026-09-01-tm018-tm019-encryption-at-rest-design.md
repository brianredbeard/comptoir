# TM-019 — Encryption at Rest for Session Tokens (+ shared crypto foundation)

**Status:** Design (read-only research). No code changed by this document.
**Scope:** TM-019 (session OAuth tokens plaintext at rest) and the **shared AEAD envelope + keyring** that both TM-019 and TM-018 build on.
**Split:** TM-018 (content, attachments, embeddings at rest) moved to its own storage-encryption design: `docs/superpowers/plans/2026-09-01-tm018-content-at-rest-design.md`. That doc depends on §3 (shared crypto foundation) here.
**Related:** Threat-model v11 remediation — TM-019 (short) and Phase H TM-018 ("NEEDS DESIGN, LONG"), see `docs/superpowers/plans/2026-09-01-threat-model-v11-remediation.md:38,40-41`.

---

## 1. Problem statement

- **TM-019:** `SessionData.Token` (an `*oauth2.Token`, i.e. the live OAuth access/refresh token) is serialized with `json.Marshal` straight into the `sessions.data` JSONB column in cleartext (`internal/auth/session_postgres.go:47-55`). Anyone with read access to the Postgres `sessions` table (backup, replica, DBA, SQL injection, stolen volume) obtains live upstream OAuth tokens — plus `Email`/`Groups`/`UserSub` PII.
- **Foundation gap (blocks both TM-019 and TM-018):** the existing AES-GCM primitive (`internal/platform/vault/crypto.go`) is **not sufficient** as the encryption-at-rest mechanism. It:
  - uses **no AAD** — `gcm.Seal(nonce, nonce, plaintext, nil)` (`crypto.go:74`), so ciphertext is not bound to its row/column/tenant/object and can be **cut-and-pasted** between rows, columns, tenants, or object types and will still authenticate;
  - has **one process-wide key** for every purpose (`crypto.go:14-27`) — provider credentials, and (proposed) sessions and content would all share one key, so a single key compromise is total and there is no domain separation;
  - carries only an implicit format, not a **key identifier** — the old plan's `{v:1}` int marker (superseded below) cannot express "which key," so rotation to a genuinely new key with a dual-read window is impossible.

§3 designs the replacement — a versioned AEAD **envelope** with a **keyring** — precisely, as a new `internal/platform/crypto` package. §4 uses it to close TM-019.

---

## 2. What exists today (study, with citations)

### 2.1 The crypto primitive (and why it is not enough)

`internal/platform/vault/crypto.go`:
- `Encrypt(plaintext []byte) ([]byte, error)` — AES-256-GCM, random 12-byte nonce, returns `nonce || ciphertext` (`crypto.go:53-76`). **No AAD.**
- `Decrypt(ciphertext []byte) ([]byte, error)` — splits the nonce and `gcm.Open`s with `nil` AAD (`crypto.go:79-107`).
- Key resolution: a single process-wide 32-byte key installed once via `SetEncryptionKey` (`crypto.go:23-27`), `CHATPLATFORM_ENCRYPTION_KEY` hex fallback for dev/tests (`crypto.go:31-50`).
- Installed at boot: `cmd/server/main.go:144-160` (`vault.ResolveSecret(... "encryption_key" ...)` → `vault.SetEncryptionKey(key)`); non-dev fails closed on an insecure/missing key via `cfg.ValidateSecurity()` (`cmd/server/main.go:150-152`).

Existing callers (provider credentials): `internal/admin/model_store.go:268` (`vault.Encrypt`), `internal/admin/provider_store.go:186`, `internal/platform/llm/registry.go:135` (`vault.Decrypt`). These are the only production users today; the Python `ai-sidecar` does **not** hold the key.

### 2.2 TM-019 target — sessions

`internal/auth/session.go:20-30` — `SessionData{ UserSub, Email, DisplayName, Groups, Token *oauth2.Token, CreatedAt, AuthTime, StepUpAt, Acr }`.

`internal/auth/session_postgres.go`:
- `Create` marshals the **whole** struct into `sessions.data`: `json.Marshal(data)` → INSERT (`session_postgres.go:37-61`).
- `Get` reads `data`, checks `expires_at`, `json.Unmarshal`s it back (`session_postgres.go:64-86`).
- `Delete` is a plain DELETE (`session_postgres.go:89-96`).

Schema: `sessions.data` is `JSONB NOT NULL` (`internal/platform/db/migrations/000039_sessions_table.up.sql`). Rows are filtered only by `id` / `expires_at` — **no SQL ever reads a field out of `data`**, so the column is opaque to queries. Lifetime is short: `sessionMaxAge = 15 * 60` s (`session.go:16`), and `Get` enforces expiry (`session_postgres.go:76-78`).

**BLOCKING — a second, independent reader/writer of `sessions.data`:** `PostgresStepUpStore.Complete` does its own read-modify-write of the column, entirely outside the session store: it `SELECT data ... FOR UPDATE` (`stepup_store_postgres.go:89-92`), `json.Unmarshal`s into `SessionData` (`stepup_store_postgres.go:99-102`), mutates `StepUpAt`/`Acr` (`stepup_store_postgres.go:112-113`), `json.Marshal`s, and `UPDATE sessions SET data = ...` (`stepup_store_postgres.go:116-124`). If `Create`/`Get` start writing encrypted envelopes but `Complete` keeps reading/writing raw JSON, then after a step-up the row is **plaintext again** (silent downgrade), and before a step-up `Complete` would fail to `json.Unmarshal` an envelope. **Both call sites must share one codec** — see §4.1.

`MemorySessionStore` (`session.go:32-92`) is RAM-only; not an at-rest store, out of scope.

---

## 3. Shared crypto foundation — versioned AEAD envelope + keyring

New package `internal/platform/crypto` (import path `github.com/redhat/chatplatform/internal/platform/crypto`). `internal/platform/vault` keeps `Encrypt`/`Decrypt` for the legacy provider-credential ciphertext (§3.6) and gains a keyring loader. Nothing in this package reaches the sidecar; the sidecar-side variant is specified in the TM-018 doc.

### 3.1 Envelope

Self-describing, carries the key id and purpose; AAD is **not** stored (it is reconstructed from the row at open time — that is what binds ciphertext to its location).

```go
// Envelope is the on-the-wire form of one sealed value.
type Envelope struct {
    Kid     string // key identifier (e.g. "sess-2026-09"), selects the key; NOT a version int
    Purpose string // domain separator: "session" | "content" | "provider-cred"
    Nonce   []byte // 12-byte GCM nonce
    CT      []byte // ciphertext || GCM tag
}
```

Two interchangeable serializations over the same struct (pick per storage type):

- **Binary framing** (for `BYTEA`, files, anything not JSONB):
  `magic "CPE1" (4) | kidLen (1) | kid | purposeLen (1) | purpose | nonce (12) | ct...`
  The `CPE1` magic doubles as the format version and as the legacy sniff (§4.2).
- **JSON envelope** (for the existing `JSONB` `sessions.data`, avoids a destructive column-type migration):
  `{"kid":"sess-2026-09","p":"session","n":"<b64>","ct":"<b64>"}`.
  A legacy row is bare `SessionData` JSON with no `kid` key → distinguishable.

**One envelope = one AES-GCM authentication over the whole value.** Both framings above seal a value as a **single** GCM ciphertext+tag; the tag authenticates the entire payload, so `Open` must read the whole envelope before releasing any plaintext. This is fine for the bounded values here (sessions, message text, ≤32 MB attachments — buffer and `Open` whole). It is **not** a streaming format: you cannot emit plaintext from one envelope chunk-wise without releasing unauthenticated bytes. For any future case that must encrypt a value too large to buffer, use a distinct **chunked-record AEAD container** (per-record nonce + AAD binding `{file id, chunk index, total length}`), specified in the TM-018 content-at-rest doc §3.5 — do **not** stretch this single-envelope format to stream.

### 3.2 AAD context binding

The AAD is the **domain separator + location tuple**, passed as GCM additional data. Because GCM authenticates (but does not encrypt) the AAD, a ciphertext sealed for one location fails to open at any other — it cannot be moved between rows, columns, tenants, or object types.

```go
// AAD binds a ciphertext to exactly one logical location.
type AAD struct {
    Purpose    string // MUST equal the key's purpose and the envelope Purpose
    ObjectType string // "session" | "message" | "attachment" | "attachment_file" | "document_chunk"
    RowID      string // primary key of the row (or document_id:chunk_index for chunks)
    Column     string // "data" | "content" | "extracted_content" | "file"
    Tenant     string // workspace id where available; else the nearest scoping id (see note)
}

// Bytes is a canonical, injective encoding (length-prefixed fields, fixed order)
// so distinct tuples never collide. Used verbatim as the GCM AAD.
func (a AAD) Bytes() []byte
```

- At **seal**, the caller builds the AAD from the row it is about to write; the tuple is folded into the GCM tag.
- At **open**, the caller **rebuilds the same AAD from the row it just read** and passes it in. A mismatch (wrong row, column, tenant, or object type) makes `gcm.Open` fail. The AAD is never trusted from the ciphertext — it is always reconstructed from the surrounding row, which is the whole point.
- **Tenant note:** bind the workspace id when the row has one (documents/chunks, attachments via conversation→workspace). Sessions are global (not tenant-scoped) → `Tenant=""`, and `RowID=session id` is the binding that matters (per the review: "AAD binding the session id"). Messages carry `conversation_id`; conversations map 1:1 to a workspace, so messages bind `Tenant=conversation_id` (the review's "workspace/tenant" — conversation is the concrete scoping id the row holds). This is spelled out per-column in the TM-018 doc.

### 3.3 Keyring

```go
type Key struct {
    Kid     string // stable identifier
    Purpose string // "session" | "content" | "provider-cred"
    secret  []byte // 32 bytes, AES-256
    Primary bool   // the single write key for its purpose
}

type Keyring struct { /* kid -> Key, and purpose -> primary kid */ }

func (kr *Keyring) Primary(purpose string) (Key, error) // write key for a purpose
func (kr *Keyring) ByKid(kid string) (Key, error)       // read key (dual-read window)
```

**Domain separation without immediately provisioning three secrets.** Derive each `Key.secret` from a provisioned master via HKDF-SHA256:

```
secret(kid, purpose) = HKDF(ikm = master, salt = kid, info = "chatplatform/crypto/v1/" + purpose)[:32]
```

So one provisioned master yields **cryptographically independent** session / content / provider-cred keys — reusing one raw key across purposes is explicitly avoided even in the single-secret deployment. When operators later provision a genuinely separate secret per purpose, the loader takes it as the `ikm` for that purpose instead; the `kid` still selects it. (Per-tenant keys remain a larger follow-up — see the TM-018 doc.)

### 3.4 Rotation — dual-read / single-write, keyed by kid

- **Write** always uses `kr.Primary(purpose)`; the resulting envelope records that `kid`.
- **Read** parses the envelope, looks up `kr.ByKid(env.Kid)`, verifies `key.Purpose == env.Purpose`, and opens with the AAD rebuilt from the row.
- **Rotate** = add a new key to the keyring, flip `Primary` to it. Old keys stay resident → all existing ciphertext still reads (dual-read). New writes use the new kid. An optional backfill re-seals old rows; once done, the old kid is retired from the keyring. This is a **key-id** transition, not a `v`-int bump — the old `{v:1}` scheme could not name a second key and is therefore dropped.

This ordering matters: **the keyring API + dual-read/write must land before any encryption of persistent history** (TM-018), because persistent rows outlive one key and must be re-readable across a rotation. TM-019 (15-min TTL) does not strictly need rotation, but uses the identical machinery so there is one codec.

### 3.5 Package API

```go
package crypto

// LoadKeyring builds a Keyring from resolved secrets (master or per-purpose),
// called once at boot after vault.ResolveSecret. Fails closed in non-dev if no
// usable key material is present.
func LoadKeyring(cfg KeyringConfig) (*Keyring, error)

// Binary framing (BYTEA / files).
func Seal(kr *Keyring, aad AAD, plaintext []byte) ([]byte, error) // uses Primary(aad.Purpose)
func Open(kr *Keyring, aad AAD, envelope []byte) ([]byte, error)

// JSON framing (JSONB columns, e.g. sessions.data).
func SealJSON(kr *Keyring, aad AAD, plaintext []byte) (json.RawMessage, error)
func OpenJSON(kr *Keyring, aad AAD, envelope json.RawMessage) ([]byte, error)

// IsEnvelope reports whether b is a CPE1 binary or JSON envelope (vs legacy
// plaintext). Callers use it to drive the dual-read fallback.
func IsEnvelope(b []byte) bool

var ErrNotEnvelope = errors.New("crypto: not an envelope") // Open/OpenJSON return this on legacy input
```

`Seal`/`SealJSON` derive the purpose from `aad.Purpose`, resolve the primary key, generate a fresh nonce, and set `env.Purpose`/`env.Kid`. `Open`/`OpenJSON` return `ErrNotEnvelope` (not a decrypt error) when handed legacy plaintext, so the caller can fall back during the dual-read window and distinguish "legacy row" from "tampered ciphertext."

### 3.6 Boot wiring and the legacy provider-credential path

- `cmd/server/main.go:144-160` continues to resolve the master secret via Vault-preferred/env-fallback, then calls `crypto.LoadKeyring(...)` and hands the `*Keyring` to the stores that need it (session store, step-up store; content stores in TM-018). Non-dev still fails closed via `cfg.ValidateSecurity()` (`main.go:150-152`).
- `vault.SetEncryptionKey` / `vault.Encrypt` / `vault.Decrypt` stay as-is so **existing provider-credential ciphertext keeps decrypting** (it was written with no AAD and no envelope). Model it as keyring kid `"legacy-global"`, purpose `"provider-cred"`, no-AAD read path. Migrating provider credentials onto the enveloped `purpose="provider-cred"` key (with AAD binding provider id + column) is a **separate follow-up**, not part of TM-019/TM-018 — called out so the envelope format already reserves the purpose.

### 3.7 Foundation tests

- AAD binding: a ciphertext sealed for `(message, rowA, content, ws1)` fails `Open` under `(message, rowB, …)`, under `(…, extracted_content, …)`, under `(attachment, …)`, and under `(…, ws2)` — one negative test per axis.
- Keyring: `Primary` returns the flipped key after rotation; `ByKid` still opens old-kid ciphertext; unknown kid → error.
- HKDF domain separation: session and content keys derived from the same master are distinct (a session-sealed blob won't open with the content AAD/key).
- Legacy sniff: `IsEnvelope` false for bare JSON and bare `nonce||ct`; `Open` returns `ErrNotEnvelope` for both.
- Round-trip for both binary and JSON framings.

---

## 4. TM-019 — encrypt session tokens at rest

Small, self-contained, high value. Uses §3 with `purpose="session"`, AAD binding the session id. No schema change (stays `JSONB`).

### 4.1 The shared session codec (resolves the BLOCKING dual-writer)

Centralize encode/decode in **one** place, `internal/auth/session_codec.go`, and call it from **both** `PostgresSessionStore` and `PostgresStepUpStore`:

```go
// session_codec.go
type SessionCodec struct{ kr *crypto.Keyring }

func NewSessionCodec(kr *crypto.Keyring) *SessionCodec { return &SessionCodec{kr: kr} }

func sessionAAD(id string) crypto.AAD {
    return crypto.AAD{Purpose: "session", ObjectType: "session", RowID: id, Column: "data", Tenant: ""}
}

// Encode marshals SessionData and seals it as a JSON envelope bound to id.
func (c *SessionCodec) Encode(id string, d *SessionData) (json.RawMessage, error) {
    blob, err := json.Marshal(d)
    if err != nil { return nil, err }
    return crypto.SealJSON(c.kr, sessionAAD(id), blob)
}

// Decode opens an envelope bound to id; during the dual-read window it accepts a
// legacy plaintext row (ErrNotEnvelope → unmarshal the bytes directly).
func (c *SessionCodec) Decode(id string, raw json.RawMessage) (*SessionData, error) {
    pt, err := crypto.OpenJSON(c.kr, sessionAAD(id), raw)
    if errors.Is(err, crypto.ErrNotEnvelope) {
        pt = raw // legacy plaintext row
    } else if err != nil {
        return nil, err
    }
    var d SessionData
    if err := json.Unmarshal(pt, &d); err != nil { return nil, err }
    return &d, nil
}
```

Both stores gain a `codec *SessionCodec` field, injected at construction from the boot-time keyring.

**Call site 1 — `PostgresSessionStore` (`session_postgres.go`):**
- `Create` (`session_postgres.go:47-55`): replace `jsonData, _ := json.Marshal(data)` with `jsonData, err := s.codec.Encode(id, data)` — note `id` is generated at `session_postgres.go:38` *before* the INSERT, so the AAD binding is available at seal time. INSERT is otherwise unchanged (`created_at`/`expires_at` stay plaintext columns for `idx_sessions_expires_at`).
- `Get` (`session_postgres.go:80-83`): replace `json.Unmarshal(jsonData, &data)` with `s.codec.Decode(id, jsonData)`; on error return `(nil, false)` (current behavior).

**Call site 2 — `PostgresStepUpStore.Complete` (`stepup_store_postgres.go`):**
- After `SELECT data ... FOR UPDATE` (`stepup_store_postgres.go:89-92`): replace `json.Unmarshal(data, sess)` (`:99-102`) with `sess, err := p.codec.Decode(sessionID, data)`.
- After mutating `StepUpAt`/`Acr` (`:112-113`): replace `json.Marshal(sess)` (`:116`) with `newData, err := p.codec.Encode(sessionID, sess)` before the `UPDATE` (`:122-124`).

This guarantees the step-up write **re-seals** with the same AAD (`RowID=sessionID`) instead of silently downgrading the row to plaintext, and that step-up **reads** an enveloped row correctly. The `FOR UPDATE` row lock is unchanged.

### 4.2 Backward-compat, dual-read window, failure modes

- **No backfill.** Sessions live ≤15 min (`session.go:16`). On deploy: reads accept both legacy plaintext (`ErrNotEnvelope` fallback) and envelopes; writes are sealed; all pre-existing plaintext rows age out within one `sessionMaxAge` window. Remove the legacy fallback branch one release later.
- **Failure modes (all safe):** missing/wrong key → `Create` errors (login fails closed); `Get`/`Complete` `Decode` failure → treated as no/invalid session (re-auth or `ErrStepUpInvalid`). Non-dev already fails closed on a missing key at boot (`main.go:150-152`).
- **Rollback:** a rollback build must still *read* envelopes for the window (keep `Decode`); or force re-login with a one-off `DELETE FROM sessions`. In-flight enveloped rows expire within 15 min regardless.

### 4.3 Tests (extend `internal/auth` pgxmock suites)

1. `Create`→`Get` round-trips `Token` and all fields.
2. Persisted `data` bytes contain no plaintext access/refresh-token substring and parse as a `{kid,p,n,ct}` envelope.
3. Legacy bare-`SessionData` JSON row still decodes (dual-read).
4. `Get` returns `(nil,false)` on a corrupt/undecryptable envelope.
5. **Step-up parity:** `Complete` decodes an enveloped row, sets `StepUpAt`/`Acr`, and the re-written `data` is still an envelope (no plaintext downgrade); a subsequent `Get` sees the updated fields. (Direct regression for the BLOCKING issue.)
6. AAD cross-binding: a `data` blob copied from session A into session B's row fails to decode under B's id (`Get(B)` → `(nil,false)`).

### 4.4 Task breakdown (bite-sized, independently testable)

1. **Foundation** — `internal/platform/crypto`: `Envelope` + binary/JSON codecs + `IsEnvelope`/`ErrNotEnvelope`. Tests: round-trip both framings, legacy sniff. *(No callers yet.)*
2. **Foundation** — `AAD` + canonical `Bytes()`. Tests: injectivity, per-axis mismatch rejection.
3. **Foundation** — `Keyring` + HKDF purpose derivation + `LoadKeyring`. Tests: primary/rotation/by-kid, domain separation.
4. **Boot wiring** — `LoadKeyring` in `cmd/server/main.go`; inject `*Keyring` into session + step-up stores. Confirm non-dev fail-closed unchanged.
5. **Session codec** — `internal/auth/session_codec.go` (`Encode`/`Decode`, dual-read). Unit tests independent of Postgres.
6. **Session store cutover** — wire codec into `Create`/`Get`. Tests 1–4, 6 above.
7. **Step-up store cutover** — wire the *same* codec into `Complete`. Test 5 above.
8. Doc/CHANGELOG note; confirm boot key enforcement (already present, `main.go:150-152`).

Tasks 1–3 are the reusable foundation TM-018 consumes; 5–7 are the TM-019 close. Each is independently testable.

---

## 5. Open questions

### Resolved by this revision
- **Insufficient primitive (no AAD / single global key / no key id):** resolved by §3 — enveloped AEAD, HKDF-derived per-purpose keys via a keyring, kid-keyed dual-read rotation.
- **Silent step-up downgrade / decode break (BLOCKING):** resolved by the single shared `SessionCodec` used by both `session_postgres.go` and `stepup_store_postgres.go` (§4.1), with a direct parity test (§4.3 #5).
- **Session field granularity:** whole-blob seal (nothing queries `data`'s fields; `Email`/`Groups`/`UserSub` are also sensitive) — confirmed still correct; now with AAD bound to the session id.
- **Backfill for sessions:** none required (15-min TTL); dual-read window only.

### Remaining for the human owner
1. **Master vs per-purpose secrets at provisioning time.** Recommendation: ship with a single provisioned master + HKDF domain separation (§3.3); allow per-purpose secrets later without a format change. Confirm acceptable, or require three provisioned secrets from day one.
2. **Provider-credential migration.** Existing provider-cred ciphertext stays on the legacy no-AAD path (§3.6). Confirm it is acceptable to migrate it onto the enveloped `purpose="provider-cred"` key as a *separate* follow-up rather than in this batch.
3. **Dual-read window length** before the legacy-plaintext session branch is removed (default: one release).

---

## 6. Summary

Encrypt the whole `SessionData` blob with a new **contextual AEAD envelope** (`{kid,purpose,nonce,ct}`) from a **keyring** with **HKDF-derived, per-purpose keys** and **kid-keyed dual-read rotation** (`internal/platform/crypto`, §3). Store it in the existing `JSONB` column via the JSON framing (no migration). Centralize encode/decode in one `SessionCodec` and call it from **both** `PostgresSessionStore.Create/Get` **and** `PostgresStepUpStore.Complete` so a step-up cannot silently rewrite the row as plaintext (§4.1). AAD binds the session id, so a session blob cannot be moved to another row. No backfill (15-min TTL); dual-read fallback for legacy rows. The foundation (§3) is the prerequisite for the TM-018 content-at-rest design (`2026-09-01-tm018-content-at-rest-design.md`).
