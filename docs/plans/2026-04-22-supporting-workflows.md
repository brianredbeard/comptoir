# Supporting Workflows Implementation Plan

Created: 2026-04-22
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

## Summary

**Goal:** Rework Documents, Prompts, and Tokens pages from control-first layouts into workflow-oriented designs that guide users through their actual jobs.

**Architecture:** Three independent page rewrites within the existing `chatplatform/web` React + PatternFly frontend. No backend changes required — all APIs already exist. Prompts page gets a major layout change from table-first to list+detail panel. Documents page restructures into guided sections. Tokens page gets UX improvements (scope descriptions, revoke confirmation).

**Tech Stack:** React, PatternFly 6, TypeScript, Vitest, MSW

## Scope

### In Scope

- Documents page: guided sections layout (workspace → upload → readiness → usage)
- Prompts page: list+detail inline editor with test preview panel
- Tokens page: inline scope descriptions, revoke confirmation modal
- Unit tests for all new components and behaviors
- Existing test suite stays green

### Out of Scope

- Backend API changes (no new endpoints)
- LLM-powered prompt testing ("Run prompt" / "Try with model") — future phase with backend support
- Workspace-scoped prompt visibility in chat — the backend `List()` with no workspace filter returns only `workspace_id IS NULL` (global) prompts. ChatPage calls `promptsApi.list()` without a workspace filter, so workspace-scoped prompts won't appear in the chat prompt selector. Phase 3 creates/manages workspace-scoped prompts on the Prompts page, but making them visible in chat requires backend changes (e.g., a `UNION` query or passing the conversation's workspace ID). This is deferred to a follow-on task.
- Admin page restructuring (Phase 4)
- Mobile/responsive breakpoints beyond what PatternFly provides

## Approach

**Chosen:** Independent page rewrites — each page is self-contained with its own components

**Why:** The three pages share no state or components (except Layout, WorkspaceSwitcher). Independent rewrites minimize blast radius and allow task-level testing.

**Alternatives considered:**
- Shared workflow component abstraction — rejected; the three pages have different structures (sections vs list+detail vs table) so a shared abstraction would be premature
- Backend-driven prompt preview — rejected; adds scope, cost, and side effects for what should be a safe authoring step

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:**
  - `WorkspaceSwitcher` (`chatplatform/web/src/components/WorkspaceSwitcher.tsx`) — PatternFly Select + MenuToggle pattern used throughout
  - `VariableForm` (`chatplatform/web/src/components/VariableForm.tsx`) — existing `{{varName}}` template substitution logic (lines 47-52), reuse for test preview
  - `VariableEditor` (`chatplatform/web/src/components/VariableEditor.tsx`) — existing variable definition editor for prompt authoring
  - `ChatSetupBar` (`chatplatform/web/src/components/ChatSetupBar.tsx`) — shows how prompts are consumed in chat (line 72: filters by `is_enabled`)
- **Conventions:**
  - All pages wrap in `<Layout><PageSection>...</PageSection></Layout>`
  - API clients use `requestJson`/`requestVoid`/`requestForm` from `api/client.ts`
  - Tests use `renderWithAuth` + `mockUser` from `test/helpers.ts`
  - MSW handlers in `test/mocks/handlers.ts` for API mocking
  - PatternFly components for all UI (Table, Modal, Select, Label, Alert, Button, etc.)
- **Key files:**
  - `chatplatform/web/src/pages/DocumentsPage.tsx` (116 lines) — current documents page
  - `chatplatform/web/src/pages/PromptsPage.tsx` (257 lines) — current prompts page
  - `chatplatform/web/src/pages/TokensPage.tsx` (119 lines) — current tokens page
  - `chatplatform/web/src/api/documents.ts` — upload, list, delete
  - `chatplatform/web/src/api/prompts.ts` — CRUD, listCommands
  - `chatplatform/web/src/api/tokens.ts` — list, create, revoke
  - `chatplatform/web/src/hooks/useHealth.ts` — RAG availability check (`health.rag`)
  - `chatplatform/web/src/test/mocks/handlers.ts` — MSW handlers (already has documents, prompts, tokens mocks)
