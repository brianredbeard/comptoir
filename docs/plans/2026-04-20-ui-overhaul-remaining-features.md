# UI Overhaul — Remaining Gaps Implementation Plan

Created: 2026-04-20
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

## Summary

**Goal:** Close the 5 remaining gaps across spec sections 8, 9, and 10 to bring the UI overhaul to 100% completion. Sections 6, 11, 12, 13 were discovered to be fully implemented — spec status table updated to reflect reality.

**Architecture:** All gaps follow existing patterns — extending current components and handlers. No new packages, tables, or architectural decisions needed.

**Tech Stack:** Go backend (chi router, pgx), React frontend (PatternFly 6, TypeScript, Vitest)

## Scope

### In Scope

1. **Cost-per-token fields** in ConfigureModelsStep (US-6.9)
2. **Admin budget management UI** for setting monthly budgets per user (US-6.12)
3. **SSE warning event handler** in frontend for budget warnings (US-6.12 + Section 9)
4. **Per-message sharing** in ShareModal (US-2.21)
5. **Copy entire thread** to clipboard with role labels (US-2.24)

### Out of Scope

- Sections 6, 11, 12, 13 — already fully implemented
- Time-series trend charts in UsageDashboard (out of MVP scope)
- Share link expiry management UI (links have expiry, no admin UI to configure)
- Per-user budget time-series history (budget.go handles current period only)

## Approach

**Chosen:** Feature-by-feature sequential — implement each gap independently, test, verify
**Why:** Each feature is small (1-2 files), independent, and follows existing patterns. No cross-cutting dependencies.
**Alternatives considered:** Backend-first-then-frontend was rejected because end-to-end verification is more valuable with small features than layer separation.

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:**
  - Admin handlers: `internal/usage/handler.go` — query parsing, JSON responses, route registration
  - SSE events: `internal/chat/stream.go` for backend `WriteWarning`, `web/src/api/sse.ts` for frontend parsing
  - PatternFly forms: `web/src/components/admin/ConfigureModelsStep.tsx` — NumberInput, TextInput, table layout
  - Share flow: `web/src/components/ShareModal.tsx` — modal with form, API call, result display
  - Clipboard: `web/src/components/MessageList.tsx:192-213` — MIME-aware copy with ClipboardItem

- **Conventions:**
  - Backend routes registered in handler `RegisterRoutes` method
  - Frontend API methods in `web/src/api/client.ts` or domain-specific files like `web/src/api/usage.ts`
  - Tests: Go uses `_test.go` with table-driven tests, TypeScript uses `.test.tsx` with Vitest + React Testing Library

- **Key files:**
  - `internal/usage/handler.go` — usage query handlers, budget admin will go here
  - `internal/chat/message_handler.go:209-215,704-710` — budget check + SSE warning emission
  - `web/src/api/sse.ts` — SSE event parser (currently handles `token`, `done`, `error` — missing `warning`)
  - `web/src/hooks/useChat.ts` — calls streamMessage/regenerateMessage, receives SSE events
  - `web/src/components/admin/ConfigureModelsStep.tsx` — model configuration table (needs cost columns)
  - `web/src/components/ShareModal.tsx` — conversation sharing (needs message-level option)
  - `web/src/components/MessageList.tsx` — message display (needs copy-thread button)

- **Gotchas:**
  - Backend `WriteWarning` sends event type `warning` but frontend SSE only switches on `token|done|error`
  - `ModelRow` interface in ConfigureModelsStep must be extended — it's used in ProviderWizard.tsx too
  - ShareModal creates links via `api.shareConversation(id, visibility, messageId?)` — the `messageId` param already exists in the API method
  - PatternFly NumberInput needs `min`/`max` props to avoid invalid values

- **Domain context:**
  - Cost rates are USD per token (e.g., 0.00000015 for GPT-4o input) — use DECIMAL(12,8) precision
  - Budget periods reset on a configurable day of month (default: 1st), calculated in `budget.go:CalculateBudgetPeriod`
  - Share tokens are UUIDs served at `/public/conversations/{token}` — no auth required for public links

## Runtime Environment

- **Start command:** `cd web && npm run dev` (Vite dev server on port 5173, proxies to Go API on port 8080)
- **Backend:** `go run ./cmd/chatplatform` from chatplatform root
- **Health check:** `GET /healthz`

