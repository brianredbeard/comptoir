# Power User History Management Implementation Plan

Created: 2026-04-22
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

## Summary

**Goal:** Redesign conversation history with distinct browse/manage modes, real batch operations, and improved row identity with preview snippets — making cleanup and navigation fast for power users.

**Architecture:** Refactor `GroupedConversationList` into two distinct modes (Browse/Manage) with a toggle button. Enhance the conversations API to include preview snippets and message counts. Replace single-item delete loops with the existing batch delete endpoint. Enrich conversation rows with snippet and workspace badge.

**Tech Stack:** Go (backend API), TypeScript/React (PatternFly), PostgreSQL (subquery)

## Scope

### In Scope

- Browse/Manage toggle in sidebar header
- Browse mode: click-to-open, search/filter, lightweight row metadata, no per-row action clutter
- Manage mode: checkboxes on rows, row-click selects, bulk action bar (Done to exit, Select all, Delete selected, Delete untitled)
- Batch delete using `api.batchDeleteConversations()` instead of looping single deletes
- Row metadata: title, snippet (first user message preview), timestamp, workspace badge (non-Personal only)
- Backend: add `preview` and `message_count` fields to conversations list response
- Keyboard shortcut: `m` to toggle browse/manage

### Out of Scope

- Move conversations between workspaces (mentioned but deferred)
- Pagination/infinite scroll for conversation list
- Conversation archiving
- Full-text search across message content

## Approach

**Chosen:** Refactor GroupedConversationList in-place with mode state, add preview/message_count to backend conversations query.

**Why:** Single component, mode-driven rendering. Backend preview avoids N+1 client-side message fetches. Batch delete endpoint already exists — just needs wiring.

**Alternatives considered:**
- Separate ManagePanel component — rejected (duplicates list rendering, harder to maintain)
- Client-side message loading for snippets — rejected (N+1 API calls, slow for large lists)

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:**
  - `GroupedConversationList.tsx` — current sidebar component (~520 lines), has selection mode already
  - `api.batchDeleteConversations()` in `client.ts:154` — existing batch endpoint
  - `internal/chat/handler.go:179` — `HandleList` uses `store.GetByIDs()` to fetch conversations
  - `internal/chat/store.go` — conversation store with SQL queries

- **Key files:**
  - `web/src/components/GroupedConversationList.tsx` — main sidebar (browse + manage modes)
  - `web/src/components/ConversationContextMenu.tsx` — per-row action menu
  - `web/src/api/client.ts` — `api.batchDeleteConversations`, `Conversation` interface
  - `internal/chat/handler.go` — `HandleList` conversations endpoint
  - `internal/chat/store.go` — conversation store SQL queries
  - `pkg/models/conversation.go` — `Conversation` struct

- **Gotchas:**
  - `GroupedConversationList.tsx:476-479` loops `onDelete(id)` for bulk delete — this is the bug to fix
  - `Conversation` model has no `preview` or `message_count` fields — these need to be added
  - The `HandleList` endpoint uses ReBAC for access control — the preview subquery must respect soft-deleted messages
  - `selectMode` state already exists (line 88) — refactor to use a `mode: 'browse' | 'manage'` pattern instead

## Runtime Environment

- **Start command:** `go run ./cmd/server/`
- **Port:** 8080
- **Deploy path:** `cd chatplatform/web && npm run build`, copy `dist/` to `internal/assets/dist/`, `go build -o chatplatform-server ./cmd/server/`
- **Health check:** `GET /readyz`

## Assumptions

- `api.batchDeleteConversations()` backend endpoint exists at `internal/chat/handler.go:451` (`HandleBatchDelete`) with ReBAC authorization per ID — verified via grep. Task 3 depends on this.
- The messages table has an index on `(conversation_id, created_at)` (`000003_create_messages.up.sql:15`) — sufficient for the preview subquery since it narrows by conversation_id first, then filters few rows by role. No additional migration needed. Task 1 depends on this.
- Existing tests for GroupedConversationList will need updates — Tasks 2, 4 depend on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Preview subquery slows conversation list | Medium | Medium | Use LATERAL JOIN with LIMIT 1; add index if needed |
| Keyboard shortcut conflicts | Low | Low | Only active when sidebar is focused; use standard 'm' key |
| Large selection count overwhelms batch delete | Low | Medium | Backend batch endpoint already handles arrays; frontend shows progress |

## Goal Verification

### Truths