- **Gotchas:**
  - `VariableForm` uses `{{varName}}` regex replacement — only replaces variables defined in `template.variables`, leaves unknown `{{...}}` untouched
  - Documents API returns `documents: null` when empty (not `[]`) — the `?? []` fallback in the API client handles this
  - Health hook polls every 30s — RAG status can be `unknown`, `ok`, `unavailable`, or `error`
  - PromptsPage groups by `name` and shows latest version first — version ordering depends on API return order
  - Token `token` field is only present on create response — shown once, never retrievable again

## Assumptions

- PatternFly 6 `Drawer` component is available for the prompt test panel — supported by PF6 docs but never used in this codebase. Task 5 should verify the import works (`import { Drawer } from '@patternfly/react-core'`) before building on it. If Drawer is unavailable or problematic, fall back to a simple flexbox panel toggle. Tasks 4-5 depend on this.
- The existing `VariableForm` substitution logic (`{{varName}}` regex) is the correct template format — Task 5 depends on this.
- MSW mock handlers already return sufficient data shapes for testing — all tasks depend on this (verified in `handlers.ts`).
- Document status values (`queued`, `processing`, `ready`, `failed`, `unavailable`) are the complete set — Task 1 depends on this (verified in `DocumentsPage.tsx:9-17`).

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Prompts list+detail layout doesn't fit narrow viewports | Medium | Medium | Use PatternFly responsive utilities; list collapses to full-width on small screens |
| VariableForm substitution doesn't handle all edge cases | Low | Low | Reuse existing tested logic from VariableForm.tsx:47-52; add edge case tests |
| Prompts API return order doesn't guarantee version sorting | Medium | Medium | Sort versions client-side by `version` field descending |

## Goal Verification

### Truths

1. Documents page shows clear workspace → upload → readiness → usage sections
2. Documents page explains all status values and how ready docs are used in chat
3. Prompts page has a list+detail layout with inline editor
4. Prompts test panel shows rendered template output after variable substitution
5. Prompts enable action feels like "publishing" (not just a row toggle)
6. Tokens create modal shows inline scope descriptions
7. Tokens revoke requires confirmation with token name and impact statement
8. All existing tests pass after changes
9. TS-001 through TS-005 pass end-to-end

### Artifacts

- `chatplatform/web/src/pages/DocumentsPage.tsx` — rewritten with guided sections
- `chatplatform/web/src/pages/PromptsPage.tsx` — rewritten with list+detail layout
- `chatplatform/web/src/components/PromptDetailPanel.tsx` — new: detail/editor panel
- `chatplatform/web/src/components/PromptTestPanel.tsx` — new: template preview with variable inputs
- `chatplatform/web/src/pages/TokensPage.tsx` — enhanced with scope descriptions and revoke confirmation
- `chatplatform/web/src/pages/DocumentsPage.test.tsx` — expanded tests
- `chatplatform/web/src/pages/PromptsPage.test.tsx` — expanded tests
- `chatplatform/web/src/pages/TokensPage.test.tsx` — expanded tests

## E2E Test Scenarios

### TS-001: Documents guided workflow
**Priority:** Critical
**Preconditions:** Logged in, at least one workspace exists
**Mapped Tasks:** Task 1

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to Documents page | Page shows explainer text about what documents do |
| 2 | Verify workspace section is visible | Workspace switcher is in a labeled section |
| 3 | Select a workspace | Upload section becomes primary/active |
| 4 | Verify status legend is visible | All status values (Queued, Processing, Ready, Failed, Unavailable) are explained |
| 5 | Verify "How to use" note is visible | Text explains ready docs are auto-available and # focuses specific docs |