## Assumptions

- `cost_per_input_token` and `cost_per_output_token` columns exist in `provider_models` table — supported by migration 000013 schema. Tasks 1 depend on this.
- Backend `HandleRegisterProvider` already saves per-model fields to `provider_models` — supported by `internal/admin/provider_handler.go`. Task 1 depends on this.
- `api.shareConversation()` already accepts optional `messageId` parameter — supported by `web/src/api/client.ts:136-140`. Task 4 depends on this.
- Backend share handler already supports `message_id` in request body — supported by `internal/sharing/handler.go`. Task 4 depends on this.
- Backend emits budget warning as SSE `warning` event type with JSON `{message: string}` — supported by `message_handler.go:307-308`. Frontend SSE parser (`web/src/api/sse.ts`) does NOT currently handle `warning` events — Task 3 adds this capability.

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| ModelRow interface change breaks ProviderWizard | Medium | Medium | Check all callers of ConfigureModelsStep before modifying ModelRow; add optional fields with defaults |
| Cost rate precision (DECIMAL(12,8)) insufficient for some models | Low | Low | Current schema already uses DECIMAL(12,8) — sufficient for sub-cent precision |
| Budget admin endpoint needs authorization check | Low | High | Follow existing pattern: admin middleware applied to all `/admin/*` routes already |

## Goal Verification

### Truths

1. Admin can set cost-per-input and cost-per-output token rates when configuring models in the provider wizard
2. Admin can view and set monthly budget limits per user in the admin panel
3. When a user reaches 80% of their budget, a yellow warning banner appears after sending a message
4. When a user shares a conversation, they can optionally share a deep link to a specific message
5. A user can copy an entire conversation thread to clipboard with role labels and Markdown formatting

### Artifacts

1. `web/src/components/admin/ConfigureModelsStep.tsx` — cost columns in model table
2. `web/src/pages/AdminPage.tsx` + new budget management section — user budget list and edit
3. `web/src/api/sse.ts` + `web/src/hooks/useChat.ts` — warning event handler + alert display
4. `web/src/components/ShareModal.tsx` — message-level share option
5. `web/src/components/MessageList.tsx` — copy-thread button

## E2E Test Scenarios

### TS-001: Cost Rate Configuration
**Priority:** High
**Preconditions:** Logged in as admin, at least one provider with models configured
**Mapped Tasks:** Task 1

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to Admin → Providers → Edit provider | Provider wizard opens |
| 2 | Advance to Configure Models step | Model table displayed with cost columns |
| 3 | Enter 0.00000150 in input cost, 0.00000600 in output cost for a model | Values accepted, displayed correctly |
| 4 | Save the provider configuration | Provider saved, rates persisted |

### TS-002: Copy Thread to Clipboard
**Priority:** High
**Preconditions:** Logged in, conversation with at least 3 messages (user, assistant, user)
**Mapped Tasks:** Task 5

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to active conversation with messages | Messages visible |
| 2 | Click "Copy thread" button | Success toast "Thread copied to clipboard" |
| 3 | Paste into text editor | Thread appears with role labels (You:, AI:, System:) and Markdown formatting |

### TS-003: Per-Message Sharing
**Priority:** Medium
**Preconditions:** Logged in, conversation with multiple messages
**Mapped Tasks:** Task 4

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Open conversation context menu → Share | Share modal opens |
| 2 | Toggle "Share specific message" → select a message from list | Message selected, UI shows preview |
| 3 | Click "Create Link" | Link created with message anchor |
| 4 | Open link in incognito/new browser | Shared view scrolls to and highlights the specific message |

## Progress Tracking

- [x] Task 1: Cost-per-token fields in ConfigureModelsStep
- [x] Task 2: Admin budget management UI
- [x] Task 3: SSE warning event handler
- [x] Task 4: Per-message sharing in ShareModal
- [x] Task 5: Copy entire thread to clipboard

**Total Tasks:** 5 | **Completed:** 5 | **Remaining:** 0

## Implementation Tasks

### Task 1: Cost-Per-Token Fields in ConfigureModelsStep

**Objective:** Add cost_per_input_token and cost_per_output_token columns to the model configuration table so admins can set cost rates when configuring models (US-6.9).

**Dependencies:** None

**Mapped Scenarios:** TS-001

**Files:**

