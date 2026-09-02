# TM-018 — Content, Attachments, and Embeddings at Rest (storage-encryption design)

**Status:** Design (read-only research). No code changed by this document.
**Scope:** at-rest confidentiality for `messages.content`, `message_attachments.extracted_content` + raw attachment files, and the sidecar-owned `document_chunks` (RAG chunk text + vector embeddings).
**Depends on:** the shared AEAD envelope + keyring foundation in `docs/superpowers/plans/2026-09-01-tm018-tm019-encryption-at-rest-design.md` §3. This doc uses `purpose="content"`.
**Reframing:** TM-018 is **not** a quick "wrap the columns in `vault.Encrypt`" change. It is a storage-encryption design **gated on two prerequisites** (§3, §4) that must land before any file/content encryption, plus an explicit statement of what a TDE control does and does not cover (§7). Task breakdown in §8; verdict in §10.

---

## 1. Problem statement

User-authored and derived content is stored unencrypted:
- `messages.content` — chat text (Go-owned, `internal/chat/message_store.go:23-29`).
- `message_attachments.extracted_content` + the **raw attachment file bytes** on local disk (Go-owned, `internal/chat/attachment_store.go`, files under `uploadDir`).
- `document_chunks.content` (RAG chunk text) + `document_chunks.embedding` (vector) — **owned by the Python `ai-sidecar`, which does not hold the encryption key**, and searched server-side.

Two structural facts make this larger than TM-019:
1. **Attachment files are served through a PUBLIC static endpoint** (`/public/uploads/*`), so encrypting them breaks serving unless the endpoint is replaced first (§3).
2. **RAG copies extracted text into a second store** (`document_chunks.content`) owned by a different process; encrypting the Go-owned columns does **not** remove that copy (§4).

---

## 2. What exists today (study, with citations)

### 2.1 Chat messages (Go-owned, no server-side search)
`message_store.go:23-29` inserts `content` as plaintext TEXT; read in `ListByConversation` (`message_store.go:32-64`) and `ListDeletedMessages` (`message_store.go:95-110`). `GetConversationUsage` does `LENGTH(content)/4` arithmetic for rows with null `token_count` (`message_store.go:82-92`) — a token estimate that assumes plaintext. Grep of `internal/chat` finds **no** `WHERE content LIKE` / `to_tsvector` on `messages`.

### 2.2 Attachments (Go-owned)
- `attachment_store.go` persists `extracted_content` (TEXT) + `metadata` in Postgres; raw bytes written to disk at `filepath.Join(uploadDir, storagePath)` with `storagePath = <conv_id>/<att_id>/<filename>` (`attachment_handler.go:139-162`).
- **Public serving (BLOCKING, see §3):** the upload response hands back `URL: "/public/uploads/" + storagePath` (`attachment_handler.go:248`), and the router mounts the raw file server at `r.Handle("/public/uploads/*", http.StripPrefix("/public/uploads", uploads.Handler(cfg.Upload.Dir)))` (`cmd/server/router.go:284`). `uploads.Handler` is a filesystem `http.ServeFile` with security headers but **no authentication and no authorization** (`internal/uploads/serve.go:12-42`). The route is declared **Public** in the policy table: `{Pattern: "/public/uploads/*", Policy: Public}` (`cmd/server/routepolicies.go:33`).
- Delete removes the DB row and the file (`attachment_handler.go:308-332`).

### 2.3 Attachment RAG duplicate (BLOCKING for the "not readable from a DB dump" claim, see §4)
When an attachment's `mode == "rag"`, `HandleUpload` calls `IngestAttachmentToRAG` (`attachment_handler.go:226-227`), which calls `ragClient.IngestDocument(...)` (`attachment_rag.go:23-36`). The sidecar chunks the file and **INSERTs the extracted text verbatim** into `document_chunks.content` (`ai-sidecar/src/rag/pipeline.py:98-108`). So a RAG-mode attachment's text exists in **two** places: `message_attachments.extracted_content` (Go, encryptable) **and** `document_chunks.content` (sidecar, plaintext). Encrypting only the former does **not** make the attachment "unreadable from a DB dump."

