# Message Management Implementation Plan

Created: 2026-04-18
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

## Summary

**Goal:** Add message-level operations: soft-delete (single + multi-select), insert without AI response (ALT+Enter with role selector), context usage indicator with color thresholds, and collapsible long messages.

**Architecture:** DB migration adds `deleted_at` to messages. Backend gets delete, insert-only, and usage endpoints. Frontend adds hover delete button, multi-select mode, ALT+Enter handler with role selector, context bar, and "Show more" toggle for long messages.

**Tech Stack:** Go (pgx), React + PatternFly 6 (Progress, Checkbox, ToggleGroup), DB migration.

## Scope

### In Scope

- US-2.7: Delete single message (hover × button, soft-delete)
- US-2.8: Multi-select and delete messages (checkbox mode)
- US-2.9: Context usage indicator (tokens used / limit)
- US-2.10: Color thresholds (green < 80%, yellow 80-95%, red > 95%)
- US-2.11: Collapse long messages ("Show more" toggle for messages > 8 lines)
- US-2.12: Soft-delete with admin audit visibility
- US-2.13: Insert message with ALT+Enter (no AI response)
- US-2.14: Role selector for insert mode (User/Assistant/System)
- Backend: DELETE /messages/{id}, POST /messages (insert-only), GET /conversations/{id}/usage
- Migration: ADD deleted_at TIMESTAMPTZ to messages table

### Out of Scope

- Conversation forking from specific message (already in sidebar plan backend, UI deferred)
- Message editing (modify content after creation)
- Message reactions/emoji
- Thinking block parsing (model-specific, deferred)

## Approach

**Chosen:** Server-side token calculation with client-side UI

**Why:** Accurate token counts from the server (sum of token_count column + estimation for messages without counts). Context indicator fetches usage on conversation load and after each message send. Simple "Show more" toggle for long messages using CSS line-clamp.

**Alternatives considered:**
- *Client-side token estimation only* — simpler but inaccurate, especially for non-Latin text. Rejected: enterprise users need accurate context awareness.
- *Thinking block parsing* — requires model-specific detection (Claude reasoning tags, etc.). Rejected: too model-dependent, "Show more" for long messages achieves the UX intent generically.

## Context for Implementer

- **Message model:** `pkg/models/message.go` — has `TokenCount *int`, no `DeletedAt`
- **Message store:** `internal/chat/message_store.go` — Create + ListByConversation only
- **Message handler:** `internal/chat/message_handler.go` — HandleSendMessage (streaming), HandleListMessages
- **Message routes:** `internal/chat/routes.go` — POST/GET on /conversations/{id}/messages
- **Frontend MessageList:** `web/src/components/MessageList.tsx` — simple render, no hover effects
- **Frontend ChatInput:** `web/src/components/ChatInput.tsx` — Enter=send+AI, Shift+Enter=newline
- **Frontend API client:** `web/src/api/client.ts` — sendMessage, listMessages
- **Context limit:** `internal/chat/context.go` — CheckContextLimit + GetModelLimit already exist
- **Audit logging:** `internal/audit/middleware.go` — LogEvent pattern used throughout

## Runtime Environment

- Go API: port 8080, `./chatplatform-server`
- PostgreSQL: berstuk.lan:5432
- Test model: gemini-2.5-flash-lite

## Assumptions

- `messages` table can have `deleted_at` column added without breaking existing queries — Tasks 1, 2, 3 depend on this
- `token_count` is populated on assistant messages (from any-llm-go usage) — Task 4 depends on this
- User messages don't have `token_count` set — server estimates ~4 chars/token for those — Task 4 depends on this
- ALT+Enter is not intercepted by the browser on macOS/Linux — Task 5 depends on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| ALT+Enter intercepted by OS/browser | Medium | Low | Also support a "Insert only" toggle button as alternative |
| Token estimation inaccurate for CJK text | Low | Low | Server counts are from actual API usage; estimation only for user messages without counts |
| Multi-select mode confusing | Low | Low | Clear visual mode toggle, "Cancel" to exit |

## Goal Verification

### Truths

1. Hovering over a message shows a × delete button
2. Clicking × soft-deletes the message (sets deleted_at, disappears from view)
3. Admin can see deleted messages in audit log
4. Multi-select checkbox mode allows bulk deletion
5. ALT+Enter saves a message without triggering AI response
6. Role selector (User/Assistant/System) appears in insert-only mode
7. Context usage bar shows tokens used / limit with correct color
8. Long messages collapse with "Show more" toggle

### Artifacts

1. `internal/platform/db/migrations/000014_add_message_deleted_at.up.sql`
2. `internal/chat/message_store.go` — SoftDelete, ListExcludingDeleted, GetUsage
3. `web/src/components/MessageList.tsx` — hover delete, multi-select, collapse
4. `web/src/components/ContextIndicator.tsx` — token usage bar
5. `web/src/components/ChatInput.tsx` — ALT+Enter + role selector

