# UX Audit Phase 0: Safety and Truthfulness Implementation Plan

Created: 2026-04-22
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 1
Worktree: No
Type: Feature

## Summary

**Goal:** Fix three systemic safety/truthfulness issues: misleading document selection semantics, inconsistent API error handling, and opaque RAG system availability.

**Architecture:** Establish honest document/RAG mental model (workspace knowledge vs conversation attachments), build a family of typed request helpers for consistent error handling, and surface RAG health at both system and UI level.

**Tech Stack:** Go (backend API, migrations, health), TypeScript/React (frontend API helpers, UI components), gRPC proto (RAG retrieval filter), PostgreSQL (schema changes)

## Scope

### In Scope

- Fix `#` document picker to scope workspace RAG retrieval instead of creating fake attachments
- New `focused_document_ids` field in message send API with backend validation and retrieval narrowing
- `message_document_scopes` join table for persistence of focused doc selections
- Proto extension: add `document_ids` filter to `RetrieveRequest`
- Family of typed request helpers (`requestJson`, `requestVoid`, `requestForm`, `requestResponse`) in `client.ts`
- Migrate `documents.ts`, `prompts.ts`, `workspaces.ts`, `tokens.ts` to use new helpers
- Fix raw `fetch()` calls in `client.ts` (delete, export, revoke operations)
- Fix `attachments.ts` list/delete/updateMode missing error checks
- Migrate `usage.ts` and `admin.ts` to shared helpers (eliminate all separate request stacks)
- Python sidecar: implement server-side `document_ids` filtering in `retriever.py` SQL query
- Add `rag` field to `/readyz` health endpoint
- Update `useHealth` hook and `HealthStatus` type to include RAG status
- Documents page: system health banner (Available/Degraded/Unavailable)
- Documents page: update status model display (queued/processing/ready/failed/unavailable)
- Chat composer: disable `#` picker with explanation when RAG is unavailable
- DB migration: add `queued`, `unavailable` to `document_status` enum
- Update help text to reflect honest document model

### Out of Scope

- Phase 1-4 audit items (chat setup, onboarding, prompts, admin)
- Document chunk management UI
- Multi-workspace document scoping

## Approach

**Chosen:** Layered implementation — API helpers first (foundation), then document semantics (most complex), then RAG visibility (depends on health plumbing)

**Why:** API helpers establish the error handling foundation that all subsequent work builds on. Document semantics is the highest-risk change. RAG visibility is the safest and can validate the health infrastructure.

**Alternatives considered:**
- Document semantics first — rejected because new API calls in the document flow would immediately need error handling, creating rework
- All three streams in parallel — rejected because the API helper migration touches files that document semantics also modifies

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:**
  - `client.ts:13-37` — existing `request()` wrapper with `resp.ok` check and session-expiry event
  - `admin.ts:58-69` — similar `adminRequest()` pattern for admin endpoints
  - `message_handler.go:184-201` — attachment ID validation pattern (reuse for document ID validation)
  - `rag.go:12-39` — `BuildRAGContext()` for workspace RAG retrieval (will be extended)
  - `attachment_rag.go:34-67` — `RetrieveAttachmentChunks()` shows doc-ID-filtered retrieval pattern

- **Conventions:**
  - Frontend API modules: one file per domain in `web/src/api/`
  - Backend handlers: method receivers on `*Handler` structs
  - Migrations: sequential numbered files with up/down pairs
  - Models: `pkg/models/` with JSON and DB tags

- **Key files:**
  - `web/src/api/client.ts` — central API client, `request()` helper, all conversation/message methods
  - `web/src/api/documents.ts` — document API (currently no error checking)
  - `web/src/components/ChatInput.tsx` — chat composer with `#` document picker
  - `web/src/components/DocumentPicker.tsx` — the `#` autocomplete menu
  - `web/src/hooks/useHealth.ts` — polls `/readyz`, provides health status to components
  - `web/src/pages/DocumentsPage.tsx` — document management page
  - `internal/chat/message_handler.go` — message send handler, RAG context injection
  - `internal/chat/rag.go` — `BuildRAGContext()` workspace RAG retrieval
  - `internal/chat/attachment_rag.go` — attachment-scoped RAG retrieval
  - `internal/documents/handler.go` — document upload handler, async ingestion trigger
  - `internal/documents/store.go` — document CRUD
  - `cmd/server/main.go:200-237` — `/readyz` health endpoint
  - `proto/chatplatform/rag/v1/rag.proto` — gRPC RAG service definition