### 2.4 Documents / RAG store (sidecar-owned, server-side search)
- `internal/documents/store.go:29-36` stores only document *metadata*; the raw bytes are streamed to the sidecar for ingestion (`internal/documents/handler.go:102,159`), never persisted by Go. The durable at-rest copy of document text is `document_chunks.content`.
- `document_chunks` (`internal/platform/db/migrations/000010_create_documents.up.sql`): `content TEXT NOT NULL`, `embedding vector(1536)` (re-typed to `vector(384)` in `000037_rag_change_embedding_dimension.up.sql`), plus **two indexes over plaintext**: `idx_document_chunks_embedding` (HNSW `vector_cosine_ops`) and `idx_document_chunks_fts` (GIN `to_tsvector('english', content)`).
- Written/read by the **Python sidecar**: INSERT in `pipeline.py:98-108`; retrieval `SELECT dc.content, 1 - (dc.embedding <=> $1) AS score ... ORDER BY dc.embedding <=> $1` (`ai-sidecar/src/rag/retriever.py:53-91`). Retrieved content flows back through `internal/platform/provider/rag_client.go:137-167` into the prompt (`internal/chat/rag.go:29-36`).

**Key architectural fact:** `document_chunks` content+embeddings are produced/consumed by a different process in a different language that does not hold the key, and the DB does server-side vector + full-text search over those columns. Messages/attachments are wholly Go-owned and not the subject of server-side similarity search.

---

## 3. Prerequisite A (BLOCKING) — authenticated, authorized download handler for attachment files

**Why it gates encryption:** files are served by an unauthenticated public static handler (`routepolicies.go:33`, `router.go:284`, `serve.go:12-42`). If files on disk become ciphertext envelopes, the public handler would serve **unreadable bytes**; decrypting inside the public handler would put decryption behind an **unauthenticated** endpoint — leaking every file to any anonymous caller. Encryption of files is therefore **blocked** until serving moves behind authn+authz.

**Design — replace static serving with a streaming, conversation-authorized download handler:**

1. **New route** (authenticated group): `GET /api/v1/conversations/{id}/attachments/{attachmentId}/download`, mounted inside the same auth middleware chain as the other attachment routes (`attachment_handler.go:394-399`), with `RequireScope("chat:read")`.
2. **Authz = conversation view.** Reuse `canViewConversation` (`attachment_handler.go:72-84`), which already fails closed. Load the attachment via `store.GetByID`, verify `att.ConversationID == convID` (same guard as `HandleDelete`, `attachment_handler.go:309-313`), else 404.
3. **Streaming decrypt.** Open the on-disk file, stream it through `crypto.Open` (envelope) chunk-wise to the response. Preserve the existing anti-stored-XSS headers from `serve.go:34-39` (`Content-Disposition: attachment`, `Content-Type: application/octet-stream`, `X-Content-Type-Options: nosniff`). Because files are always force-downloaded (never rendered inline), losing the direct `<img src>`-style URL is acceptable — the frontend already treats the URL as a download link.
4. **Route-policy table.** Remove/deprecate the Public `/public/uploads/*` entry (`routepolicies.go:33`) and stop mounting `uploads.Handler` (`router.go:284`) once no plaintext files remain; add the new download route as `Permission{ResourceType:"conversation", Perm:"view", IDParam:"id"}` (dispatcher checks it), or `HandlerEnforced` with a named isolation test if the derived-attachment lookup is preferred (mirror `TestAttachmentHandler_List_ForbiddenWithoutView`, `routepolicies.go:211-212`).
5. **Upload response.** Change `URL` (`attachment_handler.go:248`) from `/public/uploads/...` to the new authenticated download path.

**Ordering:** ship the authenticated handler serving **plaintext** files first (behavioral change only, independently testable), then switch on file encryption (§5.3). This decouples the authz change from the crypto change.

**Residual:** the download endpoint decrypts for any principal with conversation `view`. That is the intended trust boundary (same as reading the messages). At-rest encryption protects the disk/backup, not an authorized viewer — as intended.

---

## 4. Prerequisite B (BLOCKING for the claim) — the RAG chunk duplicate

Encrypting `message_attachments.extracted_content` and the raw file does **not** remove the plaintext copy in `document_chunks.content` for RAG-mode attachments (§2.3) or for uploaded documents (§2.4, which have *no* other at-rest copy — the sidecar chunk store is their only durable text). So "content is not readable from a DB dump" is **FALSE** for anything ingested into RAG unless the chunk store is also covered.

