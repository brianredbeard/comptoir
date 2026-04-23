# Admin Restructure Implementation Plan

Created: 2026-04-23
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

## Summary

**Goal:** Replace the flat 5-tab admin page with a sectioned side-nav layout organized into 3 task groups (Infrastructure, Governance, Safety & Audit), adding an overview landing page and wiring in components that are ready.

**Architecture:** AdminPage rewrite — replace `Tabs` with PatternFly `Nav` (sectioned) + content area. 5 components are known-working and wire directly. 3 components (BudgetManager, DeletedMessages, MCPServerManager) are untracked prior work with possible broken imports — they get integrated only if they compile; otherwise they show honest "not yet available" placeholders. This is a constrained restructure with moderate integration risk for the unfinished components.

**Tech Stack:** React, PatternFly 6, TypeScript, Vitest, MSW

## Scope

### In Scope

- AdminPage rewrite from flat tabs to sectioned side nav
- Overview landing page with cards for the 3 groups
- Integration of BudgetManager, DeletedMessages, MCPServerManager (already built, just unwired)
- Tests for the new admin layout and navigation

### Out of Scope

- Changes to individual admin components (ProviderList, UserList, etc.)
- New admin functionality beyond what already exists
- Sub-routing / URL-based admin navigation (state-based is sufficient for now)
- Role-based section visibility beyond existing `isAdmin` check

## Approach

**Chosen:** Rewrite AdminPage with PatternFly Nav sections — existing components stay as-is, unfinished ones integrated only if ready

**Why:** 5 of 8 admin components are known-working and just need repositioning. 3 are untracked prior work that may not compile. The restructure itself is low-risk; the integration of unfinished components carries moderate risk and is handled with compile-time gating, not fake APIs.

**Alternatives considered:**
- Sub-pages with React Router — rejected; adds routing complexity for an internal-only page. State-based nav is simpler and the admin page is already a single route (`/admin`)
- Keep flat tabs, just add more — rejected; already failing at 5 tabs, will be worse at 8

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:**
  - `PromptsPage.tsx` list+detail layout — similar flexbox split (nav rail + content area)
  - `Layout.tsx:68-71` — existing `isAdmin` check for showing admin nav item
  - PatternFly `Nav` with `NavGroup` for sectioned navigation
- **Conventions:**
  - All pages wrap in `<Layout><PageSection>...</PageSection></Layout>`
  - Tests use `renderWithAuth` + `mockAdminUser` from `test/helpers.ts`
  - MSW handlers in `test/mocks/handlers.ts`
- **Key files:**
  - `web/src/pages/AdminPage.tsx` (44 lines) — current flat tabs page, REWRITE target
  - `web/src/pages/AdminPage.test.tsx` (38 lines) — current tests, EXPAND
  - `web/src/components/admin/ProviderList.tsx` — Infrastructure: AI provider management
  - `web/src/components/admin/MCPServerManager.tsx` — Infrastructure: MCP server management (UNINTEGRATED)
  - `web/src/components/admin/UserList.tsx` — Governance: user lifecycle
  - `web/src/components/admin/BudgetManager.tsx` — Governance: per-user budget management (UNINTEGRATED)
  - `web/src/components/admin/UsageDashboard.tsx` — Governance: usage analytics
  - `web/src/components/admin/AuditLog.tsx` — Safety: audit event log
  - `web/src/components/admin/ModerationQueue.tsx` — Safety: flagged content review
  - `web/src/components/admin/DeletedMessages.tsx` — Safety: compliance review (UNINTEGRATED)
- **Gotchas:**
  - BudgetManager imports `listBudgets`, `setBudget`, `createOverride` from `api/admin` — these may not exist yet (see `BudgetManager.test.tsx` failures from Phase 3). The component is untracked work that may have missing API functions.
  - DeletedMessages imports `listDeletedMessages` from `api/admin` — same caveat.
  - MCPServerManager imports from `api/mcp` — also untracked.
  - All three unintegrated components should be verified to compile before wiring them in. If their API imports are missing, show an honest "not yet available" placeholder — do NOT add fake API stubs that make incomplete features look integrated.
  - `mockAdminUser` in test helpers — verify it exists and has admin permissions

## Feature Inventory

Since this is a refactoring task (reorganizing existing components), here is the complete inventory:

