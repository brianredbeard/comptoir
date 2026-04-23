# New User Chat Success Implementation Plan

Created: 2026-04-22
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 1
Worktree: No
Type: Feature

## Summary

**Goal:** Unify the new-chat setup experience so that model, prompt, workspace, and help are co-located in a single persistent header bar — making first-use chat configuration understandable without prior product knowledge.

**Architecture:** Replace the current split empty-state/active-state rendering in ChatPage with a persistent `ChatSetupBar` component that shows all setup controls in both states. The setup bar has two modes: **configure mode** (no active conversation — all controls interactive) and **context mode** (active conversation — shows current settings, model is changeable, prompt is display-only). The empty state becomes an orientation panel pointing to these persistent controls.

**Tech Stack:** TypeScript/React (PatternFly), frontend-only changes

## Scope

### In Scope

- Persistent setup bar with model picker, prompt picker, workspace switcher, and help trigger
- Two modes: **configure** (all interactive, for new/empty chat) and **context** (active conversation — model changeable, prompt display-only, workspace display-only)
- Workspace switcher in setup bar (dropdown in configure mode) — sets the target workspace for the next conversation. No auto-creation; conversation starts when user types/sends or clicks New Chat
- Replace icon-only `HelpTooltip` with labeled, click-activated help triggers in setup bar
- "How setup works" expandable help in the setup bar
- Empty-state orientation panel that spotlights the persistent controls with prompt suggestion cards
- Prompt suggestion cards select prompt only (do NOT auto-create conversation — user types to start)

### Out of Scope