**Three ways to resolve; pick per §6/§7:**
- **(i) App-layer encrypt `document_chunks.content` in the sidecar** — closes the gap against a DB dump *and* a live-DB read, but requires giving the sidecar keyring access, a Python port of the envelope (§9), losing the FTS index, and a re-ingest. Embeddings still cannot be encrypted (§6).
- **(ii) Scope the claim** — state precisely that app-layer encryption covers only the Go-owned columns (messages, attachment `extracted_content`, attachment files), and that RAG chunk text (attachment- or document-sourced) is protected **only** by the TDE control (§7), not app-layer. This is the honest default if (i) is not funded.
- **(iii) Make the sidecar chunk store part of the TDE boundary** — same disk/backup protection as (ii), just naming the pgvector store explicitly in the TDE scope.

**Exact residual under the recommended posture (ii)+(iii):** after app-layer encrypting the Go-owned stores, `document_chunks.content` (all RAG chunk text, from both uploaded documents and RAG-mode attachments) and `document_chunks.embedding` remain **plaintext in the live database**. They are protected against stolen disks/backups **only** by storage-level TDE (§7), and are readable by anyone with a live DB session, a replica, SQL injection into the sidecar's queries, or the app/sidecar DB role. This is the precise gap the threat owner must accept or fund option (i) to close.

---

## 5. App-layer encryption of the Go-owned stores (uses foundation §3, `purpose="content"`)

All three use the shared envelope with `purpose="content"` and an AAD binding **object type + row id + column + tenant** (foundation §3.2), so a ciphertext cannot be moved between rows, columns, tenants, or object types.

### 5.1 `messages.content`
- **AAD:** `{Purpose:"content", ObjectType:"message", RowID:<message id>, Column:"content", Tenant:<conversation_id>}`. Conversations map 1:1 to a workspace, so `conversation_id` is the concrete scoping id the row carries (the "workspace/tenant" axis).
- **Row-id-before-insert wrinkle:** `Create` uses `INSERT ... RETURNING id` (`message_store.go:24-29`), so the id is unknown at seal time. **Resolution:** generate the message UUID in Go (`uuid.New()`) and include it in the INSERT column list instead of relying on the DB default, so the AAD can bind it. (Attachments already generate the id in Go — `attachment_handler.go:129`.)
- **Encrypt** in `MessageStore.Create`; **decrypt** in `ListByConversation` (`message_store.go:52-60`) and `ListDeletedMessages` (`message_store.go:104`), and any handler that renders content.
- **Collateral — token accounting:** `GetConversationUsage` (`message_store.go:82-92`) `LENGTH(content)/4` is wrong once `content` is ciphertext. **Fix:** rely on the stored `token_count`; backfill `token_count` for legacy null rows during the content backfill (§8) so the SQL SUM no longer needs `LENGTH(content)`. Drop the `LENGTH(content)/4` branch.

### 5.2 `message_attachments.extracted_content`
- **AAD:** `{Purpose:"content", ObjectType:"attachment", RowID:<attachment id>, Column:"extracted_content", Tenant:<conversation_id>}`.
- **Encrypt** on write in `attachment_store.go` `Create`; **decrypt** on read wherever `extracted_content` is surfaced (full-mode injection into the prompt).

### 5.3 Raw attachment files
- **AAD:** `{Purpose:"content", ObjectType:"attachment_file", RowID:<attachment id>, Column:"file", Tenant:<conversation_id>}`.
- **Encrypt on write** in `HandleUpload` before `os.WriteFile` (`attachment_handler.go:158`) — seal the bytes, write the envelope. **Decrypt on read** in the new download handler (§3) and anywhere else that reads the file (e.g. `message_handler.go` full-mode attach path). Binary framing (§3.1) since files are opaque bytes.
- **Gated on Prerequisite A (§3).** Do not encrypt files until the authenticated download handler is serving them.

### 5.4 Failure modes
Missing/wrong key → write fails (upload/message create errors, fail closed); read `Open` failure → treat as unavailable (500 / omit), never fall through to plaintext except via the dual-read `ErrNotEnvelope` path during rollout (§8).

---

## 6. Embeddings — NOT encrypted at app layer

`ORDER BY dc.embedding <=> $1` (`retriever.py:91`) and the HNSW index need vectors in the clear; encrypting them (envelope over the vector) makes server-side ANN impossible (you would pull, decrypt, and brute-force every vector per query) — infeasible for RAG. Embeddings are a **derived, lossy** projection of the content. Decision: **embeddings stay plaintext**, protected by TDE only (§7). Encrypting them is out of scope and only viable in a "RAG disabled" degenerate deployment.