| Component | Current Location | Target Section | Task |
|-----------|-----------------|----------------|------|
| ProviderList | Tab 0 | Infrastructure | Task 1 |
| MCPServerManager | Not wired | Infrastructure | Task 1 |
| UserList | Tab 1 | Governance | Task 1 |
| BudgetManager | Not wired | Governance | Task 1 |
| UsageDashboard | Tab 3 | Governance | Task 1 |
| AuditLog | Tab 2 | Safety & Audit | Task 1 |
| ModerationQueue | Tab 4 | Safety & Audit | Task 1 |
| DeletedMessages | Not wired | Safety & Audit | Task 1 |

All 8 components mapped. No removals, no out-of-scope items.

## Assumptions

- PatternFly 6 `Nav` + `NavGroup` components support sectioned navigation — PF6 docs confirm this but no existing usage in this codebase. Task 1 should verify the import works (`import { Nav, NavGroup, NavItem } from '@patternfly/react-core'`) and renders before building the full layout. If NavGroup is unavailable, fall back to plain Nav items with visual section headers. Task 1 depends on this.
- `mockAdminUser` exists in test helpers — verified in `AdminPage.test.tsx:4`. All tasks depend on this.
- The 3 unintegrated components (BudgetManager, DeletedMessages, MCPServerManager) may have broken API imports from prior unfinished work. Task 1 should handle this gracefully (compile check, then wire or placeholder).

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Unintegrated components have broken imports | High | Low | Compile check each component before wiring. Use "not yet available" placeholder for any that fail. |
| Nav layout doesn't fit narrow viewports | Medium | Medium | PatternFly Nav handles responsive collapse. Test at 1024px minimum. |
| Admin test helpers missing admin user mock | Low | Low | Verified `mockAdminUser` exists in test helpers |

## Goal Verification

### Truths

1. Admin page shows sectioned side nav with 3 groups: Infrastructure, Governance, Safety & Audit
2. Each group contains the correct components per the mapping above
3. Default landing shows overview with cards linking to each section
4. Clicking a nav item shows the corresponding component in the content area
5. All existing admin functionality remains accessible (no features lost)
6. All existing tests pass after changes
7. TS-001 through TS-003 pass end-to-end

### Artifacts

- `web/src/pages/AdminPage.tsx` — rewritten with sectioned nav
- `web/src/pages/AdminPage.test.tsx` — expanded tests

## E2E Test Scenarios

### TS-001: Admin overview and navigation
**Priority:** Critical
**Preconditions:** Logged in as admin
**Mapped Tasks:** Task 1

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to /admin | Overview page with 3 group cards (Infrastructure, Governance, Safety & Audit) |
| 2 | Click "Infrastructure" in side nav | Content area shows Providers component |
| 3 | Click "MCP Servers" in side nav | Content area shows MCP Servers component OR honest "not yet available" placeholder |
| 4 | Click "Governance" section | First item (Users) becomes active |

### TS-002: All 8 admin components reachable
**Priority:** Critical
**Preconditions:** Logged in as admin
**Mapped Tasks:** Task 1, Task 2

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Click through each of the 8 nav items | Each component renders without errors |
| 2 | Verify Providers loads provider list | Provider table or empty state visible |
| 3 | Verify Users loads user list | User table visible |
| 4 | Verify Audit Log loads events | Audit table visible |

### TS-003: Admin overview cards link to sections
**Priority:** High
**Preconditions:** Logged in as admin
**Mapped Tasks:** Task 1

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | On overview, click Infrastructure card | Nav switches to Infrastructure > Providers |
| 2 | Click back to overview (if available) or reload | Overview visible again |

## Progress Tracking

- [x] Task 1: Rewrite AdminPage with sectioned nav and overview
- [x] Task 2: Integrate or gate unfinished admin components
- [x] Task 3: Test coverage for admin navigation

**Total Tasks:** 3 | **Completed:** 3 | **Remaining:** 0

## Implementation Tasks

### Task 1: Rewrite AdminPage with sectioned nav and overview

**Objective:** Replace the flat Tabs layout with a left-side sectioned Nav + right-side content area. Add overview landing page with group cards.

**Dependencies:** None

**Mapped Scenarios:** TS-001, TS-003

**Files:**

- Modify: `web/src/pages/AdminPage.tsx`
- Modify: `web/src/pages/AdminPage.test.tsx`

**Key Decisions / Notes:**

- Use PatternFly `Nav` with `NavGroup` for sectioned navigation (3 groups)
- Use flexbox split: nav rail (~220px) on left, content area on right — same pattern as PromptsPage list+detail
- State-based routing: `activeSection` string state (`'overview' | 'providers' | 'mcp-servers' | 'users' | 'budgets' | 'usage' | 'audit' | 'moderation' | 'deleted-messages'`)
- Overview page: 3 PatternFly `Card` components, one per group, with group name, description, and list of items. Clicking a card navigates to the first item in that group.
- Nav sections:
  - **Infrastructure:** Providers, MCP Servers
  - **Governance:** Users, Budgets, Usage & Costs
  - **Safety & Audit:** Audit Log, Moderation, Deleted Messages
