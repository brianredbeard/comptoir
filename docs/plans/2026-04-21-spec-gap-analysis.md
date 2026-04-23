# Spec Gap Analysis — Final UI Gaps Implementation Plan

Created: 2026-04-21
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

## Summary

**Goal:** Close 2 remaining gaps found during fresh code audit of the UI Overhaul & Provider Management spec. All 13 spec sections are implemented — these are the only sub-features with missing UI controls despite backend support being complete.

**Architecture:** Both gaps are frontend-only — the backend APIs and database columns already exist. Each task adds a single form control to an existing component.

**Tech Stack:** React (PatternFly 6, TypeScript), Vitest + React Testing Library

## Scope

### In Scope

1. **Workspace cost center field** — Add `TextInput` for cost center to the workspace settings modal in `GroupedConversationList.tsx`. Backend `PUT /workspaces/{id}` already accepts `cost_center`. Spec §5 mockup shows "Cost Center: [ENG-2026-AI]" and §8 says "Per workspace: Set in workspace settings modal."

2. **Budget reset day control** — Add `NumberInput` (1–28) for budget reset day to the BudgetManager edit row. Backend `PUT /admin/budgets/{userId}` already accepts `reset_day`. Spec §8 says "Budget resets on configurable interval (monthly default)."

### Out of Scope

- All other spec features — confirmed implemented via code audit
- Backend changes — both APIs already support these fields
- New database migrations — columns already exist
- Per-message model picker (§3 text vs §11 user stories — user stories describe per-conversation switching which is implemented; RetryControls provides per-message retry)

## Approach

**Chosen:** Direct UI addition — add controls to existing components
**Why:** Backend is complete, frontend API clients already support the fields, just need form controls wired up. Minimal risk, minimal scope.
**Alternatives considered:** Creating separate settings modals was rejected — the existing inline edit pattern in both components is cleaner and consistent.

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:**
  - Workspace edit modal: `GroupedConversationList.tsx:62-89` — `editWorkspaceId`, `editName`, `editDescription` state pattern. Modal renders at line 281-309.
  - BudgetManager edit row: `BudgetManager.tsx:48-63` — `editingUserId`, `editBudget`, `editCostCenter` state pattern. Inline edit renders at line 167-201.
  - API calls: `workspacesApi.update(id, { name, description, cost_center })` — `web/src/api/workspaces.ts:37`
  - Budget API: `setBudget(userId, budget, resetDay)` — `web/src/api/admin.ts`

- **Conventions:**
  - PatternFly form components: `TextInput`, `NumberInput` from `@patternfly/react-core`
  - Inline state for edit forms — no separate form component needed for simple fields
  - Tests use `renderWithAuth()` helper from `web/src/test/helpers.tsx`

- **Key files:**
  - `web/src/components/GroupedConversationList.tsx` — workspace sidebar with edit modal at line 281
  - `web/src/components/admin/BudgetManager.tsx` — admin budget table with inline edit
  - `web/src/api/workspaces.ts` — workspace API client (already has `cost_center` in update)
  - `web/src/api/admin.ts` — budget API client (already has `setBudget` with `resetDay` param)

- **Gotchas:**
  - Workspace `cost_center` is `*string` (nullable pointer) in backend — send `null` to clear, not empty string
  - Budget `reset_day` must be 1-28 (no months have fewer than 28 days) — validate in UI
  - `workspacesApi.update()` merges fields, so omitting `cost_center` won't clear it — must explicitly pass `null`

- **Domain context:**
  - Cost center is a free-text string matching org accounting codes (e.g., "ENG-2026-AI", "DS-RESEARCH")
  - Budget reset day is the day of month when the monthly budget period starts (default: 1st)

## Runtime Environment

- **Start command:** `cd web && npm run dev` (Vite dev server on port 5173, proxies to Go API on port 8080)
- **Backend:** `go run ./cmd/chatplatform` from chatplatform root
- **Health check:** `GET /healthz`

## Assumptions

- `cost_center` column exists on `workspaces` table — supported by `collab/store.go:100` (`UPDATE workspaces SET ... cost_center=$4`). Task 1 depends on this.
- `workspacesApi.update()` accepts `cost_center` field — supported by `web/src/api/workspaces.ts:37`. Task 1 depends on this.
- `setBudget()` API function accepts `resetDay` parameter — supported by `web/src/api/admin.ts` and `BudgetManager.tsx:57`. Task 2 depends on this.
- `budget_reset_day` column exists on `users` table with default 1 — supported by migration 000018. Task 2 depends on this.

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Workspace cost_center sent as empty string instead of null | Medium | Low | UI sends `null` when field is empty; backend already handles nullable `*string` |
| Budget reset day > 28 causes skipped resets in short months | Low | Medium | UI restricts input to 1-28 with NumberInput min/max props |

## Goal Verification

### Truths

1. Workspace settings modal shows a "Cost Center" field that can be set, edited, and cleared
2. Admin can edit the budget reset day (1-28) when setting a user's monthly budget
3. Both fields persist correctly through save → reload cycles
4. Existing functionality (workspace name/description edit, budget set/clear) is not broken

### Artifacts