---

## 7. The TDE / encrypted-volume control for the sidecar-owned `document_chunks`

The pragmatic control for `document_chunks` (both `content` and `embedding`) is **storage-level encryption**: Postgres TDE **or** encrypted block storage (LUKS / cloud-provider volume encryption) **plus encrypted backups**. Be explicit about the boundary:

**TDE PROTECTS (at-rest media):**
- a **stolen physical disk / detached volume / snapshot**;
- **backup files** and WAL archives on disk/object storage;
- a decommissioned drive that isn't wiped.

**TDE DOES NOT PROTECT (live plane):**
- a **live DB session** — the engine decrypts transparently, so any authenticated connection reads plaintext;
- a **read replica** served to a reader;
- **SQL injection** reaching the sidecar's queries;
- the **application/sidecar DB role** or a curious DBA;
- anything the running process can read.

**Contrast with app-layer (§5):** app-layer AEAD keeps ciphertext opaque even to a live DB session, replica, SQL injection, and the DB role — the plaintext only exists in the app/sidecar process holding the key. That is strictly stronger against the live plane, at the cost of losing server-side search (§6) and, for `document_chunks`, requiring the sidecar to hold the key (§9). TDE is transparent, zero-search-impact, no key sharing — but only covers the at-rest media.

**Net:** app-layer for the Go-owned stores (highest-value verbatim text/files, no search dependency); TDE as the baseline for the sidecar-owned pgvector store (content + embeddings), escalating `document_chunks.content` to app-layer (§9) only if the threat owner requires live-plane protection for RAG chunk text.

**TDE is an ops/infra deliverable**, not app code — this doc recommends it as the control; enabling and verifying it is an operational checklist item (§8 task 9).

---

## 8. Task breakdown (bite-sized, independently testable)

Prereqs first, then per-column crypto, each behind the shared foundation (TM-019 doc §3, tasks 1–3 there).

**Prerequisite A — authenticated download (no crypto yet):**
1. Add `GET /api/v1/conversations/{id}/attachments/{attachmentId}/download`; authz via `canViewConversation`; stream **plaintext** file. Test: view-required (mirror `TestAttachmentHandler_List_ForbiddenWithoutView`); cross-conversation attachment → 404.
2. Change upload response `URL` (`attachment_handler.go:248`) to the new path; add the route-policy entry; stop declaring/mounting the Public `/public/uploads/*` (`routepolicies.go:33`, `router.go:284`) once no plaintext files remain (sequence after task 7). Manifest test stays green.

**App-layer content (Go-owned), each independently:**
3. `messages.content`: app-side UUID generation + AAD-bound seal in `Create`, decrypt in read paths; fix `GetConversationUsage` (§5.1). Tests: round-trip, no-plaintext-at-rest, AAD cross-row rejection, usage-without-`LENGTH(content)`.
4. `message_attachments.extracted_content`: seal/open in `attachment_store.go`. Tests: round-trip, no-plaintext-at-rest, legacy read.
5. Raw attachment files: seal on upload, open in the download handler (task 1). Tests: round-trip download, no-plaintext-on-disk, legacy plaintext file read during window.

**Backfill (batched, idempotent, resumable — driven by `IsEnvelope`):**
6. Messages + attachment `extracted_content`: `UPDATE ... WHERE NOT IsEnvelope(col) LIMIT N`; also backfill `messages.token_count` for null rows. Idempotent via the envelope sniff.
7. Attachment files: filesystem pass, seal each non-envelope file in place, skip envelopes (magic `CPE1`). After completion, flip task 2's removal of the public mount.

**Sidecar / TDE:**
8. **Decide §4/§6 posture** (open question Q1) — scope-the-claim (ii)+(iii) vs app-layer sidecar (i).
9. **If TDE (recommended):** ops task to enable Postgres TDE / encrypted volumes + encrypted backups covering the pgvector store; verification checklist. No app code. Document the §7 residual and the §4 exact residual in the threat model.
10. **If app-layer sidecar (i) instead:** its own sub-plan — Python envelope parity (§9), share the content key via Vault, seal `content` on ingest (`pipeline.py:98-108`) with AAD `{content, document_chunk, document_id:chunk_index, content, workspace}`, open on retrieve (`retriever.py:53-91`), drop/rebuild-or-abandon the FTS index, re-ingest/backfill. Keep `embedding` plaintext.

