# TM-018 / TM-019 — Encryption at Rest for Content, Embeddings, and Session Tokens

**Status:** Design (read-only research). No code changed by this document.
**Scope:** TM-019 (session OAuth tokens plaintext at rest) and TM-018 (document/message content and vector embeddings unencrypted at rest).
**Related:** Threat-model v11 remediation — Phase (TM-019, short) and Phase H (TM-018, "NEEDS DESIGN, LONG"), see `docs/superpowers/plans/2026-09-01-threat-model-v11-remediation.md:38,40-41`.

---

## 1. Problem statement

Two at-rest confidentiality gaps from the STRIDE review:

- **TM-019:** `SessionData.Token` (an `*oauth2.Token`, i.e. the live OAuth access/refresh token) is serialized with `json.Marshal` straight into the `sessions.data` JSONB column in cleartext. Anyone with read access to the Postgres `sessions` table (backup, replica, DBA, SQL injection, stolen volume) obtains live upstream OAuth tokens.
- **TM-018:** User-authored and derived content is stored unencrypted in Postgres/filesystem:
  - `messages.content` (chat text),
  - `document_chunks.content` + `document_chunks.embedding` (RAG chunk text and its vector),
  - `message_attachments.extracted_content` plus the raw attachment files on the local filesystem.

The platform already ships an AES-256-GCM primitive used for provider credentials at rest, so TM-019 and part of TM-018 can reuse existing, reviewed crypto rather than introducing a new mechanism.

---

## 2. What exists today (study, with citations)

### 2.1 The crypto primitive

`internal/platform/vault/crypto.go`:
- `Encrypt(plaintext []byte) ([]byte, error)` — AES-256-GCM, random 12-byte nonce, returns `nonce || ciphertext` as a single byte slice (`crypto.go:53-76`).
- `Decrypt(ciphertext []byte) ([]byte, error)` — splits the nonce back off and `gcm.Open`s (`crypto.go:79-107`).
- Key resolution: a single process-wide 32-byte key installed once at startup via `SetEncryptionKey` (`crypto.go:23-27`), with a `CHATPLATFORM_ENCRYPTION_KEY` hex env fallback for dev/tests (`crypto.go:31-50`).
- Installed at boot from Vault-preferred/env-fallback resolution: `cmd/server/main.go:144-160` (`vault.ResolveSecret(... "encryption_key" ...)` → `vault.SetEncryptionKey(key)`); non-dev startup fails closed on an insecure/missing key via `cfg.ValidateSecurity()` (`cmd/server/main.go:150-152`).

**Design consequence:** there is exactly one platform key today. It is a Go-process global. The Python `ai-sidecar` does not have it.

Existing callers (the pattern to mirror):
- `internal/admin/model_store.go:268` — `vault.Encrypt(credJSON)` for DB-fallback provider credentials.
- `internal/admin/provider_store.go:186` and `internal/platform/llm/registry.go:135` — `vault.Decrypt(...)` on read.

### 2.2 TM-019 target — sessions

`internal/auth/session.go:20-30` — `SessionData{ UserSub, Email, DisplayName, Groups, Token *oauth2.Token, CreatedAt, AuthTime, StepUpAt, Acr }`.

`internal/auth/session_postgres.go`:
- `Create` marshals the **whole** struct and writes it to `sessions.data`: `json.Marshal(data)` → `INSERT INTO sessions (id, data, created_at, expires_at)` (`session_postgres.go:47-58`).
- `Get` reads `data` and `json.Unmarshal`s it back (`session_postgres.go:64-86`).
- `Delete` is a plain `DELETE` (`session_postgres.go:89-96`).

Schema: `sessions.data` is `JSONB NOT NULL` (`internal/platform/db/migrations/000039_sessions_table.up.sql`). Rows are keyed by `id` and filtered only by `id` / `expires_at` — **no query ever reads an individual field out of `data`**, so the column's internal structure is opaque to SQL.

Session lifetime is short: `sessionMaxAge = 15 * 60` seconds (`internal/auth/session.go:16`), and `Get` enforces expiry (`session_postgres.go:76-78`). This makes backward-compat for TM-019 nearly free — see §3.4.

`MemorySessionStore` (`session.go:36-92`) keeps sessions in a `map` in RAM only; it is **not** an at-rest store and is out of scope for TM-019 (the token in memory is a different threat, not encryption-at-rest).

### 2.3 TM-018 targets — content and embeddings