### TS-002: Prompts list+detail navigation
**Priority:** Critical
**Preconditions:** Logged in, at least one prompt exists
**Mapped Tasks:** Task 2, Task 3

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to Prompts page | Page shows list on left, detail panel on right |
| 2 | Click a prompt in the list | Detail panel shows name, template content, variables, version info |
| 3 | Click "Create" button | Detail panel switches to empty editor for new prompt |
| 4 | Fill in name and content | Slash command auto-generates from name |
| 5 | Click "Save Draft" | Prompt appears in list with draft/disabled indicator |

### TS-003: Prompts test preview
**Priority:** High
**Preconditions:** Logged in, prompt with variables exists
**Mapped Tasks:** Task 4, Task 5

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Select a prompt with variables | Detail panel shows template content |
| 2 | Click "Test" button | Test panel/drawer opens with variable inputs |
| 3 | Fill in sample variable values | Live preview updates showing rendered template |
| 4 | Leave a required variable empty | Warning appears for missing variable |
| 5 | Click copy button on rendered output | Rendered text copied to clipboard |

### TS-004: Prompts enable flow
**Priority:** High
**Preconditions:** Logged in, draft prompt exists
**Mapped Tasks:** Task 4

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Select a disabled/draft global prompt (no workspace) | Detail panel shows "Enable" action prominently |
| 2 | Click "Enable" | Prompt status changes to enabled; list reflects the change |
| 3 | Navigate to chat | Enabled global prompt appears in prompt selector |
| 4 | Return to Prompts, select a workspace-scoped prompt | Enable action is present but notes limited chat visibility |

### TS-005: Token revoke confirmation
**Priority:** High
**Preconditions:** Logged in, at least one token exists
**Mapped Tasks:** Task 6

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to Tokens page | Page shows token list |
| 2 | Click "Revoke" on a token | Confirmation modal appears with token name |
| 3 | Read modal text | Modal states "This token will stop working immediately" and notes it cannot be restored |
| 4 | Click "Revoke" in modal | Token is removed from list |

## Progress Tracking

- [x] Task 1: Rework Documents page with guided sections
- [x] Task 2: Prompts page list+detail layout (read-only)
- [x] Task 3: Prompts inline editor (create/edit/save)
- [x] Task 4: Prompts enable flow and version history
- [x] Task 5: Prompts test preview panel
- [x] Task 6: Tokens page scope descriptions and revoke confirmation
- [x] Task 7: Test coverage for all three pages

**Total Tasks:** 7 | **Completed:** 7 | **Remaining:** 0

## Implementation Tasks

### Task 1: Rework Documents page with guided sections

**Objective:** Replace the flat control-first Documents page with a guided sections layout: explainer → workspace → upload → readiness table → usage note.

**Dependencies:** None

**Mapped Scenarios:** TS-001

**Files:**

- Modify: `chatplatform/web/src/pages/DocumentsPage.tsx`
- Modify: `chatplatform/web/src/pages/DocumentsPage.test.tsx`

**Key Decisions / Notes:**

- Keep all existing functionality (upload, delete, status display, health alerts)
- Add top explainer: "Documents add knowledge to your workspace. Uploaded documents are automatically used as context when chatting."
- **Do NOT reuse WorkspaceSwitcher directly** — it auto-selects the first workspace on load (`WorkspaceSwitcher.tsx:20-22`), which defeats the "choose workspace" guided step. Instead, use a page-local workspace selector (PatternFly `Select` with `MenuToggle`) that starts with `null` and shows "Select a workspace to get started". This preserves the intended progression: no workspace → select workspace → upload becomes active → see documents.
- Restructure into labeled sections using PatternFly `Title` + description text:
  - Section 1: "Choose Workspace" — page-local workspace selector with explanation
  - Section 2: "Upload Documents" — file input + upload button, accepted formats note (`.pdf, .docx, .html, .epub, .txt, .md`), only visually primary after workspace is chosen
  - Section 3: "Document Readiness" — existing table with a status legend above it explaining each status:
    - Queued: Document uploaded, waiting to be processed
    - Processing: Document is being indexed for search
    - Ready: Document is available for chat context
    - Failed: Processing encountered an error
    - Unavailable: Indexing service is not configured
  - Section 4: "How to Use Ready Documents" — short note below table:
    - Ready documents are automatically available as context in workspace chats
    - Type `#` in the chat input to focus on specific documents