- **Gotchas:**
  - `ChatInput.tsx:235-259` creates fake `Attachment` objects from workspace documents — this is the core bug being fixed
  - Document upload handler (`documents/handler.go:109`) triggers async ingestion in a goroutine — if `ragClient` is nil, documents stay "pending" forever silently
  - The `document_status` enum in Postgres (`000010_create_documents.up.sql:1`) currently has `pending`, `processing`, `ready`, `error` — adding new values requires an ALTER TYPE migration
  - `useChat.ts:30` `sendMessage` passes `attachmentIds` — the new `focusedDocumentIds` must be a separate parameter path
  - The proto `RetrieveRequest` currently only supports `workspace_id` filter — adding `document_ids` requires proto regeneration

- **Domain context:**
  - Workspace documents = knowledge base (ambient RAG context for all messages in that workspace)
  - `#` selection = scoping/focusing retrieval to specific docs for one message
  - Conversation attachments = actual uploaded files (separate system, not workspace knowledge)
  - RAG sidecar = separate Python gRPC service that handles embedding and retrieval

## Runtime Environment

- **Start command:** `go run ./cmd/server/`
- **Port:** 8080
- **Deploy path:** Build frontend with `cd chatplatform/web && npm run build`, copy `dist/` to `chatplatform/internal/assets/dist/`, then `cd chatplatform && go build -o chatplatform-server ./cmd/server/`
- **Health check:** `GET /readyz`
- **Restart procedure:** Kill existing server process, start new binary

## Assumptions

- The RAG sidecar gRPC `Retrieve` can be extended with a `document_ids` field for server-side filtering without breaking existing clients — supported by proto3 optional field semantics — Tasks 5, 7 depend on this
- The Python sidecar SQL query in `retriever.py` can be extended with an `AND d.id = ANY()` clause for document filtering — supported by inspection of `retriever.py:43-60` — Task 7 depends on this
- The `document_status` Postgres enum can be extended with ALTER TYPE — supported by PostgreSQL ALTER TYPE ADD VALUE — Task 4 depends on this
- gRPC `conn.GetState()` provides a reliable connectivity signal without making an RPC call — supported by grpc-go documentation — Task 8 depends on this
- `useHealth` hook is already consumed by components that need RAG status — supported by `web/src/hooks/useHealth.ts` being imported in ChatPage — Task 8 depends on this
- Frontend test suite (66 files, 299+ tests) will need test updates for new request helpers — Tasks 2, 3 depend on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Proto regen breaks Python sidecar | Low | High | New field is optional; old clients ignore it. Test with existing sidecar. |
| Enum migration fails on existing data | Low | Medium | Migration only adds values, never removes. No data needs to change status. |
| API helper migration breaks existing tests | Medium | Medium | Migrate one module at a time, run full test suite after each. |
| Focused doc IDs lost on regenerate | Medium | High | Persist in `message_document_scopes` table; regeneration reads them back. |

## Goal Verification

### Truths

1. Selecting a workspace document via `#` narrows RAG retrieval to that document for the sent message — no fake attachment objects are created
2. A message sent with `focused_document_ids` retrieves chunks only from those documents, not the full workspace
3. Sending a message without `focused_document_ids` in a workspace with documents retrieves from all workspace documents (existing behavior preserved)
4. Focused document selections survive message regeneration
5. Every frontend API call that previously swallowed errors now surfaces them via alerts or throws
6. `/readyz` reports RAG sidecar status as `ok`, `unavailable`, or `error`
7. Documents page shows a banner when RAG is unavailable, with clear explanation
8. The `#` picker is disabled with an explanation when RAG is unavailable
9. Document status uses `queued`/`processing`/`ready`/`failed`/`unavailable` — no ambiguous "pending"