**Chat messages (Go-owned):** `internal/chat/message_store.go:24-29` inserts `messages.content` as plaintext TEXT; read back in `ListByConversation` (`message_store.go:38-64`) and elsewhere. `GetConversationUsage` does `LENGTH(content)/4` arithmetic on the column (`message_store.go:85-92`) — a token-count estimate that assumes plaintext.

**Attachments (Go-owned):** `internal/chat/attachment_store.go:33-36` stores `extracted_content` (TEXT) and `metadata` in Postgres; the raw file bytes live on the local filesystem under `uploadDir` and are read via `filepath.Join(h.uploadDir, att.StoragePath)` (`internal/chat/attachment_handler.go:323`, `message_handler.go:427`).

**Documents (metadata Go-owned, content sidecar-owned):**
- `internal/documents/store.go:29-36` stores only document *metadata* (`filename`, `mime_type`, `size_bytes`, `storage_path`, `status`, …). Note the upload handler never sets `StoragePath` — the raw bytes are **not** persisted by the Go server; they are streamed to the sidecar for ingestion (`internal/documents/handler.go:102,159` → `ragClient.IngestDocument`). The durable at-rest copy of document text therefore lives in `document_chunks.content`.
- `document_chunks` schema (`internal/platform/db/migrations/000010_create_documents.up.sql`): `content TEXT NOT NULL`, `embedding vector(1536)` (later re-typed to `vector(384)` for local embeddings in `000037_rag_change_embedding_dimension.up.sql`), plus **two indexes that read the plaintext**:
  - `idx_document_chunks_embedding` — HNSW over `embedding vector_cosine_ops` (approximate nearest-neighbor).
  - `idx_document_chunks_fts` — GIN over `to_tsvector('english', content)` (full-text).
- These rows are written and read by the **Python `ai-sidecar`, not Go**: `ai-sidecar/src/rag/pipeline.py:100` (`INSERT INTO document_chunks (... content, embedding ...)`), and retrieval in `ai-sidecar/src/rag/retriever.py:55,88` (`1 - (dc.embedding <=> $1) AS score … ORDER BY dc.embedding <=> $1`). The retrieved `content` flows back through the Go `RAGClient.Retrieve` (`internal/platform/provider/rag_client.go:137-167`) and is injected verbatim into the prompt as RAG context (`internal/chat/rag.go:29-36`).

**Key architectural fact for TM-018:** content and embeddings in `document_chunks` are produced and consumed by a *different process in a different language* that does **not** currently hold the encryption key, and the DB does server-side vector + full-text search over those columns. Chat `messages` and attachments, by contrast, are wholly Go-owned and are not the subject of server-side similarity search.

---

## 3. TM-019 — encrypt session tokens at rest (do this first)

Small, self-contained, high value, low risk. It touches only `internal/auth/session_postgres.go` and one migration-free schema decision.

### 3.1 Options

- **A. Encrypt the whole serialized `SessionData` blob**, store the ciphertext. Everything in the session (token, email, groups, sub) becomes opaque at rest. Simplest, broadest protection. Costs nothing at query time because no SQL ever inspects `data`'s fields.
- **B. Encrypt only the `Token` field**, keep the rest as normal JSON. More surgical; leaves `email`/`groups`/`sub` (PII) in cleartext. Requires a custom marshaling shim around one field. More code, less protection.
- **C. Column-level DB feature** (e.g. `pgcrypto`) — moves the key into SQL, defeats the point (key transits the DB), and duplicates a primitive we already own. Rejected.

### 3.2 Recommendation — Option A, with a versioned envelope

Encrypt the entire marshaled struct with `vault.Encrypt` and store it inside a tiny JSON envelope so we keep the existing `JSONB` column type, carry a version marker (future key rotation), and get trivial backward-compat:

```jsonc
// value stored in sessions.data
{ "v": 1, "ct": "<base64(nonce||ciphertext)>" }
```

- **Write** (`Create`): `blob, _ := json.Marshal(data)` → `ct, _ := vault.Encrypt(blob)` → marshal `{v:1, ct:base64(ct)}` → insert. `created_at`/`expires_at` remain plaintext columns (needed for the expiry index `idx_sessions_expires_at`).
- **Read** (`Get`): unmarshal the outer envelope. If it has a `ct` field → base64-decode, `vault.Decrypt`, then `json.Unmarshal` the plaintext into `SessionData`. If it does **not** (a legacy row, or the raw struct shape) → `json.Unmarshal` the bytes directly as before. This is the try-versioned-else-legacy path.