1. `web/src/components/GroupedConversationList.tsx` — cost center input in workspace edit modal
2. `web/src/components/admin/BudgetManager.tsx` — reset day input in budget edit row
3. `web/src/components/GroupedConversationList.test.tsx` — test for cost center field
4. `web/src/components/admin/BudgetManager.test.tsx` — test for reset day field

## E2E Test Scenarios

### TS-001: Workspace Cost Center Assignment
**Priority:** High
**Preconditions:** Logged in, at least one non-personal workspace exists
**Mapped Tasks:** Task 1

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to chat sidebar, click workspace group header ⋮ menu | Context menu appears with "Edit workspace" option |
| 2 | Click "Edit workspace" | Modal opens with name, description, and cost center fields |
| 3 | Enter "ENG-2026-AI" in cost center field, click Save | Modal closes, workspace updated |
| 4 | Reopen edit modal for same workspace | Cost center field shows "ENG-2026-AI" (persisted) |
| 5 | Clear cost center field, click Save | Modal closes, cost center removed |

### TS-002: Budget Reset Day Configuration
**Priority:** Medium
**Preconditions:** Logged in as admin, at least one user exists
**Mapped Tasks:** Task 2

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to Admin → Budgets tab | User list with budget columns visible |
| 2 | Click "Edit" on a user row | Inline edit controls appear including reset day |
| 3 | Set monthly budget to $100.00 and reset day to 15 | Values shown in edit inputs |
| 4 | Click Save | Row returns to display mode showing $100.00 budget |
| 5 | Click "Edit" again | Reset day field shows 15 (persisted) |

## Progress Tracking

- [x] Task 1: Workspace cost center field in settings modal
- [x] Task 2: Budget reset day control in BudgetManager

**Total Tasks:** 2 | **Completed:** 2 | **Remaining:** 0

## Implementation Tasks

### Task 1: Workspace Cost Center Field in Settings Modal

**Objective:** Add a cost center input field to the workspace edit modal so workspace owners can assign cost centers for accounting purposes (Spec §5 + §8).

**Dependencies:** None

**Mapped Scenarios:** TS-001

**Files:**

- Modify: `web/src/components/GroupedConversationList.tsx`
- Test: `web/src/components/GroupedConversationList.test.tsx`

**Key Decisions / Notes:**

- Add `editCostCenter` state alongside existing `editName`, `editDescription` (line 63-64)
- Initialize from `ws.cost_center || ''` in `handleEditWorkspace` (line 74-81)
- Add `FormGroup label="Cost Center"` with `TextInput` as the third form field, after the existing Name and Description FormGroups in the workspace edit modal
- Include `cost_center` in `workspacesApi.update()` call at line 86: pass `cost_center: editCostCenter.trim() || null` (null clears)
- Follow existing PatternFly `FormGroup` + `TextInput` pattern already used for name/description
- Placeholder text: "ENG-2026-AI" (matches spec §5 mockup)

**Definition of Done:**

- [ ] Workspace edit modal shows "Cost Center" field with placeholder
- [ ] Saving with a value persists the cost center
- [ ] Saving with empty value clears cost center (sends null)
- [ ] All tests pass
- [ ] No diagnostics errors (`tsc --noEmit`)
- [ ] Browser verification: open workspace edit modal, verify cost center field visible, enter value, save, reopen, verify persistence

**Verify:**

- `cd web && npx tsc --noEmit && npm test -- --reporter=dot`
- Browser automation: navigate to chat sidebar → workspace ⋮ menu → Edit workspace → verify cost center field

---

### Task 2: Budget Reset Day Control in BudgetManager

**Objective:** Add a number input for budget reset day (1-28) to the BudgetManager inline edit row so admins can configure when monthly budget periods start (Spec §8).

**Dependencies:** None

**Mapped Scenarios:** TS-002

**Files:**

- Modify: `web/src/components/admin/BudgetManager.tsx`
- Test: `web/src/components/admin/BudgetManager.test.tsx`

**Key Decisions / Notes:**

- Add `editResetDay` state (number, default 1) alongside existing `editBudget`, `editCostCenter` (line 24-25)
- Initialize from `user.budget_reset_day` in `handleEdit` (line 48-52)
- Add `NumberInput` for reset day in the edit row — place it after the Monthly Budget column or as a sub-field below the budget input
- Use `min={1}` `max={28}` to constrain valid values (28 = safe for all months)
- Pass `editResetDay` to `handleSave` at line 249/265 instead of `user.budget_reset_day`
- Small label "Reset day" next to the input for clarity
- Follow existing inline edit pattern (TextInput for budget, similar NumberInput for reset day)

**Definition of Done:**

- [ ] Budget edit row shows "Reset Day" number input (1-28)
- [ ] Reset day value persists through save → re-edit cycle
- [ ] Input constrained to 1-28 (min/max)
- [ ] Existing budget set/clear functionality unchanged
- [ ] All tests pass
- [ ] No diagnostics errors (`tsc --noEmit`)
- [ ] Browser verification: navigate to Admin → Budgets, click Edit, verify reset day input visible (1-28), set value, save, re-edit, verify persistence

**Verify:**

- `cd web && npx tsc --noEmit && npm test -- --reporter=dot`
- Browser automation: navigate to /admin → Budgets tab → Edit user → verify reset day control

## Open Questions

None — both gaps are well-defined with complete backend support.