### Artifacts

- `web/src/api/client.ts` — `requestJson`, `requestVoid`, `requestForm`, `requestResponse` helpers
- `web/src/api/documents.ts`, `prompts.ts`, `workspaces.ts`, `tokens.ts`, `usage.ts`, `admin.ts`, `attachments.ts` — migrated to shared helpers
- `web/src/components/ChatInput.tsx` — focused docs state, no fake attachments
- `internal/chat/message_handler.go` — `focused_document_ids` in request, validation, narrowed RAG
- `internal/platform/db/migrations/000029_*` — `message_document_scopes` table, enum extension
- `proto/chatplatform/rag/v1/rag.proto` — `document_ids` in `RetrieveRequest`
- `ai-sidecar/src/rag/retriever.py` — server-side `document_ids` SQL filtering
- `ai-sidecar/src/rag/service.py` — passes `document_ids` from gRPC request to retriever
- `internal/documents/handler.go` — updated status literals (queued/failed/unavailable)
- `cmd/server/main.go` — RAG health in `/readyz`
- `web/src/pages/DocumentsPage.tsx` — health banner, updated status display

## E2E Test Scenarios

### TS-001: Focused Document Scoping via # Picker
**Priority:** Critical
**Preconditions:** Logged in, workspace with at least 2 ready documents, active conversation in that workspace
**Mapped Tasks:** Task 5, Task 6

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to chat page with active conversation | Chat page loads with message input |
| 2 | Type `#` in the chat input | Document picker appears showing workspace documents |
| 3 | Select a document from the picker | "Focused docs" chip appears (not attachment chip), `#` text removed from input |
| 4 | Type a question and press Enter | Message sends successfully, no error |
| 5 | Read the assistant response | Response references content from the focused document |

### TS-002: RAG Unavailable State
**Priority:** High
**Preconditions:** Logged in, RAG sidecar not running
**Mapped Tasks:** Task 8, Task 9

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to Documents page | Banner shows "Document processing unavailable" or similar |
| 2 | Navigate to chat page, type `#` | Picker shows disabled/empty state with explanation |
| 3 | Check `/readyz` endpoint | Response includes `rag: "unavailable"` |

### TS-004: Focused Document Persistence on Regeneration
**Priority:** High
**Preconditions:** Logged in, conversation with a focused-document message already sent (from TS-001)
**Mapped Tasks:** Task 5

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to the conversation from TS-001 | Previous messages visible, including focused-doc message |
| 2 | Click regenerate on the assistant response | Regeneration starts |
| 3 | Read the regenerated assistant response | Response still references content from the same focused document |
| 4 | Inspect the request (via network or server logs) | Regeneration used the same focused document scope as the original message |

### TS-003: API Error Visibility
**Priority:** High
**Preconditions:** Logged in
**Mapped Tasks:** Task 2, Task 3

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to Documents page with no workspace selected | Appropriate empty state (not a JSON parse error) |
| 2 | Attempt an API call that returns an error status | User sees an alert with the error message, not a silent failure |

## Progress Tracking

- [x] Task 1: Create typed request helper family
- [x] Task 2: Migrate API modules to request helpers
- [x] Task 3: Fix raw fetch() calls in client.ts, attachments.ts, usage.ts, admin.ts
- [x] Task 4: Database migration, enum extension, and backend write-path updates
- [x] Task 5: Backend focused document validation and narrowed RAG retrieval
- [x] Task 6: Frontend focused document selection (ChatInput, DocumentPicker)
- [x] Task 7: Proto extension and sidecar server-side document_ids filtering
- [x] Task 8: RAG health in /readyz and useHealth
- [x] Task 9: Documents page health banner and updated status display
- [x] Task 10: Chat composer RAG availability gating
- [x] Task 11: Help text updates

**Total Tasks:** 11 | **Completed:** 11 | **Remaining:** 0

## Implementation Tasks

### Task 1: Create Typed Request Helper Family