- Modify: `web/src/components/admin/ConfigureModelsStep.tsx`
- Modify: `web/src/components/admin/ProviderWizard.tsx` (if ModelRow is used there)
- Test: `web/src/components/admin/ConfigureModelsStep.test.tsx`

**Key Decisions / Notes:**

- Extend `ModelRow` interface with optional `costPerInputToken?: number` and `costPerOutputToken?: number`
- Add two `TextInput type="number"` columns to the model table after "Max Context"
- Use `step="0.00000001"` and `placeholder="0.00000000"` for precision
- Backend already has `cost_per_input_token` and `cost_per_output_token` in `provider_models` table (migration 000013)
- Check `ProviderWizard.tsx` to ensure ModelRow extension doesn't break the wizard's data flow to backend

**Definition of Done:**

- [ ] ConfigureModelsStep table shows Input Cost and Output Cost columns
- [ ] Cost values are included when saving provider models
- [ ] All tests pass
- [ ] No diagnostics errors (`tsc --noEmit`)

**Verify:**

- `cd web && npx tsc --noEmit && npm test -- --reporter=dot`

---

### Task 2: Admin Budget Management UI

**Objective:** Add an admin interface for viewing and setting monthly budgets per user (US-6.12). Admin should be able to see all users, their current budget, current spend, and set/clear budgets.

**Dependencies:** None

**Mapped Scenarios:** None (admin-only, not user-facing E2E)

**Files:**

- Create: `web/src/components/admin/BudgetManager.tsx`
- Modify: `web/src/pages/AdminPage.tsx` (add new tab)
- Create: `internal/usage/budget_handler.go` (admin endpoints for listing/setting budgets)
- Create: `internal/usage/budget_handler_test.go`
- Test: `web/src/components/admin/BudgetManager.test.tsx`

**Key Decisions / Notes:**

- New admin endpoints: `GET /admin/budgets` (list users with budgets), `PUT /admin/budgets/{userId}` (set budget)
- Follow existing admin tab pattern in `AdminPage.tsx` (Providers, Models, Usage & Costs, Moderation)
- Add as Tab 5: "Budgets" after Moderation tab
- Table columns: User Email, Monthly Budget (USD), Current Spend, % Used, Status (OK/Warning/Exceeded), Actions (Edit/Clear)
- Edit inline via PatternFly `TextInput` with save/cancel — follow ConfigureModelsStep pattern
- Backend reads `monthly_budget_usd` and `budget_reset_day` from users table, calls `GetMonthlySpend` for current spend
- Route registration in `usage/handler.go:RegisterRoutes` alongside existing admin usage routes

**Definition of Done:**

- [ ] Admin page shows "Budgets" tab with user list
- [ ] Admin can set/clear monthly budget for any user
- [ ] Current spend and percentage shown for each user
- [ ] Non-admin users receive 403 when attempting to access `/admin/budgets` endpoints
- [ ] All tests pass
- [ ] No diagnostics errors

**Verify:**

- `cd web && npx tsc --noEmit && npm test -- --reporter=dot`
- `cd .. && go test ./internal/usage/... -count=1`
- Verify auth: non-admin request to `GET /admin/budgets` returns 403

---

### Task 3: SSE Warning Event Handler

**Objective:** Frontend SSE parser should handle `warning` events sent by the backend during streaming responses, displaying a yellow alert banner to the user when approaching budget limits (US-6.12, Section 9).

**Dependencies:** None

**Mapped Scenarios:** None (requires budget setup + actual token consumption to trigger naturally)

**Files:**

- Modify: `web/src/api/sse.ts` (add `onWarning` handler to `SSEEventHandler`)
- Modify: `web/src/hooks/useChat.ts` (pass `onWarning` to SSE handlers, display via `useAlerts`)
- Test: `web/src/api/sse.test.ts` (if exists, or create)
- Test: `web/src/hooks/useChat.test.tsx` (if exists, or update)

**Key Decisions / Notes:**

- Backend sends `event: warning\ndata: {"message":"Monthly budget 80% used ($4.00 of $5.00)"}\n\n`
- Add `onWarning?: (event: { message: string }) => void` to `SSEEventHandler` (optional to avoid breaking existing callers)
- In both `streamMessage` and `regenerateMessage`, add `case 'warning':` to the switch statement
- In `useChat.ts`, implement `onWarning` by calling `addAlert('warning', event.message)` — this uses the existing `AlertProvider` toast system
- The warning appears as a yellow PatternFly alert that auto-dismisses, exactly like existing alerts
- No new infrastructure needed — just wiring the existing backend output to the existing frontend toast system