- Full onboarding tour / multi-step tutorial flow
- Prompt authoring or editing from the chat page
- Backend API changes (no prompt_template_id on conversations yet)
- Mid-conversation prompt change (system prompt is immutable after creation — Phase 3+)
- Help redesign for ChatInput composer (# docs, / prompts) — stays as HelpTooltip for now
- Changes to the sidebar conversation list structure

## Approach

**Chosen:** Extract a `ChatSetupBar` component with two modes (configure/context) that renders in ChatPage regardless of active conversation state.

**Why:** Single component, single location, clear state semantics. Configure mode for new chats, context mode for active ones. Eliminates the fragmentation without overloading controls with dual meanings.

**Alternatives considered:**
- Single-mode picker (always interactive) — rejected because changing prompt on active conversation has no effect (system prompt immutable) and creates false expectations
- Read-only label for workspace — rejected because it leaves workspace switching in the sidebar, splitting setup across two surfaces
- Collapsible panel — rejected per user guidance (interaction complexity)

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:**
  - `ModelPicker.tsx` — PatternFly `Select` with `MenuToggle` pattern (reuse for prompt picker)
  - `WorkspaceSwitcher.tsx` — workspace dropdown with create option (adapt for setup bar)
  - `HelpTooltip.tsx` — Popover pattern (will be redesigned with labels)
  - `ChatPage.tsx:186-256` — current split rendering (this is what gets unified)

- **Conventions:**
  - Components: PascalCase in `web/src/components/`
  - PatternFly v6 design system
  - Props: typed interfaces, camelCase

- **Key files:**
  - `web/src/pages/ChatPage.tsx` — main chat page, owns model/prompt/workspace state, renders setup and conversation
  - `web/src/components/ModelPicker.tsx` — standalone model select dropdown
  - `web/src/components/WorkspaceSwitcher.tsx` — workspace select with create (used on Documents page)
  - `web/src/components/help/HelpTooltip.tsx` — current icon-only help trigger
  - `web/src/components/ContextIndicator.tsx` — token usage progress bar

- **Gotchas:**
  - `ChatPage.tsx:186-256` has two completely separate rendering branches for empty vs active — prompt picker ONLY in empty branch (line 235-252)
  - System prompt is baked into conversation at creation time (`create()` at line 127) — NOT changeable after
  - Conversation model stores `system_prompt` text, NOT template ID — no reliable way to reverse-lookup which template was used
  - Model change on active conversation: PATCH `/conversations/{id}/model` — backend route at `internal/chat/routes.go:19` (`HandleUpdateModel`)
  - Workspace comes from `activeConv?.workspace_id` — set at creation time. Changing workspace means creating a new conversation.
  - `workspacesApi.list()` returns workspace names — cache in ChatPage to avoid refetching

- **Domain context:**
  - "Setup" = model + prompt + workspace selection before chat
  - Prompts are pre-defined templates that become the conversation's system prompt at creation
  - Workspaces scope conversations and provide access to workspace documents for RAG
  - Active conversations have immutable system prompts — the setup bar reflects this honestly

## Runtime Environment

- **Start command:** `go run ./cmd/server/`
- **Port:** 8080
- **Deploy path:** `cd chatplatform/web && npm run build`, copy `dist/` to `internal/assets/dist/`, `go build -o chatplatform-server ./cmd/server/`
- **Health check:** `GET /readyz`

## Assumptions

- System prompt is immutable after conversation creation — Phase 1 treats this as a given, not something to fix — Tasks 1, 2 depend on this
- The model PATCH endpoint (`/conversations/{id}/model`) exists at `internal/chat/routes.go:19` — Task 1 depends on this
- `workspacesApi.list()` returns workspace names and IDs — Task 1 depends on this
- PatternFly's `Popover` and `Button variant="link"` provide the right patterns for labeled help — Task 3 depends on this
- Existing tests will need updates for the new persistent bar — Tasks 1, 2, 4 depend on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Users expect prompt picker to change active conversation | Medium | High | In context mode, prompt shows as static label with clear "Set at creation" indicator — not a picker |
| Workspace switch loses active conversation context | Low | Low | Context mode shows workspace as display-only — no switching possible while a conversation is active |
| Setup bar takes too much vertical space | Low | Medium | Compact PatternFly controls, single row, test at 1024px |
| Prompt cards create empty conversations on click | Medium | Medium | Cards only select prompt — user must type to start |

## Goal Verification

### Truths

1. Model picker, prompt display, workspace selector, and help are visible in a single persistent bar — in both empty and active conversation states
2. In configure mode (no active conversation): model, prompt, and workspace are all interactive dropdowns
3. In context mode (active conversation): model is changeable, prompt shows as display-only label (e.g., "Report Writer" or "No system prompt"), workspace shows as display-only label
4. Switching workspace in configure mode sets the target workspace — the conversation is created only when the user types/sends or clicks New Chat
5. Help triggers have visible text labels (not icon-only) and activate on click
6. Empty state shows orientation content with prompt suggestion cards that select (not auto-create)
7. All setup controls are keyboard accessible

### Artifacts

- `web/src/components/ChatSetupBar.tsx` — persistent setup bar with configure/context modes
- `web/src/components/help/HelpTrigger.tsx` — redesigned labeled help component
- `web/src/components/ChatWelcomePanel.tsx` — empty-state orientation
- `web/src/pages/ChatPage.tsx` — unified rendering (no split empty/active)

## E2E Test Scenarios

### TS-001: Setup Bar in Configure Mode (Empty State)
**Priority:** Critical
**Preconditions:** Logged in, no conversation selected
**Mapped Tasks:** Task 1, Task 2

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to chat page with no conversation selected | Setup bar visible with Model dropdown, Prompt dropdown, Workspace dropdown |
| 2 | Click the model picker | Model dropdown opens with available models |
| 3 | Click the prompt picker | Prompt dropdown opens with available templates |
| 4 | Click the workspace picker | Workspace dropdown opens with available workspaces |

### TS-002: Setup Bar in Context Mode (Active Conversation)
**Priority:** Critical
**Preconditions:** Logged in, conversation with messages
**Mapped Tasks:** Task 1, Task 2

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Click on an existing conversation with messages | Conversation loads, setup bar shows: model (dropdown), prompt (label), workspace (label) |
| 2 | Change the model in the setup bar | Model updates via PATCH |
| 3 | Look at the prompt display | Shows conversation's system prompt name or "No system prompt" — not a dropdown |

### TS-003: Workspace Selection Sets Target
**Priority:** High
**Preconditions:** Logged in, in configure mode (no active conversation)
**Mapped Tasks:** Task 1, Task 2

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Select a workspace from the setup bar dropdown | Workspace picker updates to show selected workspace. No conversation created yet. |
| 2 | Type a message and press Enter | New conversation created in the selected workspace |
| 3 | Look at setup bar | Mode switches to context — workspace shows as display-only label |

### TS-004: Help Triggers Are Labeled and Clickable
**Priority:** High
**Preconditions:** Logged in
**Mapped Tasks:** Task 3

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Look at the setup bar | "How setup works" trigger visible with text label |
| 2 | Click the help trigger | Popover opens with explanation of model/prompt/workspace |
| 3 | Press Tab to navigate, Enter to activate | Keyboard accessible |

### TS-005: Empty State Orientation
**Priority:** High
**Preconditions:** Logged in, no conversation selected, at least 1 enabled prompt exists
**Mapped Tasks:** Task 4

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to chat page, no conversation selected | Welcome panel visible with prompt suggestion cards |
| 2 | Click a prompt suggestion card | Prompt selected in setup bar (prompt picker updates), no conversation created yet |
| 3 | Type a message and press Enter | New conversation created with selected prompt and model |

## Progress Tracking

- [x] Task 1: Create ChatSetupBar component with configure/context modes
- [x] Task 2: Integrate setup bar into ChatPage (remove split rendering)
- [x] Task 3: Redesign help triggers with labels
- [x] Task 4: Empty-state orientation panel
- [x] Task 5: Tests and accessibility audit

**Total Tasks:** 5 | **Completed:** 5 | **Remaining:** 0

## Implementation Tasks

### Task 1: Create ChatSetupBar Component

**Objective:** Build a persistent setup bar with two modes: **configure** (all controls interactive) and **context** (model changeable, prompt/workspace display-only).

**Dependencies:** None

**Files:**

- Create: `chatplatform/web/src/components/ChatSetupBar.tsx`
- Create: `chatplatform/web/src/components/ChatSetupBar.test.tsx`

**Key Decisions / Notes:**

- Props:
  - `mode: 'configure' | 'context'`
  - `selectedModel`, `onModelChange`
  - `selectedPrompt`, `onPromptChange`, `prompts` (list) — interactive in configure mode
  - `activePromptLabel` — display-only label in context mode (e.g., "Report Writer" or "No system prompt")
  - `selectedWorkspace`, `onWorkspaceChange`, `workspaces` (list) — interactive in configure mode
  - `activeWorkspaceName` — display-only label in context mode
- Layout: single horizontal `Flex` row with gap, compact PatternFly controls
- **Configure mode:** Model = `ModelPicker`, Prompt = `Select` dropdown, Workspace = `Select` dropdown
- **Context mode:** Model = `ModelPicker` (still interactive — PATCH works), Prompt = `Label` with text, Workspace = `Label` with text
- Help trigger: placeholder `HelpTooltip` for now (Task 3 replaces with `HelpTrigger`)

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Configure mode: model, prompt, workspace all interactive dropdowns
- [ ] Context mode: model interactive, prompt and workspace display-only labels
- [ ] Component renders in a single compact row

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

---

### Task 2: Integrate ChatSetupBar into ChatPage

**Objective:** Replace the split empty-state/active-state rendering with the persistent ChatSetupBar. Wire workspace state and mode switching.

**Dependencies:** Task 1

**Files:**

- Modify: `chatplatform/web/src/pages/ChatPage.tsx`
- Modify: `chatplatform/web/src/pages/ChatPage.test.tsx`

**Key Decisions / Notes:**

- Remove the empty-state Bullseye with ModelPicker + prompt Select (lines 229-255)
- Remove the active-state header Flex with ModelPicker + toggle (lines 188-209)
- Replace both with `<ChatSetupBar mode={activeConvId ? 'context' : 'configure'} ...>`
- Below the setup bar: `ContextIndicator` (only when active)
- Below that: either `ChatPanel` (active) or `ChatWelcomePanel` (empty — Task 4)
- **Workspace state:** Add `workspaces` state loaded via `workspacesApi.list()` on mount. Add `selectedWorkspace` state. In configure mode, workspace dropdown sets the target workspace — `handleCreate` and `handleCreateInWorkspace` use this value. In context mode, show `activeConv?.workspace_id` name as display-only label.
- **Active prompt label:** Derive from `activeConv?.system_prompt` — show first 40 chars or "No system prompt". No template reverse-lookup (brittle). The prompt picker in configure mode is for NEXT conversation.
- **Mode determination:** `mode = activeConvId ? 'context' : 'configure'`. No workspace switching in context mode.

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] ChatSetupBar renders in both empty and active states
- [ ] No duplicate model/prompt pickers
- [ ] Model change on active conversation PATCHes backend
- [ ] Workspace dropdown in configure mode sets target for next conversation (no auto-creation)
- [ ] Workspace in context mode is display-only

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