**Objective:** Build a family of typed request helpers in `client.ts` that share `resp.ok` checking and session-expiry behavior, replacing the single `request()` function.

**Dependencies:** None

**Files:**

- Modify: `chatplatform/web/src/api/client.ts`
- Test: `chatplatform/web/src/api/client.test.ts` (create if not exists)

**Key Decisions / Notes:**

- Keep existing `request()` as `requestJson<T>()` — same logic, new name
- Add `requestVoid()` — for DELETE/204 endpoints, checks `resp.ok` but doesn't parse body
- Add `requestForm<T>()` — for multipart uploads, checks `resp.ok`, returns parsed JSON
- Add `requestResponse()` — for binary/download endpoints, checks `resp.ok`, returns raw Response
- All four share: `credentials: 'include'`, `resp.ok` check, 401 → `session-expired` event, structured error throw
- Export old `request` name as alias for `requestJson` to avoid breaking existing callers during migration (remove alias in Task 2)

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] `requestJson`, `requestVoid`, `requestForm`, `requestResponse` exported from `client.ts`
- [ ] Each helper correctly throws on non-ok response with error message
- [ ] Each helper fires `session-expired` on 401
- [ ] `requestVoid` returns void on success (no body parsing)
- [ ] `requestForm` does not set Content-Type (browser sets multipart boundary)

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

---

### Task 2: Migrate API Modules to Request Helpers

**Objective:** Convert `documents.ts`, `prompts.ts`, `workspaces.ts`, and `tokens.ts` from raw `fetch().then(r => r.json())` to the new typed helpers.

**Dependencies:** Task 1

**Files:**

- Modify: `chatplatform/web/src/api/documents.ts`
- Modify: `chatplatform/web/src/api/prompts.ts`
- Modify: `chatplatform/web/src/api/workspaces.ts`
- Modify: `chatplatform/web/src/api/tokens.ts`
- Test: existing test files for these modules

**Key Decisions / Notes:**

- `documents.ts`: `upload` → `requestForm`, `list` → `requestJson`, `delete` → `requestVoid`
- `prompts.ts`: `list`/`listCommands` → `requestJson`, `create`/`update` → `requestJson`, `delete` → `requestVoid`
- `workspaces.ts`: `list`/`listMembers`/`searchUsers` → `requestJson`, `create`/`update` → `requestJson`, `addMember`/`removeMember` → `requestVoid`
- `tokens.ts`: `list` → `requestJson`, `create` → `requestJson`, `revoke` → `requestVoid`
- After migration, remove the `request` alias from Task 1

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] No raw `fetch()` calls remain in documents.ts, prompts.ts, workspaces.ts, tokens.ts
- [ ] All API errors in these modules produce thrown errors (not silent failures)
- [ ] Full test suite passes (not just modified files)

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

---

### Task 3: Fix Raw fetch() Calls in client.ts, attachments.ts, usage.ts, and admin.ts

**Objective:** Convert ALL remaining raw `fetch()` calls and eliminate separate request stacks so the entire frontend uses one error handling model.

**Dependencies:** Task 1

**Files:**

- Modify: `chatplatform/web/src/api/client.ts`
- Modify: `chatplatform/web/src/api/attachments.ts`
- Modify: `chatplatform/web/src/api/usage.ts`
- Modify: `chatplatform/web/src/api/admin.ts`
- Test: existing test files

**Key Decisions / Notes:**

- `client.ts` raw fetch calls: `deleteConversation` → `requestVoid`, `deleteMessage` → `requestVoid`, `revokeShare` → `requestVoid`, `exportConversation` → `requestResponse`, `removeVote` → `requestVoid`, `deleteSavedQuery` → `requestVoid`
- `attachments.ts`: `list` → `requestJson`, `delete` → `requestVoid`, `updateMode` → `requestVoid`. `upload` already checks `resp.ok` — convert to `requestForm` for consistency.
- `usage.ts`: remove local `request()` wrapper (lines 11-22), import `requestJson`/`requestResponse` from `client.ts`. `exportCSV` → `requestResponse`.
- `admin.ts`: remove local `adminRequest()` wrapper (lines 58-69), import shared helpers. The `/admin` path prefix can be handled by a thin wrapper or by each call. Raw fetch calls: `deleteProvider` → `requestVoid`, `updateUserStatus` → `requestVoid`, `deleteUser` → `requestVoid`.
- After this task, zero API modules should have their own `request()` or `fetch()` wrappers

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] No raw `fetch()` calls remain in any API module (except SSE streaming in sse.ts)
- [ ] No duplicate `request()` or `adminRequest()` wrappers exist — all modules use helpers from `client.ts`
- [ ] Full test suite passes

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