1. Browse mode shows click-to-open rows with search/filter, no checkboxes or bulk controls
2. Manage mode shows checkboxes on every row, row-click selects, and a bulk action bar
3. Toggling between modes preserves the conversation list but changes row behavior
4. Bulk delete uses the batch API endpoint (single request, not looped deletes)
5. Conversation rows show: title, snippet (first user message preview), timestamp, workspace badge (non-Personal)
6. Untitled conversations show the snippet as primary identifier
  (Note: state indicators like shared/attachments/tools are deferred — the backend doesn't expose these in the conversation list payload yet)
7. Pressing 'm' toggles between browse and manage modes

### Artifacts

- `web/src/components/GroupedConversationList.tsx` — refactored with browse/manage modes
- `web/src/api/client.ts` — `Conversation` interface with `preview` and `message_count`
- `internal/chat/handler.go` — conversations list with preview/message_count
- `internal/chat/store.go` — SQL subquery for preview

## E2E Test Scenarios

### TS-001: Browse Mode Default
**Priority:** Critical
**Preconditions:** Logged in, multiple conversations exist
**Mapped Tasks:** Task 2

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to chat page | Sidebar shows conversations in browse mode — no checkboxes |
| 2 | Click a conversation row | Conversation opens in main panel |
| 3 | Look at row metadata | Each row shows title, snippet preview, timestamp |

### TS-002: Enter Manage Mode and Bulk Delete
**Priority:** Critical
**Preconditions:** Logged in, multiple conversations exist
**Mapped Tasks:** Task 2, Task 3

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Click "Manage" button in sidebar | Mode switches — checkboxes appear on rows, bulk action bar visible |
| 2 | Click 2-3 conversation rows | Rows become selected (checkboxes checked), count shown in action bar |
| 3 | Click "Delete" in action bar | Confirmation modal shows selected conversation titles |
| 4 | Confirm delete | Conversations deleted in single batch request, list updates |
| 5 | Click "Done" | Returns to browse mode, checkboxes disappear |

### TS-003: Row Identity for Untitled Conversations
**Priority:** High
**Preconditions:** Logged in, multiple untitled conversations with different first messages
**Mapped Tasks:** Task 1, Task 4

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Look at untitled conversation rows | Each shows snippet of first user message below the "Untitled chat" title |
| 2 | Hover over timestamp | Absolute date/time shown in tooltip |

## Progress Tracking

- [x] Task 1: Add preview and message_count to conversations API
- [x] Task 2: Implement browse/manage toggle modes
- [x] Task 3: Wire batch delete
- [x] Task 4: Enhance row rendering with metadata
- [x] Task 5: Tests

**Total Tasks:** 5 | **Completed:** 5 | **Remaining:** 0

## Implementation Tasks

### Task 1: Add Preview and Message Count to Conversations API

**Objective:** Extend the conversations list response to include `preview` (first user message, truncated) and `message_count` fields.

**Dependencies:** None

**Files:**

- Modify: `chatplatform/pkg/models/conversation.go` — add `Preview` and `MessageCount` fields
- Modify: `chatplatform/internal/chat/store.go` — update SQL to include preview subquery
- Modify: `chatplatform/web/src/api/client.ts` — update `Conversation` interface
- Test: `chatplatform/internal/chat/store_test.go`

**Key Decisions / Notes:**

- Add to Conversation struct: `Preview *string json:"preview,omitempty"` and `MessageCount int json:"message_count"`
- SQL: Use a LATERAL JOIN or correlated subquery to get the first user message content (truncated to 100 chars)
- Query: `LEFT JOIN LATERAL (SELECT LEFT(content, 100) as preview FROM messages WHERE conversation_id = c.id AND role = 'user' AND deleted_at IS NULL ORDER BY created_at ASC LIMIT 1) preview_sub ON true`
- Also add message count: `(SELECT COUNT(*) FROM messages WHERE conversation_id = c.id AND deleted_at IS NULL) as message_count`
- Update `GetByIDs` and `ListByOwner` methods in store.go

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] GET /conversations response includes `preview` and `message_count` fields
- [ ] Preview is first user message content truncated to 100 chars
- [ ] Message count excludes soft-deleted messages

**Verify:**

- `cd chatplatform && go test ./internal/chat/... -v`

---

### Task 2: Implement Browse/Manage Toggle Modes

**Objective:** Refactor GroupedConversationList to have explicit Browse and Manage modes with a toggle button.

**Dependencies:** None (can use existing row rendering, enhanced in Task 4)

**Files:**

- Modify: `chatplatform/web/src/components/GroupedConversationList.tsx`
- Test: `chatplatform/web/src/components/GroupedConversationList.test.tsx`

**Key Decisions / Notes:**

- Replace `selectMode: boolean` with `mode: 'browse' | 'manage'`. Remove all references to "select mode", "Cancel" — use Browse/Manage and "Done" exclusively.
- **Browse mode header:** "New Chat" + "Manage" buttons. Search visible. Filters visible.
- **Manage mode header:** "Done" (exits manage, returns to browse) + "Select all" + "Delete untitled" buttons. No "Cancel" or "Clear" — "Done" is the only exit.
- Browse: `onClick` on row → `onSelect(conv.id)` (navigate). No checkboxes. ConversationContextMenu visible.
- Manage: `onClick` on row → toggle selection. Checkboxes visible. No ConversationContextMenu. Clicking "Done" clears selection and returns to browse.
- Floating action bar at bottom (existing) shows when selections > 0 in manage mode
- Keyboard shortcut: `useEffect` with `keydown` listener for 'm' key — toggle mode. Guard: use a `ref` on the sidebar list container and check that (a) focus is within that container (`ref.current?.contains(document.activeElement)`) AND (b) the focused element is NOT an interactive control (`INPUT`, `TEXTAREA`, `SELECT`, `BUTTON`, or `[contenteditable]`). This scopes the shortcut to the list region only and avoids conflicts with any interactive element in the sidebar.

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Browse mode: rows clickable for navigation, no checkboxes
- [ ] Manage mode: checkboxes visible, row click toggles selection
- [ ] Toggle button switches modes cleanly
- [ ] 'm' key toggles mode (when not typing in input/textarea)

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