---

### Task 3: Redesign Help Triggers with Labels

**Objective:** Replace icon-only `HelpTooltip` with labeled, click-activated help in the setup bar.

**Dependencies:** None

**Files:**

- Create: `chatplatform/web/src/components/help/HelpTrigger.tsx`
- Create: `chatplatform/web/src/components/help/HelpTrigger.test.tsx`
- Modify: `chatplatform/web/src/components/ChatSetupBar.tsx` (use HelpTrigger)

**Key Decisions / Notes:**

- `HelpTrigger` props: `sectionId`, `description`, `label` (visible text next to icon)
- Render: PatternFly `Button variant="link"` with icon + text label
- Click: opens `Popover` with description + "Learn more" link
- Setup bar uses ONE help trigger: "How setup works" — popover explains model/prompt/workspace
- Individual control help: small labeled triggers next to each picker (Model: "About models", Prompt: "About prompts")
- Keep `HelpTooltip` unchanged in ChatInput and other pages — this task only covers the setup bar
- All triggers: visible focus indicators, Enter/Space activation

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Help triggers have visible text labels
- [ ] Click opens popover (not hover-dependent)
- [ ] Keyboard accessible (Tab, Enter/Space)
- [ ] "How setup works" trigger in setup bar

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

---

### Task 4: Empty-State Orientation Panel