---

### Task 4: Database Migration, Enum Extension, and Backend Write-Path Updates

**Objective:** Create migration 000029 with `message_document_scopes` join table and extended `document_status` enum, then update all backend code that writes document status to use the new values.

**Dependencies:** None

**Files:**

- Create: `chatplatform/internal/platform/db/migrations/000029_add_document_scopes_and_status.up.sql`
- Create: `chatplatform/internal/platform/db/migrations/000029_add_document_scopes_and_status.down.sql`
- Modify: `chatplatform/internal/documents/handler.go` (update status literals in write paths)

**Key Decisions / Notes:**

- `message_document_scopes` schema:
  ```sql
  CREATE TABLE message_document_scopes (
      message_id  UUID NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
      document_id UUID NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
      PRIMARY KEY (message_id, document_id)
  );
  ```
- Enum extension: `ALTER TYPE document_status ADD VALUE 'queued';`, `ALTER TYPE document_status ADD VALUE 'failed';`, `ALTER TYPE document_status ADD VALUE 'unavailable';`
- Note: `ALTER TYPE ... ADD VALUE` cannot be run inside a transaction in PostgreSQL — the migration tool may need `-- migrate:no-transaction` or equivalent
- Down migration: drop table and note that enum values cannot be removed in PostgreSQL (document this)
- Migration data update: `UPDATE documents SET status = 'queued' WHERE status = 'pending';` and `UPDATE documents SET status = 'failed' WHERE status = 'error';`
- **Backend write-path updates in `handler.go`:**
  - `handler.go:77` — change `Status: "pending"` → `Status: "queued"` (document creation)
  - `handler.go:111` — change `UpdateStatus(... "processing" ...)` stays as "processing"
  - `handler.go:115` — change `UpdateStatus(... "error" ...)` → `UpdateStatus(... "failed" ...)`
  - `handler.go:118` — `UpdateStatus(... "ready" ...)` stays as "ready"
  - Add new behavior: when `ragClient == nil` in `HandleUpload`, set status to `"unavailable"` instead of `"queued"` (so the user sees "this won't be processed" rather than "waiting to be processed")
- Also update any tests that assert on these status values

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Migration applies cleanly on fresh database
- [ ] Migration applies cleanly on database with existing data
- [ ] Down migration drops the table
- [ ] `handler.go` uses "queued" (not "pending") when creating documents
- [ ] `handler.go` uses "failed" (not "error") for ingest failures
- [ ] `handler.go` uses "unavailable" when ragClient is nil
- [ ] No code anywhere writes the old "pending" or "error" status values

**Verify:**

- `cd chatplatform && go test ./internal/documents/... -v && go test ./internal/platform/db/... -v`

---

### Task 5: Backend Focused Document Validation and Narrowed RAG Retrieval

**Objective:** Add `focused_document_ids` to `SendMessageRequest`, validate them, persist scope, and narrow RAG retrieval when present.

**Dependencies:** Task 4, Task 7

**Files:**

- Modify: `chatplatform/internal/chat/message_handler.go`
- Modify: `chatplatform/internal/chat/rag.go`
- Modify: `chatplatform/internal/documents/store.go` (add `GetByIDs` method)
- Modify: `chatplatform/pkg/models/message.go` (add `FocusedDocumentIDs` field)
- Create: `chatplatform/internal/chat/document_scope_store.go` (store for join table)
- Test: `chatplatform/internal/chat/message_handler_test.go`, `chatplatform/internal/chat/rag_test.go`