## E2E Test Scenarios

### TS-001: Delete Single Message
**Priority:** Critical
**Preconditions:** Conversation with at least 2 messages
**Mapped Tasks:** Task 1, Task 2, Task 3

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Hover over a user message | × button appears |
| 2 | Click × | Message disappears from view |
| 3 | Reload page | Deleted message still hidden |

### TS-002: Insert Without AI Response
**Priority:** Critical
**Preconditions:** Active conversation
**Mapped Tasks:** Task 5

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Type a message | Normal input |
| 2 | Press ALT+Enter | Message appears in conversation, no AI response triggered |
| 3 | Change role selector to "System" | Selector shows System selected |
| 4 | Press ALT+Enter | System message appears with system role label |

### TS-003: Context Usage Indicator
**Priority:** High
**Preconditions:** Conversation with messages, model with context limit configured
**Mapped Tasks:** Task 4

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Open conversation | Context bar shows "N / M tokens" in green |
| 2 | Send several messages | Bar updates, color changes if approaching limit |

### TS-004: Collapsible Long Messages
**Priority:** Medium
**Preconditions:** Conversation with a long AI response (>8 lines)
**Mapped Tasks:** Task 6

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | View long message | Only first 8 lines visible, "Show more" link below |
| 2 | Click "Show more" | Full message revealed, link changes to "Show less" |

## Progress Tracking

- [x] Task 1: Migration — add deleted_at to messages
- [x] Task 2: Backend — soft-delete + filtered list + usage endpoint
- [x] Task 3: Backend — insert-only endpoint (no AI trigger)
- [x] Task 4: Frontend — context usage indicator
- [x] Task 5: Frontend — ALT+Enter insert with role selector
- [x] Task 6: Frontend — message delete + multi-select + collapse

**Total Tasks:** 6 | **Completed:** 6 | **Remaining:** 0

## Implementation Tasks

### Task 1: Migration — Add deleted_at to Messages

**Objective:** Add `deleted_at TIMESTAMPTZ` column to messages table.

**Dependencies:** None

**Files:**

- Create: `internal/platform/db/migrations/000014_add_message_deleted_at.up.sql`
- Create: `internal/platform/db/migrations/000014_add_message_deleted_at.down.sql`
- Modify: `pkg/models/message.go` — add DeletedAt field

**Key Decisions / Notes:**

- `ALTER TABLE messages ADD COLUMN deleted_at TIMESTAMPTZ;` (nullable, NULL = not deleted)
- Down: `ALTER TABLE messages DROP COLUMN deleted_at;`
- Index: `CREATE INDEX idx_messages_deleted_at ON messages (deleted_at) WHERE deleted_at IS NOT NULL;` for admin queries
- Model: `DeletedAt *time.Time \`json:"deleted_at,omitempty" db:"deleted_at"\``

**Definition of Done:**

- [ ] Migration creates and drops cleanly
- [ ] Message model has DeletedAt field
- [ ] `go test ./internal/platform/db/...` passes

---

### Task 2: Backend — Soft-Delete, Filtered List, Usage Endpoint

**Objective:** Add soft-delete endpoint, filter deleted messages from list, and add conversation usage endpoint.

**Dependencies:** Task 1

**Files:**

- Modify: `internal/chat/message_store.go` — add SoftDelete, update ListByConversation to filter, add GetConversationUsage
- Modify: `internal/chat/message_handler.go` — add HandleDeleteMessage, HandleGetUsage
- Modify: `internal/chat/routes.go` — register new routes

**Key Decisions / Notes:**

- `DELETE /conversations/{id}/messages/{messageId}` → sets `deleted_at = NOW()`, returns 204
- ListByConversation: add `AND deleted_at IS NULL` to WHERE clause
- `GET /conversations/{id}/usage` → returns `{used_tokens, limit, model}`. Sums `token_count` from all messages where `token_count IS NOT NULL` (matches CheckContextLimit behavior in context.go). No estimation fallback — usage may undercount if token_count is missing, but this matches existing context validation. Looks up model limit via GetModelLimit.
- ReBAC check: need `edit` permission to delete, `view` permission for usage
- Audit: `message.delete` event logged

**Definition of Done:**

- [ ] DELETE /conversations/{id}/messages/{msgId} soft-deletes message
- [ ] Deleted messages excluded from list
- [ ] GET /conversations/{id}/usage returns correct token sum and limit
- [ ] Audit event logged on delete
- [ ] DELETE returns 403 when user lacks edit permission
- [ ] GET usage returns 403 when user lacks view permission
- [ ] `go test ./internal/chat/...` passes