**Definition of Done:**

- [ ] SSE parser handles `warning` event type
- [ ] Budget warnings appear as yellow toast alerts during streaming
- [ ] Unit test mocks SSE warning event and verifies `addAlert` called with `warning` severity
- [ ] Existing `token`, `done`, `error` handlers unaffected
- [ ] All tests pass
- [ ] No diagnostics errors

**Verify:**

- `cd web && npx tsc --noEmit && npm test -- --reporter=dot`

---

### Task 4: Per-Message Sharing in ShareModal

**Objective:** Allow users to share a deep link to a specific message within a conversation, not just the whole thread (US-2.21). SharedConversationView already exists and works for full-thread sharing — this task adds scroll-to-message and highlight functionality.

**Dependencies:** None

**Mapped Scenarios:** TS-003

**Files:**

- Modify: `web/src/components/ShareModal.tsx` (add message selection)
- Modify: `web/src/components/ConversationContextMenu.tsx` (pass messages to ShareModal for selection)
- Modify: `web/src/components/SharedConversationView.tsx` (scroll to and highlight target message)
- Test: `web/src/components/ShareModal.test.tsx`

**Key Decisions / Notes:**

- `api.shareConversation()` already accepts `messageId?` parameter — `web/src/api/client.ts:136`
- Add a `Switch` toggle "Share specific message" — when enabled, show a `Select` dropdown of message previews (first 50 chars of each message)
- When `messageId` provided, the share link includes a hash anchor: `/shared/{token}#msg-{messageId}`
- `SharedConversationView` should parse the hash, scroll to the target message, and highlight it with a subtle background color
- ShareModal needs messages list as a new prop — ConversationContextMenu will pass it by fetching via `api.listMessages()`
- Keep the modal simple — PatternFly Switch + Select, no complex UI

**Definition of Done:**

- [ ] ShareModal shows "Share specific message" toggle
- [ ] When toggled, message list appears for selection
- [ ] Generated link includes message anchor
- [ ] SharedConversationView scrolls to and highlights target message
- [ ] All tests pass
- [ ] No diagnostics errors

**Verify:**

- `cd web && npx tsc --noEmit && npm test -- --reporter=dot`

---

### Task 5: Copy Entire Thread to Clipboard

**Objective:** Allow users to copy an entire conversation thread to clipboard with role labels and Markdown formatting (US-2.24).

**Dependencies:** None

**Mapped Scenarios:** TS-002

**Files:**

- Modify: `web/src/components/MessageList.tsx` (add "Copy thread" button)
- Test: Update `web/src/components/MessageList.test.tsx`

**Key Decisions / Notes:**

- Add a "Copy thread" button next to the existing "Select" button in the top-right actions bar (`MessageList.tsx:88-96`)
- Format: each message prefixed with role label, separated by blank lines:
  ```
  **You:**
  <message content>

  **AI:** (model-name)
  <message content>

  **System:**
  <message content>
  ```
- Use MIME-aware clipboard copy (same pattern as single message copy at line 194-206):
  - `text/html`: `<div>` with styled role labels and content
  - `text/plain`: Markdown-formatted with `**Role:**` prefix
- Button: PatternFly `Button variant="link"` with `CopyIcon` and text "Copy thread"
- Use `addAlert('success', 'Thread copied to clipboard')` for confirmation
- Import `CopyIcon` already present in MessageList

**Definition of Done:**

- [ ] "Copy thread" button visible in message list header
- [ ] Clicking copies entire thread with role labels in both HTML and plain text formats
- [ ] Toast confirms successful copy
- [ ] All tests pass
- [ ] No diagnostics errors

**Verify:**

- `cd web && npx tsc --noEmit && npm test -- --reporter=dot`

## Open Questions

None — all gaps are well-defined with clear implementation paths following existing patterns.

### Deferred Ideas

- Time-series usage trend charts (daily/weekly/monthly line charts in UsageDashboard)
- Admin-configurable share link expiry periods
- Budget rollover between months
- Batch cost rate import via CSV for large model catalogs