**Key Decisions / Notes:**

- Add `FocusedDocumentIDs []string` to `SendMessageRequest` (`message_handler.go:124`)
- Validation in `HandleSendMessage` (after attachment validation):
  1. Parse each as UUID
  2. Fetch document by ID — must exist, status must be "ready"
  3. Document `workspace_id` must match conversation `workspace_id`
  4. User must have access (via ReBAC or workspace membership)
- After saving user message, persist to `message_document_scopes`
- Modify `BuildRAGContext` signature: add optional `documentIDs []string` parameter
  - If `documentIDs` is non-empty: pass to `ragClient.Retrieve()` with the new proto filter
  - If empty: existing workspace-wide retrieval behavior
- In `HandleRegenerateMessage`: load focused doc IDs from `message_document_scopes` for the last user message
- New `DocumentScopeStore` with methods: `Save(ctx, messageID, documentIDs)`, `GetByMessage(ctx, messageID)`

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] `POST /conversations/{id}/messages` accepts `focused_document_ids` and validates them
- [ ] Focused doc IDs persisted in `message_document_scopes`
- [ ] RAG retrieval narrows to focused docs when present
- [ ] Workspace-wide retrieval works when no focused docs specified (regression check)
- [ ] Regeneration preserves focused document scope from original message

**Verify:**

- `cd chatplatform && go test ./internal/chat/... -v`

---

### Task 6: Frontend Focused Document Selection

**Objective:** Refactor `ChatInput` to maintain focused documents as separate state from attachments, and update `DocumentPicker` to display them correctly.

**Dependencies:** Task 5

**Files:**

- Modify: `chatplatform/web/src/components/ChatInput.tsx`
- Modify: `chatplatform/web/src/components/DocumentPicker.tsx`
- Modify: `chatplatform/web/src/hooks/useChat.ts`
- Modify: `chatplatform/web/src/api/sse.ts`
- Create: `chatplatform/web/src/components/FocusedDocChips.tsx`
- Test: `chatplatform/web/src/components/ChatInput.test.tsx`, `chatplatform/web/src/components/DocumentPicker.test.tsx`

**Key Decisions / Notes:**

- New state in `ChatInput`: `focusedDocs: Document[]` (separate from `attachments: Attachment[]`)
- `handleDocumentSelect` (line 235): instead of creating fake Attachment, add to `focusedDocs` state
- New `FocusedDocChips` component: renders focused docs as labeled chips ("Focused: filename.pdf") with remove button — visually distinct from attachment chips
- `handleSend` (line 116): pass `focusedDocumentIds` as separate parameter to `onSend`
- Update `onSend` prop type: `(content: string, attachmentIds?: string[], focusedDocumentIds?: string[]) => void`
- `useChat.ts` `sendMessage`: accept and forward `focusedDocumentIds`
- `sse.ts` `streamMessage`: add `focused_document_ids` to request body
- Remove the entire "Create attachment from workspace document" section at `ChatInput.tsx:243-259`

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Selecting a doc via `#` adds it to focused docs state (not attachments)
- [ ] Focused docs display as distinct chips, removable
- [ ] Message send includes `focused_document_ids` in request body
- [ ] No fake Attachment objects are created anywhere
- [ ] Full test suite passes

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

---

### Task 7: Proto Extension and Sidecar Server-Side document_ids Filtering

**Objective:** Add `document_ids` field to `RetrieveRequest` proto, regenerate bindings, update the Go client, and implement server-side filtering in the Python sidecar.

**Dependencies:** None

**Files:**

- Modify: `chatplatform/proto/chatplatform/rag/v1/rag.proto`
- Regenerate: `chatplatform/internal/platform/provider/gen/chatplatform/rag/v1/rag.pb.go`
- Regenerate: `chatplatform/internal/platform/provider/gen/chatplatform/rag/v1/rag_grpc.pb.go`
- Modify: `chatplatform/internal/platform/provider/rag_client.go` (update `Retrieve` to accept doc IDs)
- Regenerate: `chatplatform/ai-sidecar/proto/chatplatform/rag/v1/rag_pb2.py`
- Modify: `chatplatform/ai-sidecar/src/rag/service.py` (pass document_ids to retriever)
- Modify: `chatplatform/ai-sidecar/src/rag/retriever.py` (add `AND d.id = ANY($N::uuid[])` filter to SQL query)