- For this task, wire only the 5 components that already work (ProviderList, UserList, AuditLog, UsageDashboard, ModerationQueue). The 3 unintegrated ones get placeholder text until Task 2.
- Keep the existing `HelpTooltip` on the heading

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Side nav shows 3 sections with correct items
- [ ] Overview page shows 3 group cards
- [ ] Clicking nav items switches content area
- [ ] Clicking overview cards navigates to the first item in that group
- [ ] 5 existing components render correctly in their new positions
- [ ] Browser verification: navigate to /admin, confirm side nav visible with 3 sections, click through items, verify content area switches

**Verify:**

- `cd chatplatform/web && npx vitest run src/pages/AdminPage.test.tsx`

---

### Task 2: Integrate or gate unfinished admin components

**Objective:** For each of the 3 unintegrated components (BudgetManager, DeletedMessages, MCPServerManager), verify it compiles. If it does, wire it in. If it doesn't, keep the honest "not yet available" placeholder from Task 1.

**Dependencies:** Task 1

**Mapped Scenarios:** TS-002

**Files:**

- Modify: `web/src/pages/AdminPage.tsx`
- Modify: `web/src/test/mocks/handlers.ts` (if new mock endpoints needed for components that DO compile)

**Key Decisions / Notes:**

- For each unintegrated component:
  1. Check if it compiles (`npx tsc --noEmit` targeting the file)
  2. If it compiles → wire it into the nav, replacing the placeholder
  3. If it does NOT compile (missing API imports, broken types) → keep the placeholder. Do NOT add fake API stubs. The placeholder should say "This feature is not yet available" with a brief explanation of what it will do when ready.
- BudgetManager needs: `listBudgets`, `setBudget`, `createOverride`, `BudgetOverride` from `api/admin`
- DeletedMessages needs: `listDeletedMessages`, `DeletedMessage` from `api/admin`
- MCPServerManager needs: `mcpApi`, `MCPServer`, `MCPTool` from `api/mcp`
- If some components compile and others don't, that's fine — partial integration is honest

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Components that compile are wired into their nav sections
- [ ] Components that don't compile show honest "not yet available" placeholders
- [ ] No fake API stubs or silent fallbacks that make incomplete features look functional

**Verify:**

- `cd chatplatform/web && npx vitest run src/pages/AdminPage.test.tsx`
- `cd chatplatform/web && npx tsc --noEmit 2>&1 | grep -E "BudgetManager|DeletedMessages|MCPServerManager"`

---

### Task 3: Test coverage for admin navigation

**Objective:** Comprehensive tests for admin nav structure, section switching, overview cards, and component rendering.

**Dependencies:** Task 2

**Mapped Scenarios:** TS-001, TS-002, TS-003

**Files:**

- Modify: `web/src/pages/AdminPage.test.tsx`

**Key Decisions / Notes:**

- Tests to add:
  - Overview renders with 3 group cards (Infrastructure, Governance, Safety & Audit)
  - Clicking a nav item renders the correct component
  - Clicking an overview card navigates to the correct section
  - All 8 nav items are present
  - Nav sections have correct headings
- Run full test suite to verify no regressions

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] At least 6 behavioral tests for admin navigation
- [ ] Full test suite passes with 0 new failures
- [ ] tsc --noEmit passes for modified files

**Verify:**

- `cd chatplatform/web && npx vitest run src/pages/AdminPage.test.tsx`
- `cd chatplatform/web && npx vitest run`

## Future-Fit Note

This IA is designed to absorb future workspace-agent admin surfaces without restructuring:

| Future Feature | Target Section | Rationale |
|---------------|----------------|-----------|
| Runtime policy | Governance | Execution constraints are governance concerns |
| Schedules / triggers | Infrastructure | Automation infrastructure |
| Connector bindings | Infrastructure | External service configuration |
| Execution history | Safety & Audit | Accountability and forensics |
| Interface exposure / governance | Governance | Access control for published interfaces |

If a future feature doesn't fit any section, that's a signal to add a fourth section — not to flatten the IA back to tabs.

## Deferred Ideas

- URL-based sub-routing for admin sections (e.g., `/admin/providers`, `/admin/users`) — useful when deep-linking to admin sections becomes needed
- Role-based section visibility (e.g., hide Safety & Audit for non-compliance roles)
- Admin breadcrumbs for orientation within nested sections