---

### Task 3: Backend — Insert-Only Endpoint

**Objective:** Add endpoint to save a message without triggering AI response.

**Dependencies:** Task 1

**Files:**

- Modify: `internal/chat/message_handler.go` — add HandleInsertMessage
- Modify: `internal/chat/routes.go` — register route

**Key Decisions / Notes:**

- `POST /conversations/{id}/messages/insert` with `{"content": "...", "role": "user|assistant|system"}`
- Does NOT call the AI provider — just saves the message to DB
- Validates role is one of: user, assistant, system
- Returns the saved message with 201
- ReBAC check: `edit` permission required
- Audit: `message.insert` event logged with role and conversation_id

**Definition of Done:**

- [ ] POST /conversations/{id}/messages/insert saves message with specified role
- [ ] No AI response triggered
- [ ] Invalid role returns 400
- [ ] POST insert returns 403 when user lacks edit permission
- [ ] Audit event logged on insert
- [ ] `go test ./internal/chat/...` passes

---

### Task 4: Frontend — Context Usage Indicator

**Objective:** Show token usage bar below model picker with color thresholds.

**Dependencies:** Task 2

**Files:**

- Create: `web/src/components/ContextIndicator.tsx`
- Modify: `web/src/api/client.ts` — add getConversationUsage method
- Modify: `web/src/pages/ChatPage.tsx` — render ContextIndicator

**Key Decisions / Notes:**

- PatternFly `Progress` component for the bar
- Color: green (< 80%), yellow (80-95%), red (> 95%)
- Format: `████████░░ 12,847 / 32,768 tokens`
- Fetch usage on conversation load and after each message send/delete
- Export a `refreshUsage()` function that Task 6 can call after delete operations
- Show below the model picker in the conversation header area

**Definition of Done:**

- [ ] Context bar visible when viewing a conversation
- [ ] Shows correct token count and limit
- [ ] Color changes at 80% and 95% thresholds
- [ ] Updates after sending/deleting messages
- [ ] `npm run build` succeeds

---

### Task 5: Frontend — ALT+Enter Insert with Role Selector

**Objective:** ALT+Enter saves message without AI, with role selector for insert mode.

**Dependencies:** Task 3

**Files:**

- Modify: `web/src/components/ChatInput.tsx` — add ALT+Enter handler, role selector toggle
- Modify: `web/src/api/client.ts` — add insertMessage method

**Key Decisions / Notes:**

- ALT+Enter: calls `api.insertMessage(convId, content, role)` instead of `api.sendMessage`
- Role selector: PatternFly `ToggleGroup` with User/Assistant/System options, visible when insert mode
- Toggle button next to send: "Insert only" mode toggle (alternative to ALT+Enter)
- Placeholder text changes: "Type a message... (Enter to send, ALT+Enter to insert without AI)"
- After insert: clear input, refresh messages, but no streaming

**Definition of Done:**

- [ ] ALT+Enter saves message without triggering AI
- [ ] Role selector appears with User/Assistant/System options
- [ ] "Insert only" toggle button available as alternative
- [ ] Inserted messages appear with correct role label
- [ ] Insert-only toggle button triggers same behavior as ALT+Enter
- [ ] `npm run build` succeeds

---

### Task 6: Frontend — Message Delete, Multi-Select, Collapse

**Objective:** Add hover delete button, multi-select mode for bulk delete, and "Show more" for long messages.

**Dependencies:** Task 2, Task 4

**Files:**

- Modify: `web/src/components/MessageList.tsx` — hover delete, multi-select checkboxes, collapse
- Modify: `web/src/api/client.ts` — add deleteMessage method

**Key Decisions / Notes:**

- **Hover delete:** × button appears on hover (CSS `:hover`), positioned top-right of message. Calls `api.deleteMessage(convId, msgId)`. After successful delete, call `refreshUsage()` from Task 4 to update context indicator.
- **Multi-select:** Toggle button "Select" in message area header. When active, checkboxes appear on each message. "Delete selected" button appears. Calls delete for each selected message.
- **Collapse:** Messages > 8 rendered lines get CSS `max-height` + overflow hidden. "Show more" link toggles to full height. Per-message state tracked in component.
- **Role labels:** Show "System" label for system messages (currently only shows You/AI)

**Definition of Done:**

- [ ] × appears on message hover, deletes on click
- [ ] Multi-select mode with checkboxes and "Delete selected"
- [ ] Long messages collapsed with "Show more"/"Show less"
- [ ] Deleted messages disappear without full page reload
- [ ] System messages show "System" label
- [ ] `npm run build` succeeds

## Deferred Ideas

- Message editing (modify content after creation)
- Thinking block parsing (model-specific detection for Claude reasoning)
- Message reactions/emoji
- Export conversation as markdown