**Key Decisions / Notes:**

- Add to `RetrieveRequest`: `repeated string document_ids = 4;`
- This is backwards-compatible: old clients don't send the field, old servers ignore it
- Update `RAGClient.Retrieve()` signature to accept optional `documentIDs []string`
- When `documentIDs` is non-empty, set `req.DocumentIds` before calling gRPC
- **Server-side filtering is mandatory** for correctness: the sidecar returns top-K results, so if focused docs rank below other workspace docs, client-side filtering would return empty results. The sidecar SQL in `retriever.py:43-60` needs `AND d.id = ANY($N::uuid[])` when `document_ids` is provided — this ensures the vector search is scoped before top-K limiting.
- `service.py:40-58`: pass `document_ids` from `request.document_ids` to `retriever.retrieve()`
- `retriever.py:24-29`: add `document_ids: list[str] | None = None` parameter, add SQL WHERE clause
- Regeneration command: `protoc --go_out=. --go-grpc_out=. proto/chatplatform/rag/v1/rag.proto`

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Proto compiles cleanly
- [ ] `RAGClient.Retrieve()` accepts optional document IDs
- [ ] Python sidecar `Retrieve` handler passes `document_ids` to retriever
- [ ] Python retriever SQL filters by `document_ids` when provided (server-side, before top-K)
- [ ] When document IDs provided, results contain ONLY chunks from those documents
- [ ] When document IDs empty, existing behavior preserved
- [ ] Integration-style proof: given a workspace where a focused doc ranks low in workspace-wide retrieval, scoped retrieval still returns its chunks (proves top-K is computed after doc scoping, not before)

**Verify:**

- `cd chatplatform && go build ./... && go test ./internal/platform/provider/... -v`
- `cd chatplatform/ai-sidecar && uv run pytest -q` (if tests exist)

---

### Task 8: RAG Health in /readyz and useHealth

**Objective:** Add RAG sidecar status to the `/readyz` health endpoint and update the frontend health hook.

**Dependencies:** None

**Files:**

- Modify: `chatplatform/cmd/server/main.go` (health endpoint)
- Modify: `chatplatform/web/src/hooks/useHealth.ts`
- Test: `chatplatform/web/src/hooks/useHealth.test.ts` (if exists)

**Key Decisions / Notes:**

- In `cmd/server/main.go:200-237`: add `ragStatus` to the `/readyz` response
  - If `ragClient == nil`: `"unavailable"` (sidecar not configured)
  - If configured: use `ragClient.conn.GetState()` (gRPC `connectivity.State`) — no RPC call needed
    - `connectivity.Ready` → `"ok"`
    - `connectivity.Idle` → `"ok"` (normal pre-first-call state)
    - `connectivity.Connecting` → `"ok"` (transient, will resolve)
    - `connectivity.TransientFailure` → `"error"`
    - `connectivity.Shutdown` → `"error"`
  - This avoids making a Retrieve RPC on every 30-second health poll from every open browser tab
  - **Implementation note:** Treating `Connecting` as "ok" is pragmatic. Add a code comment noting that a future "degraded" state may be warranted for stricter UX honesty.
  - Add `GetState() connectivity.State` method to `RAGClient` (expose `conn.GetState()`)
  - The RAG client variable needs to be accessible in the handler closure — move `/readyz` registration after RAG client init (currently at line 239-249), or capture a `*RAGClient` pointer that gets set after init.
- Update `HealthStatus` interface: add `rag: string`
- Default `rag: 'unknown'` until first poll completes

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] `/readyz` response includes `rag` field with value `ok`, `unavailable`, or `error`
- [ ] `useHealth()` returns RAG status
- [ ] Frontend TypeScript compiles with updated `HealthStatus` type

**Verify:**