**Cross-cutting:**
11. Key-rotation runbook using the keyring kid + dual-read window (foundation §3.4).

Tasks 1–2 are pure authz/behavior; 3–7 are per-column crypto atop the foundation; 8–10 are the sidecar fork; each ships and tests on its own.

---

## 9. If the sidecar must encrypt `document_chunks.content` (option 4(i)/8.10)

- **Python envelope parity:** implement the §3.1 binary framing and §3.2 AAD in Python (AES-256-GCM, 12-byte nonce, `CPE1` magic, HKDF `purpose="content"` from the shared master). Cross-language test vectors must round-trip Go↔Python.
- **Key distribution:** the sidecar gets the content-purpose key material via Vault — a real **expansion of the key's blast radius** into a second runtime. Note this explicitly in the threat model.
- **Search impact:** `idx_document_chunks_fts` becomes meaningless over ciphertext → drop it (retrieval currently orders by vector distance only, `retriever.py:91`, so FTS loss may be acceptable). Vector search is unaffected because embeddings stay plaintext (§6).
- **Migration:** re-ingest (`000037` already supports `UPDATE documents SET status='pending'` → re-ingest) or a sidecar-side batched re-encrypt of `content`. Embeddings untouched.

This is a larger effort with its own sub-plan; do not fold it into the Go-owned content phase.

---

## 10. Recommendation / verdict (reframed)

TM-018 is a **storage-encryption design with two blocking prerequisites**, not a quick column-wrap:

1. **Prerequisite A (§3):** replace the public `/public/uploads/*` static handler with an authenticated, conversation-authorized streaming download handler **before** encrypting files. Ship it serving plaintext first.
2. **Prerequisite B (§4):** the RAG chunk copy means encrypting the Go-owned columns does **not** make RAG-ingested content unreadable from a DB dump. Either scope the claim (recommended default) or fund sidecar app-layer encryption (§9).

**Recommended posture:** app-layer encrypt the Go-owned stores (`messages.content`, attachment `extracted_content`, raw files) with the shared `purpose="content"` envelope + AAD (§5); keep embeddings plaintext (§6); protect the sidecar-owned `document_chunks` (content + embeddings) with storage-level **TDE + encrypted backups** (§7); state the exact residual (§4). This closes the highest-value gap (verbatim chat/attachment text and files readable in a DB dump or on stolen disk, and files formerly served with no auth) using reviewed crypto, no search regression, and no key fork into the sidecar — while being honest that RAG chunk text has only at-rest-media protection until/unless option (i) is funded.

---

## 11. Open questions

### Resolved by this revision
- **Public file serving vs encryption (BLOCKING):** resolved — authenticated download handler is a hard prerequisite (§3), sequenced before file encryption.
- **"Not readable from a DB dump" is false for RAG content (BLOCKING):** resolved — explicit residual (§4) and a named fork (scope-the-claim vs sidecar app-layer).
- **What TDE does/doesn't protect:** resolved — explicit at-rest-media vs live-plane boundary (§7).
- **AAD / key hierarchy:** resolved — shared keyring/envelope, `purpose="content"`, per-column AAD (§5), rotation via kid dual-read (foundation §3.4).
- **Row-id-before-insert for messages:** resolved — app-side UUID generation (§5.1).
- **Token accounting on ciphertext:** resolved — use `token_count`, backfill nulls, drop `LENGTH(content)/4` (§5.1).

### Remaining for the human owner
1. **RAG chunk text (§4/§6/§9):** accept the scope-the-claim + TDE residual (recommended), or fund sidecar app-layer encryption (key into the sidecar, FTS loss, re-ingest)?
2. **Embeddings (§6):** confirm plaintext-with-TDE is acceptable given embeddings leak approximate semantics.
3. **Per-tenant keys?** Single master + HKDF per-purpose now (foundation §3.3) vs per-workspace keys (blast-radius isolation + crypto-shred delete, a key-hierarchy project). If per-tenant is required, it changes AAD/keyring and must be designed before the content backfill (§8).
4. **Attachment files (§5.3):** confirm in-place `uploadDir` envelope encryption vs moving to an encrypting object store.
5. **Dual-read window length** before legacy-plaintext branches and backfill scaffolding are removed.
</content>