- Keep existing health alerts (RAG availability) — move to Section 2 (upload) where they're most relevant
- Use PatternFly `Card` for each section to create visual separation

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Page shows four labeled sections with explanatory text
- [ ] Status legend explains all five status values
- [ ] "How to use" note mentions automatic workspace context and `#` focus
- [ ] Upload section is de-emphasized when no workspace selected
- [ ] Health alerts appear in the upload section

**Verify:**

- `cd chatplatform/web && npx vitest run src/pages/DocumentsPage.test.tsx`

---

### Task 2: Prompts page list+detail layout (read-only detail)

**Objective:** Replace the table-first Prompts page with a list+detail layout. Left rail shows prompt list; right panel shows selected prompt details (read-only initially).

**Dependencies:** None

**Mapped Scenarios:** TS-002

**Files:**

- Modify: `chatplatform/web/src/pages/PromptsPage.tsx`
- Create: `chatplatform/web/src/components/PromptDetailPanel.tsx`
- Modify: `chatplatform/web/src/pages/PromptsPage.test.tsx`

**Key Decisions / Notes:**

- Left rail (~300px): prompt names, enabled/disabled indicator (green/grey dot or label), workspace scope, slash command
- Main panel: selected prompt's full details — name, slash command, content (read-only), tags, variables list, version info, enabled status
- Use a simple flexbox split (not PatternFly Drawer) for the list+detail — Drawer is for panels that open/close; this is a permanent two-column layout
- When no prompt is selected, show an empty state: "Select a prompt from the list to view details, or click Create to start a new one"
- Keep workspace filter dropdown in the toolbar above the list
- Sort versions client-side by `version` field descending — latest first
- PromptDetailPanel is a new read-only component in this task; editing comes in Task 3
- Remove the old `expandedVersions` toggle from the table — version history moves to the detail panel (Task 4)

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Page shows list on left, detail panel on right
- [ ] Clicking a prompt in list shows its details in the panel
- [ ] Empty state shows when no prompt is selected
- [ ] Workspace filter still works
- [ ] Enabled/disabled status visible in list items (green PatternFly `Label` for enabled, grey for disabled — visual treatment finalized here, not deferred)

**Verify:**

- `cd chatplatform/web && npx vitest run src/pages/PromptsPage.test.tsx`

---

### Task 3: Prompts inline editor (create/edit/save)

**Objective:** Make the detail panel editable. Replace PromptModal with inline editing in the detail panel. Add Save Draft action.

**Dependencies:** Task 2

**Mapped Scenarios:** TS-002

**Files:**

- Modify: `chatplatform/web/src/components/PromptDetailPanel.tsx`
- Modify: `chatplatform/web/src/pages/PromptsPage.tsx`
- Modify: `chatplatform/web/src/pages/PromptsPage.test.tsx`

**Key Decisions / Notes:**

- Detail panel switches between view mode and edit mode
- "Create" button in toolbar puts panel into edit mode with empty fields
- "Edit" button in panel header switches to edit mode for existing prompt
- Reuse `VariableEditor` component for variable definition editing
- Auto-generate slash command from name (existing logic from PromptModal lines 57-66)
- "Save Draft" saves with `is_enabled: false` for new prompts; saves without changing enabled state for existing
- "Save (creates new version)" label when editing existing prompt
- Remove dependency on `PromptModal` — the modal is replaced by inline editing. `PromptModal.tsx` can remain in the codebase (other flows may use it) but `PromptsPage` no longer imports it
- Workspace selection for new prompts: simple select dropdown in the editor, same pattern as PromptModal line 132-144
- Validate: name and content required before save

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] "Create" opens empty editor in detail panel
- [ ] "Edit" switches existing prompt to edit mode
- [ ] "Save Draft" creates/updates prompt via API
- [ ] Slash command auto-generates from name
- [ ] Variable editor works inline
- [ ] Delete action accessible from detail panel actions area (danger link with confirm dialog)
- [ ] PromptsPage no longer imports PromptModal