---

### Task 3: Wire Batch Delete

**Objective:** Replace the looped `onDelete(id)` calls with a single `api.batchDeleteConversations()` call.

**Dependencies:** Task 2

**Files:**

- Modify: `chatplatform/web/src/components/GroupedConversationList.tsx` (delete confirmation handler)
- Modify: `chatplatform/web/src/pages/ChatPage.tsx` (pass batchDelete function or use API directly)
- Test: `chatplatform/web/src/components/GroupedConversationList.test.tsx`

**Key Decisions / Notes:**

- Currently `GroupedConversationList.tsx:476-479` loops: `for (const id of selectedIds) { await onDelete(id); }` — replace with single batch call
- Option A: Add `onBatchDelete: (ids: string[]) => Promise<void>` prop — ChatPage passes `api.batchDeleteConversations`
- Option B: Import and call `api.batchDeleteConversations` directly in the component
- Prefer Option A (keeps component testable without API mocking)
- Backend endpoint verified: `DELETE /conversations/batch` at `internal/chat/routes.go:18` → `HandleBatchDelete` at `handler.go:451` with per-ID ReBAC auth
- Same fix for "Delete untitled" at lines 504-507
- After batch delete: clear selection, switch back to browse mode, refresh conversation list
- Handle partial failures: if `failed` array in response is non-empty, show alert

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Bulk delete sends single batch API request (not looped single deletes)
- [ ] "Delete untitled" also uses batch delete
- [ ] Partial failures surfaced to user
- [ ] After delete: selection cleared, mode returns to browse

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

---

### Task 4: Enhance Row Rendering with Metadata

**Objective:** Add snippet, workspace badge, and state indicators to conversation rows.

**Dependencies:** Task 1 (needs preview data)

**Files:**

- Modify: `chatplatform/web/src/components/GroupedConversationList.tsx` (row rendering)
- Test: `chatplatform/web/src/components/GroupedConversationList.test.tsx`

**Key Decisions / Notes:**

- Row structure (3 lines):
  - Line 1: **Title** (bold, truncated). Untitled shown in italic with 0.7 opacity (existing).
  - Line 2: **Snippet** — `conv.preview` truncated to ~60 chars. If no preview, show "No messages yet". For untitled conversations, snippet does the real identification work.
  - Line 3: **Timestamp** (existing relative time, with absolute on hover via `title` attribute) + **Workspace badge** (PatternFly `Label` with workspace name, only for non-Personal)
- Message count: show in manage mode only, or on hover
- State indicators (shared, attachments, tools) deferred — backend doesn't include these in conversation list response yet
- Keep rows compact — max ~3 lines. Don't turn into cards.
- Untitled chat styling: italic title + snippet takes visual priority

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Rows show snippet below title
- [ ] Untitled conversations use snippet as primary identifier
- [ ] Timestamp has absolute date tooltip on hover
- [ ] Workspace badge shown for non-Personal conversations
- [ ] Rows remain compact (not card-like)
- [ ] No state indicators promised that the API cannot deliver (shared/attachments deferred)

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

---

### Task 5: Tests

**Objective:** Update and add tests for new browse/manage behavior and batch delete.

**Dependencies:** Tasks 2, 3, 4

**Files:**

- Modify: `chatplatform/web/src/components/GroupedConversationList.test.tsx`
- Modify: `chatplatform/web/src/pages/ChatPage.test.tsx` (if affected)

**Key Decisions / Notes:**

- Test browse mode: rows clickable, no checkboxes
- Test manage mode: checkboxes visible, row click selects
- Test toggle: switching preserves list, changes row behavior
- Test batch delete: verify single batch API call (not loop)
- Test row metadata: snippet visible, workspace badge for non-Personal
- Test untitled conversation rendering: snippet visible and takes visual priority, title italic with reduced opacity
- Test keyboard shortcut: 'm' toggles mode, but NOT when input/textarea is focused
- Full suite regression check

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Browse/manage mode behavior tested
- [ ] Batch delete call verified (single request)
- [ ] Full test suite green

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

## Open Questions

1. Should the preview subquery use the first user message or the latest user message? **Decision:** First user message — it identifies what the conversation is about. Latest message changes over time and creates moving targets.

### Deferred Ideas

- Move conversations between workspaces from manage mode
- Pagination/infinite scroll for large conversation lists
- Full-text search across message content
- Conversation archiving instead of delete
- Bulk rename for untitled conversations
- Row state indicators (shared, has attachments, tools used, has docs) — requires backend enrichment of conversation list payload