- `cd chatplatform && go build ./cmd/server/ && cd web && npx tsc --noEmit && npm test -- --silent`

---

### Task 9: Documents Page Health Banner and Updated Status Display

**Objective:** Show RAG system health banner on Documents page and update document status labels to use the new enum values.

**Dependencies:** Task 4, Task 8

**Files:**

- Modify: `chatplatform/web/src/pages/DocumentsPage.tsx`
- Modify: `chatplatform/web/src/api/documents.ts` (update `Document` interface status type)
- Test: `chatplatform/web/src/pages/DocumentsPage.test.tsx`

**Key Decisions / Notes:**

- Import `useHealth` hook in DocumentsPage
- At top of page (after workspace switcher, before upload section): render a PatternFly `Alert` banner:
  - `rag === 'ok'`: no banner (or subtle green "Indexing available")
  - `rag === 'unavailable'`: `Alert variant="warning"` — "Document indexing is not available. Uploads will not be processed."
  - `rag === 'error'`: `Alert variant="danger"` — "Document indexing service error. New uploads may not be processed."
- When RAG is unavailable, disable the Upload button
- Update status label colors:
  - `queued` → blue (was "pending")
  - `processing` → blue
  - `ready` → green
  - `failed` → red (was "error")
  - `unavailable` → grey
- Update the HelpTooltip description to reflect honest model: "Upload documents to add knowledge to this workspace. Documents are automatically used as context when chatting in this workspace."

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Health banner appears when RAG is unavailable or errored
- [ ] Upload button disabled when RAG unavailable
- [ ] Status labels use new values with correct colors
- [ ] Help tooltip updated

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

---

### Task 10: Chat Composer RAG Availability Gating

**Objective:** Disable the `#` document picker with an explanation when RAG is unavailable.

**Dependencies:** Task 8

**Files:**

- Modify: `chatplatform/web/src/components/ChatInput.tsx`
- Modify: `chatplatform/web/src/pages/ChatPage.tsx` (pass health status)
- Test: `chatplatform/web/src/components/ChatInput.test.tsx`

**Key Decisions / Notes:**

- Add `ragAvailable?: boolean` prop to `ChatInputProps`
- In `handleContentChange` (line 287): when `#` is typed and `ragAvailable` is false, show a disabled picker state or inline message "Document search unavailable" instead of fetching documents
- Alternatively: show the picker but with a single disabled item explaining the state
- ChatPage passes `health.rag === 'ok'` as `ragAvailable` prop
- Placeholder text should conditionally omit "# for docs" when RAG is unavailable

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] `#` in chat input shows explanation when RAG unavailable (not a broken picker)
- [ ] Placeholder text adapts based on RAG availability
- [ ] When RAG is available, `#` picker works as before (regression check)

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

---

### Task 11: Help Text Updates

**Objective:** Update help page content to reflect the honest document model.

**Dependencies:** Task 6, Task 9

**Files:**

- Modify: `chatplatform/web/src/pages/HelpPage.tsx`

**Key Decisions / Notes:**

- Update "Using Documents in Chat" section (line 214-218):
  - Current: "Type # in the chat input to open the document picker. Select documents to attach them to your message for RAG context."
  - New: "Documents uploaded to a workspace are automatically used as context when chatting in that workspace. Type # to focus retrieval on specific documents for your message."
- Distinguish uploaded vs indexed: "Check the Documents page to see indexing status. Only 'Ready' documents provide context for chat."
- Add explanation of workspace-level vs focused behavior

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Help text accurately describes the document/RAG model
- [ ] No mention of "attach" for workspace documents
- [ ] Distinction between "uploaded" and "indexed" is clear

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

## Open Questions

1. Should the `#` picker show MCP tools and focused documents in the same menu, or should they be separated? Currently they share the picker — if we're changing the document selection semantics, this might be a good time to split them. **Recommendation:** Keep them together for now (both are `#` triggered), revisit in Phase 1.

### Deferred Ideas

- Per-document chunk count and preview in the `#` picker
- Document version history
- Cross-workspace document search
- RAG retrieval quality metrics / relevance scoring UI