**Verify:**

- `cd chatplatform/web && npx vitest run src/pages/PromptsPage.test.tsx`

---

### Task 4: Prompts enable flow and version history

**Objective:** Add prominent Enable/Disable action that feels like publishing. Add version history section in the detail panel.

**Dependencies:** Task 3

**Mapped Scenarios:** TS-004

**Files:**

- Modify: `chatplatform/web/src/components/PromptDetailPanel.tsx`
- Modify: `chatplatform/web/src/pages/PromptsPage.tsx`
- Modify: `chatplatform/web/src/pages/PromptsPage.test.tsx`

**Key Decisions / Notes:**

- Enable button: prominent green `Button variant="primary"` with text "Enable — publish for chat use". When enabled, show "Enabled" label + "Disable" link
- **Scoping caveat:** Only global prompts (no workspace) appear in the chat prompt selector today. Workspace-scoped prompts are managed here but won't be selectable in chat until backend changes are made (see Out of Scope). The enable action is still meaningful — it controls whether the prompt is considered active — but the "publish for chat use" language should note that workspace-scoped prompts have limited visibility for now.
- This replaces the Switch toggle from the old table — the toggle was too subtle for what is semantically a "publish" action
- Version history: collapsible section at bottom of detail panel showing older versions with date, version number. Click to view (read-only) that version's content
- The list rail should show enabled prompts with a green indicator and disabled with grey
- Delete action: keep as a danger link with the existing `confirm()` dialog — this is a destructive action but already has confirmation

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Enable button is prominent with "publish for chat use" language
- [ ] Enabling updates the prompt via API and refreshes list
- [ ] Version history shows older versions with dates
- [ ] List indicators reflect enabled/disabled state

**Verify:**

- `cd chatplatform/web && npx vitest run src/pages/PromptsPage.test.tsx`

---

### Task 5: Prompts test preview panel

**Objective:** Add a "Test" button that opens a drawer/panel showing client-side template preview with variable inputs and live rendered output.

**Dependencies:** Task 3

**Mapped Scenarios:** TS-003

**Files:**

- Create: `chatplatform/web/src/components/PromptTestPanel.tsx`
- Modify: `chatplatform/web/src/components/PromptDetailPanel.tsx`
- Create: `chatplatform/web/src/components/PromptTestPanel.test.tsx`
- Modify: `chatplatform/web/src/pages/PromptsPage.test.tsx`

**Key Decisions / Notes:**

- "Test" button in the detail panel actions area
- Opens a PatternFly `Drawer` panel below or beside the editor
- Test panel contains:
  - Variable inputs (reuse rendering logic from `VariableForm.tsx:57-129` — the `renderInput` function for each variable type)
  - Live rendered output: applies `{{varName}}` substitution as user types (reuse regex from `VariableForm.tsx:48-52`)
  - Warning when required variables are empty: highlight missing fields
  - Copy button (PatternFly `ClipboardCopy`) on the rendered output
  - Character count of rendered output
- For prompts with no variables: test panel just shows the raw content with copy button
- This is purely client-side — no API calls, no LLM interaction
- Naming: "Test" means "preview rendered template" in Phase 3. Future "Run prompt" / "Try with model" is a separate feature

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] "Test" button opens preview panel
- [ ] Variable inputs render for each variable type (text, textarea, select, number, date)
- [ ] Live preview updates as variables are filled
- [ ] Missing required variables show warnings
- [ ] Copy button works on rendered output
- [ ] Character count is displayed