Rationale for A over B: nothing queries session fields, so field-level granularity buys nothing; email/groups/sub are also sensitive; and one encrypt/one decrypt per session op is cheaper and simpler than a field shim. The envelope (vs. switching the column to `BYTEA`) avoids a destructive column-type migration and gives us `v` for rotation.

### 3.3 Failure mode

If the key is missing/wrong, `Create` returns an error (session can't be minted → login fails closed) and `Get` returns `(nil, false)` (treated as "no session" → re-auth). Both are safe. Non-dev already fails closed on a missing key at boot (`cmd/server/main.go:150-152`), so this only bites in a misconfigured deploy.

### 3.4 Backward-compat & migration

**No backfill required.** Sessions live ≤15 minutes (`session.go:16`). On deploy, the read path accepts both legacy plaintext and enveloped rows; new writes are encrypted; all pre-existing plaintext rows age out within one `sessionMaxAge` window. The legacy branch may be removed one release later. Reversibility: to roll back, the read path already emits `SessionData`; a rollback build simply stops writing envelopes — in-flight enveloped rows expire within 15 minutes (or add a one-off `DELETE FROM sessions` to force re-login).

### 3.5 Tests

Extend `internal/auth/session_postgres` tests (pgxmock): (1) round-trip create→get preserves `Token` and all fields; (2) the persisted `data` bytes contain no plaintext token substring; (3) a legacy plaintext-JSON row still decodes (backward-compat); (4) `Get` returns `(nil,false)` on a corrupt/undecryptable envelope.

---

## 4. TM-018 — content and embeddings at rest (the hard part)

### 4.1 The core tradeoff

pgvector similarity search and Postgres full-text search operate on **plaintext**:
- `ORDER BY dc.embedding <=> $query` needs the stored vectors in the clear (`retriever.py:88`); the HNSW index is built over plaintext vectors.
- `to_tsvector('english', content)` (the GIN index in `000010`) needs plaintext content.

So encryption at rest for these columns is fundamentally at odds with **server-side** search over them. There is no cheap "encrypted vector search" here (that requires homomorphic/searchable-encryption schemes or client-side ANN — out of proportion to this platform). This forces a per-column decision rather than a blanket policy.

Second complication: `document_chunks` is owned by the **Python sidecar**, which does not hold the Go key today. App-layer encryption of those columns means giving the sidecar the platform key and implementing byte-compatible AES-256-GCM (nonce-prepended) in Python — a real expansion of the key's blast radius and a cross-language crypto-parity burden.

### 4.2 Options

**(a) App-layer encryption of *content only*, leave embeddings plaintext.**
Encrypt `messages.content`, `message_attachments.extracted_content` + attachment files, and (optionally) `document_chunks.content`; keep `embedding` in the clear so vector search still works. Rationale: the embedding is a *derived, lossy* projection of the content — lower sensitivity than the source text, and it is the one column search structurally requires. Breaks: FTS over `document_chunks.content` (the `idx_document_chunks_fts` GIN index becomes meaningless once content is ciphertext) and the `LENGTH(content)/4` token estimate on messages (`message_store.go:88`). For `document_chunks` specifically, requires sharing the key with the sidecar.

**(b) Full encryption including embeddings.**
Breaks server-side vector search entirely (HNSW over ciphertext is nonsense; you'd have to pull, decrypt, and brute-force every vector per query). Infeasible for the RAG feature. Rejected except as a documented "if RAG is disabled" degenerate case.

**(c) Storage-/disk-level encryption (TDE / encrypted volumes) as the control.**
Rely on Postgres TDE or encrypted block storage (LUKS/cloud-provider volume encryption) + encrypted backups for `document_chunks` (both content and embeddings) and, if accepted, for everything. Protects against stolen disks/backups but **not** against a compromised DB session, SQL injection, replica read, or a curious DBA — because the DB serves plaintext to any authenticated reader. Zero application code, zero search impact, no key sharing with the sidecar.

### 4.3 Recommendation — a split, phased posture

Do not treat TM-018 as one thing. Split by owner and by search dependency:

1. **Go-owned, no server-side similarity search → app-layer encrypt now (reuse `vault` crypto).**
   - `messages.content`
   - `message_attachments.extracted_content` + the raw attachment files under `uploadDir`
   These have the highest direct sensitivity (verbatim user text/files), are fully Go-owned, and nothing does server-side vector/FTS over them. Encrypt on write, decrypt on read using the same envelope pattern as §3.2. Fix `GetConversationUsage` to stop deriving token counts from `LENGTH(content)` (use the stored `token_count`, falling back to a decrypt-and-count or an accepted approximation) — see §4.5.

2. **Embeddings (`document_chunks.embedding`) → NOT encrypted at app layer.** They are derived and search-critical. Protect them with storage-level encryption (option c). Encrypting them (option b) breaks RAG.

3. **RAG chunk text (`document_chunks.content`) → recommend storage-level encryption (option c) as the baseline; app-layer (option a, sidecar-side) only if the human owner requires it.** App-layer here costs: shared key into the Python sidecar, a Python AES-256-GCM implementation matching Go's `nonce||ct` format, loss of the FTS index, and a re-ingest/backfill of every chunk. The content is also a chunked/derived copy of source documents. Given the cost and the fact that embeddings must stay plaintext anyway (so semantic content is already partially exposed at the DB layer), **TDE is the pragmatic control for the pgvector store**, with app-layer content encryption gated on an explicit "app-layer required" decision (§6, Q1).

**Net recommendation:** app-layer encrypt the Go-owned content stores (messages, attachments) now; use storage-level TDE/encrypted volumes + encrypted backups as the control for the sidecar-owned `document_chunks` (content and embeddings); keep embeddings plaintext regardless. This closes the highest-value gap (verbatim chat/attachment text readable in a DB dump) with reviewed crypto and no search regressions, while not breaking RAG or forking the key into a second runtime.

### 4.4 Key management — single key vs per-tenant

- **Recommended now:** keep the **single platform key** already resolved at boot (`crypto.go` + `main.go:144-160`). Reuse it via the same versioned envelope so a future rotation is a `v`-bump with a dual-read window.
- **Per-tenant (per-workspace) keys:** defer. Benefits: blast-radius isolation, per-tenant crypto-shred delete. Costs: a key hierarchy (per-tenant DEKs wrapped by a KEK in Vault), key lookup on every read/write, and — critically — it does **not** compose with a single shared HNSW index if you ever encrypt embeddings (you can't; embeddings stay plaintext, so per-tenant keys only ever apply to content). This is a separate, larger design; note as a follow-up (§6, Q2).

### 4.5 Collateral fixes

- `messages` token accounting: `GetConversationUsage` (`message_store.go:85-92`) does `LENGTH(content)/4` for rows with null `token_count`. Once `content` is ciphertext this estimate is wrong. Fix: prefer the stored `token_count`; for legacy null rows, either backfill `token_count` during migration or accept the approximation on ciphertext length (documented). Prefer backfill.
- Anywhere that filters/sorts `messages`/attachment content in SQL (audit: `ListDeletedMessages` selects `m.content` for admin review — `message_store.go:104` — that's a decrypt-on-read path, fine; grep for any `WHERE content LIKE`/`to_tsvector` on messages before implementing — none found in `internal/chat`).

### 4.6 Migration / backfill / reversibility (TM-018)

- **Envelope + version marker** on every encrypted column so read paths accept legacy plaintext during rollout (same shape as §3.2). This makes deploy safe (mixed rows) and rollback safe (stop writing envelopes; a rollback build must still be able to *read* envelopes for the dual-read window — or run a one-off decrypt-backfill to revert).
- **Backfill** (messages, attachment extracted_content): a batched, resumable job (`UPDATE … WHERE data-not-yet-enveloped LIMIT N`) run once post-deploy. Idempotent via the `v`/envelope check. Raw attachment files: a filesystem pass that encrypts each file in place with a marker (e.g. header magic) and skips already-encrypted files.
- **`document_chunks` (only if option (a) is chosen for RAG):** either a sidecar-side batched re-encrypt of `content`, or a full re-ingest (the schema already supports "mark all for reindex", see `000037`: `UPDATE documents SET status='pending'` then re-ingest). Re-ingest is cleaner but heavier. Embeddings are untouched under the recommendation.
- **Reversibility:** every step is reversible while the dual-read window is open; document the window (one release) and a "decrypt-backfill" reverse job for emergency rollback.

### 4.7 Performance impact

- Messages/attachments: one GCM seal/open per row on write/read — negligible next to DB round-trips and LLM latency. No index loss that matters (no FTS on messages today).
- `document_chunks` under option (a): loss of the FTS GIN index (if any hybrid search relied on it — retriever currently orders by vector distance, `retriever.py:88`), plus decrypt cost per retrieved chunk (small, top-k only). Under the recommended TDE path: zero application-level cost.
- TDE/encrypted volumes: standard low single-digit % overhead, transparent to the app.

### 4.8 Out of scope

- Encrypting `embedding` vectors (breaks RAG; use TDE).
- Searchable/homomorphic encryption, client-side ANN.
- Per-tenant key hierarchy (separate design; §6 Q2).
- In-memory session protection (`MemorySessionStore`) — a different threat than at-rest.
- Encrypting non-sensitive metadata columns (`filename`, `mime_type`, sizes, timestamps, ids).
- TDE *implementation* itself (an ops/infra deliverable — this doc only recommends it as the control; verifying it is enabled is an operational checklist item).

---

## 5. Task breakdown (bite-sized)

**TM-019 (self-contained, ship first):**
1. Add an internal envelope helper in `internal/auth` (marshal→encrypt→base64→`{v,ct}`; reverse with legacy fallback). Reuse `internal/platform/vault`.
2. Wire it into `PostgresSessionStore.Create` / `Get` (`session_postgres.go`). No schema change (stays `JSONB`).
3. Tests: round-trip, no-plaintext-token-in-`data`, legacy-plaintext read, corrupt-envelope → `(nil,false)`.
4. Doc/CHANGELOG note; confirm non-dev boot already enforces the key (it does, `main.go:150-152`).

**TM-018 Phase 1 — Go-owned content (after TM-019):**
5. Shared column-envelope helper (likely `internal/platform/vault` or a small `internal/crypto` wrapper) with version marker + legacy fallback, usable by messages and attachments.
6. `messages.content`: encrypt in `MessageStore.Create`, decrypt in all read paths (`ListByConversation`, `ListDeletedMessages`, any handler that renders content). Fix `GetConversationUsage` token accounting (§4.5).
7. `message_attachments.extracted_content`: encrypt/decrypt in `attachment_store.go`; encrypt raw files under `uploadDir` (write + read paths in `attachment_handler.go`/`message_handler.go`).
8. Backfill jobs (messages, attachment content, attachment files) — batched, idempotent, resumable.
9. Tests for each store: round-trip, no-plaintext-at-rest, legacy read, backfill idempotency.

**TM-018 Phase 2 — RAG store (gated on §6 Q1):**
10. **If TDE accepted:** ops task to enable Postgres TDE/encrypted volumes + encrypted backups; verification checklist. No app code.
11. **If app-layer required instead:** design + implement sidecar-side AES-256-GCM (Go-compatible format), share the key with the sidecar via Vault, encrypt `document_chunks.content` on ingest (`pipeline.py`), decrypt on retrieve (`retriever.py`), drop/rebuild-or-abandon the FTS index, and re-ingest/backfill. Keep `embedding` plaintext. (Larger; its own sub-plan.)

**Cross-cutting:**
12. Key-rotation runbook using the `v` marker (dual-read window) — even if rotation isn't automated yet, define the format so it's possible.

---

## 6. Open questions for the human owner

1. **Biggest:** For the RAG store (`document_chunks.content`), is **application-layer** encryption *required*, or is **storage-level TDE / encrypted volumes + encrypted backups** the accepted control? This is the fork between "no sidecar changes" and "share the key with the Python sidecar, lose FTS, re-ingest everything." (Recommendation: TDE for `document_chunks`, app-layer for the Go-owned message/attachment stores.)
2. **Per-tenant keys?** Single platform key now (recommended) vs. per-workspace keys (blast-radius isolation + crypto-shred delete, but a key-hierarchy project). If per-tenant is a hard requirement, it changes the envelope format and should be designed before Phase 1 backfill.
3. **Are embeddings in scope for encryption?** Recommendation is **no** (derived, and encrypting them breaks vector search) — protect via TDE only. Confirm this is acceptable to the threat owner given embeddings leak approximate semantics.
4. **Attachment raw files:** confirm they must be encrypted at rest too (recommendation: yes — they hold verbatim user content), and confirm the `uploadDir` in-place encryption approach vs. moving to an encrypting object store.
5. **Rollout window:** acceptable length of the dual-read (legacy-plaintext-accepted) window before the legacy branch and backfill scaffolding are removed?

---

## 7. Summary of recommendation

- **TM-019:** encrypt the whole `SessionData` blob with the existing AES-256-GCM primitive, stored as a versioned envelope in the existing `JSONB` column; no backfill (15-min TTL); legacy read fallback. Ship first — it is small and closes a live-token exposure.
- **TM-018:** app-layer encrypt the Go-owned content stores (chat messages, attachment content + files) with the same primitive/envelope; keep embeddings plaintext (search-critical, derived) and protect the sidecar-owned `document_chunks` (content + embeddings) with storage-level TDE, escalating `document_chunks.content` to app-layer only if the threat owner explicitly requires it. Single platform key now; per-tenant keys deferred.