**Objective:** Replace the Bullseye empty state with an orientation panel that explains the setup bar and offers prompt suggestion cards.

**Dependencies:** Task 1, Task 2

**Files:**

- Create: `chatplatform/web/src/components/ChatWelcomePanel.tsx`
- Create: `chatplatform/web/src/components/ChatWelcomePanel.test.tsx`
- Modify: `chatplatform/web/src/pages/ChatPage.tsx`

**Key Decisions / Notes:**

- Content:
  - Welcome heading: "Start a conversation"
  - Orientation: "Choose a model and prompt above, then type a message to begin."
  - Prompt suggestion cards: show top 3-5 enabled prompts as clickable PatternFly `Card` components
  - **Clicking a prompt card: ONLY selects the prompt in the setup bar** — does NOT create a conversation. User types a message to start.
  - "Need help getting started?" button — opens "How setup works" popover
  - If no prompts exist: simpler text "Type a message below to start chatting."
- Keep it visually simple — orientation, not a dashboard

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Welcome panel renders when no conversation is active
- [ ] Prompt cards select prompt in setup bar without creating conversation
- [ ] Panel handles zero-prompts state gracefully
- [ ] "Need help?" entry point opens help popover

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

---

### Task 5: Tests and Accessibility Audit

**Objective:** Update existing tests and verify accessibility.

**Dependencies:** Task 2, Task 3, Task 4

**Files:**

- Modify: `chatplatform/web/src/pages/ChatPage.test.tsx`
- Modify: `chatplatform/web/src/components/ChatInput.test.tsx` (if affected)

**Key Decisions / Notes:**

- Update ChatPage tests:
  - Setup bar always visible
  - Configure mode: model/prompt/workspace all interactive
  - Context mode: prompt and workspace display-only
- Keyboard navigation: Tab through Model → Prompt → Workspace → Help → Chat input
- ARIA labels on all controls
- Full test suite regression check

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] All setup bar controls have ARIA labels
- [ ] Tab order: setup controls → chat area → input
- [ ] Full test suite green

**Verify:**

- `cd chatplatform/web && npx tsc --noEmit && npm test -- --silent`

## Open Questions

1. Should the prompt display in context mode show the full system prompt text (truncated) or attempt to identify the template name? **Decision:** Show first 40 chars of system_prompt text or "No system prompt". No template reverse-lookup — the data model doesn't store template ID on conversations, and text matching is brittle across versions/edits.

### Deferred Ideas

- Full guided onboarding tour
- Prompt preview in the picker dropdown
- Store `prompt_template_id` on conversation model (enables reliable prompt identity)
- Mid-conversation prompt change via backend API
- "Remember my setup" — persist last-used model/prompt across sessions
- Help redesign for ChatInput composer (# docs, / prompts)