**Verify:**

- `cd chatplatform/web && npx vitest run src/components/PromptTestPanel.test.tsx`
- `cd chatplatform/web && npx vitest run src/pages/PromptsPage.test.tsx`

---

### Task 6: Tokens page scope descriptions and revoke confirmation

**Objective:** Add inline scope descriptions to the create modal and add a revoke confirmation modal.

**Dependencies:** None

**Mapped Scenarios:** TS-005

**Files:**

- Modify: `chatplatform/web/src/pages/TokensPage.tsx`
- Modify: `chatplatform/web/src/pages/TokensPage.test.tsx`

**Key Decisions / Notes:**

- Scope descriptions — add under each checkbox in the create modal:
  - `chat:read` — "Read messages and conversation history"
  - `chat:write` — "Send messages and create conversations"
  - `admin:read` — "View system settings, users, and audit logs"
  - `admin:write` — "Modify system settings, manage users and providers"
- Add compact top note above scopes: "Choose only the access this token needs."
- Revoke confirmation modal (PatternFly `Modal variant="small"`):
  - Title: "Revoke Token"
  - Body: "Token **{name}** will stop working immediately. Any applications using this token will lose access. Revoked tokens cannot be restored."
  - Actions: "Revoke" (danger), "Cancel"
- Replace the direct `handleRevoke` call with a two-step flow: click Revoke → show modal → confirm → delete

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Each scope checkbox has a description below it
- [ ] "Choose only the access this token needs" note appears above scopes
- [ ] Revoke button opens confirmation modal
- [ ] Modal shows token name and impact statement
- [ ] Confirming revoke in modal actually revokes the token
- [ ] Canceling modal does not revoke

**Verify:**

- `cd chatplatform/web && npx vitest run src/pages/TokensPage.test.tsx`

---

### Task 7: Test coverage for all three pages

**Objective:** Ensure comprehensive test coverage for all new components and behaviors. Run full suite to verify no regressions.

**Dependencies:** Task 1, Task 4, Task 5, Task 6

**Mapped Scenarios:** TS-001, TS-002, TS-003, TS-004, TS-005

**Files:**

- Modify: `chatplatform/web/src/pages/DocumentsPage.test.tsx`
- Modify: `chatplatform/web/src/pages/PromptsPage.test.tsx`
- Modify: `chatplatform/web/src/pages/TokensPage.test.tsx`
- Modify: `chatplatform/web/src/components/PromptTestPanel.test.tsx`
- Modify: `chatplatform/web/src/test/mocks/handlers.ts` (if additional mock data needed)

**Key Decisions / Notes:**

- Documents tests to add:
  - Status legend renders all five status values
  - "How to use" note is visible
  - Upload section is de-emphasized when no workspace selected
  - Health alerts appear in upload section
- Prompts tests to add:
  - List+detail layout renders correctly
  - Selecting prompt shows details
  - Create flow works end-to-end
  - Enable/disable publish action works
  - Test panel opens and shows preview
  - Variable substitution preview updates live
- Tokens tests to add:
  - Scope descriptions visible in create modal
  - Revoke confirmation modal appears
  - Confirming revoke calls API
  - Canceling modal does not call API
- Run full test suite to verify no regressions across all 70+ test files

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Each page has at least 5 behavioral tests
- [ ] Full test suite (all 70+ files) passes with 0 failures
- [ ] tsc --noEmit passes

**Verify:**

- `cd chatplatform/web && npx vitest run`
- `cd chatplatform/web && npx tsc --noEmit`

## Open Questions

None — all design decisions resolved through user direction.

### Deferred Ideas

- LLM-powered prompt testing ("Run prompt" / "Try with model") — requires dedicated backend preview endpoint, model selection, and cost implications. Separate future feature.
- Token expiration picker in create modal — `expires_in_days` field exists in API but not exposed in UI.
- Document re-upload / replace — currently no API support for replacing a document.
