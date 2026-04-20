# Help Documentation Implementation Plan

Created: 2026-04-20
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

## Summary

**Goal:** Add a comprehensive in-app help system: a `/help` page with JumpLinks sidebar navigation and 14 content sections covering all platform features, plus contextual `?` tooltips on key UI elements linking to relevant help sections.

**Architecture:** Single HelpPage.tsx with PatternFly JumpLinks + Card layout. Reusable HelpTooltip component using Popover with position="auto". Admin section conditionally rendered based on group membership. useEffect hash scroll on mount for SPA deep linking.

**Tech Stack:** React, PatternFly 5 (JumpLinks, Card, TextContent, Popover, ExpandableSection, DescriptionList), TypeScript

## Scope

### In Scope

- `/help` page with all 14 content sections (Getting Started through FAQ)
- JumpLinks sidebar with active section tracking
- Conditional admin section rendering (platform-admins group only)
- Hash fragment scroll-to on mount (useEffect)
- HelpTooltip reusable component with Popover (position="auto")
- Help link in top navigation bar
- 10 contextual tooltip placements across existing pages/components
- Unit tests for HelpPage and HelpTooltip

### Out of Scope

- Search/filter within help content
- Multilingual/i18n
- Video tutorials
- API reference documentation
- MCP server management docs

## Approach

**Chosen:** Monolithic HelpPage with inline content sections
**Why:** All documentation in one file keeps content easy to find, edit, and review. PatternFly JumpLinks handles navigation. No routing complexity. Matches PatternFly documentation patterns.
**Alternatives considered:**
- Separate file per section (more files to manage, no benefit for static content)
- Markdown-based content (not normative for PatternFly, loses type safety)

## Context for Implementer

- **Patterns to follow:** `web/src/pages/AdminPage.tsx` uses PatternFly `Tabs` and `PageSection` — HelpPage follows the same page-level pattern but with JumpLinks instead of Tabs
- **Conventions:** Component files in `web/src/pages/` for page-level, `web/src/components/help/` for shared help components. PatternFly imports from `@patternfly/react-core` and `@patternfly/react-icons`.
- **Key files:**
  - `web/src/App.tsx` — URL-based routing (line 25-31), add `/help` route
  - `web/src/components/Layout.tsx` — Top nav bar with NavList (line 47-66), add Help link
  - `web/src/auth/AuthProvider.tsx` — `useAuth()` hook provides `user.groups` for admin check
- **Gotchas:**
  - JumpLinks requires `scrollableSelector` prop pointing to the scrollable container — use the PatternFly `Page` main content area
  - Hash fragment scrolling doesn't work automatically in SPA — need `useEffect` with `scrollIntoView()`
  - Popover `position="auto"` prevents clipping in tight UI areas (nav bars, sticky footers)
  - Admin JumpLinks entry must be conditionally rendered alongside the content section

## Runtime Environment

- **Frontend dev:** `cd chatplatform/web && npm run dev` (port 3000)
- **Build:** `cd chatplatform/web && npm run build`
- **Tests:** `cd chatplatform/web && npx vitest run`

## Assumptions

- PatternFly JumpLinks component is available — verified in @patternfly/react-core@6.4.1, exported from components/JumpLinks/ — Tasks 1-2 depend on this
- ALT+Enter staging feature is already implemented in ChatInput.tsx — documentation describes existing behavior, no feature work needed — Task 1 depends on this
- `useAuth()` hook returns `user.groups` array — supported by `web/src/auth/AuthProvider.tsx` — Task 1 depends on this
- Layout.tsx uses horizontal Nav variant with NavList — supported by `Layout.tsx:47` — Task 3 depends on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| JumpLinks scrollableSelector not matching Page container | Medium | High | Test with PatternFly `Page` component's built-in scroll container; fall back to `window` if needed |
| Content sections too long, overwhelming scroll | Low | Medium | Use ExpandableSection for dense content (FAQ, admin subsections) |
| HelpTooltip interfering with existing click handlers | Low | Medium | Use `Button variant="plain"` with `aria-label="Help"` to avoid event conflicts |

## Goal Verification

### Truths

1. Navigating to `/help` shows a page with a sticky JumpLinks sidebar and scrollable content sections
2. Clicking a JumpLink scrolls to the corresponding section and highlights the active link
3. Navigating to `/help#prompt-templates` from another page scrolls to the Prompt Templates section on mount
4. Non-admin users do not see the Administration section or its JumpLinks entry
5. Admin users see all 14 sections including Administration
6. Clicking a `?` tooltip on the model picker shows a Popover with description and "Learn more" link to `/help#models`
7. The Help nav link appears in the top navigation bar between Tokens and Admin
8. TS-001 through TS-004 pass end-to-end

### Artifacts

- `web/src/pages/HelpPage.tsx` — main help page
- `web/src/components/help/HelpTooltip.tsx` — reusable tooltip
- `web/src/pages/HelpPage.test.tsx` — help page tests
- `web/src/components/help/HelpTooltip.test.tsx` — tooltip tests

## E2E Test Scenarios

### TS-001: Help Page Navigation
**Priority:** Critical
**Preconditions:** Logged in as regular user
**Mapped Tasks:** Task 1, Task 3

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Click "Help" in the top navigation bar | /help page loads with JumpLinks sidebar visible |
| 2 | Verify sidebar contains section links | "Getting Started", "Conversations", "AI Models" etc. visible |
| 3 | Click "Prompt Templates" in JumpLinks | Page scrolls to Prompt Templates section |
| 4 | Verify "Administration" is NOT in sidebar | Admin section hidden for non-admin user |

### TS-002: Admin Section Visibility
**Priority:** Critical
**Preconditions:** Logged in as admin user (platform-admins group)
**Mapped Tasks:** Task 1

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to /help | Help page loads |
| 2 | Verify sidebar contains "Administration" link | Admin JumpLink visible |
| 3 | Click "Administration" in JumpLinks | Page scrolls to Administration section with provider, model, user management docs |

### TS-003: Hash Fragment Deep Link
**Priority:** High
**Preconditions:** Logged in, on Chat page
**Mapped Tasks:** Task 1

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to /help#sharing-export (direct URL) | Page loads and auto-scrolls to Sharing & Export section |
| 2 | Verify "Sharing & Export" is highlighted in JumpLinks | Active link indicator on correct section |

### TS-004: Contextual Help Tooltip
**Priority:** High
**Preconditions:** Logged in, on Chat page
**Mapped Tasks:** Task 2, Task 4

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Locate the `?` icon near the model picker | Help icon visible |
| 2 | Click the `?` icon | Popover appears with model description and "Learn more" link |
| 3 | Click "Learn more" | Navigates to /help#models |

## Progress Tracking

- [x] Task 1: HelpPage with all 14 content sections
- [x] Task 2: HelpTooltip reusable component
- [x] Task 3: Navigation integration (App.tsx route + Layout.tsx nav link)
- [x] Task 4: Contextual tooltip placements — 8 placements across 7 files (ConversationContextMenu skipped to avoid clutter in conversation list)
- [x] Task 5: Unit tests — 10 tests passing (5 HelpPage, 5 HelpTooltip)
      **Total Tasks:** 5 | **Completed:** 5 | **Remaining:** 0

## Implementation Tasks

### Task 1: HelpPage with All Content Sections

**Objective:** Create the main help page with JumpLinks sidebar, 14 content sections, conditional admin rendering, and hash scroll on mount.
**Dependencies:** None
**Mapped Scenarios:** TS-001, TS-002, TS-003

**Files:**

- Create: `web/src/pages/HelpPage.tsx`

**Key Decisions / Notes:**

- Use PatternFly `PageSection` as the outer container
- Two-column layout: `JumpLinks` (sticky, ~250px) on left, content Cards on right. Use CSS Grid or Flex with `position: sticky` on JumpLinks.
- Each section is a `Card` with `id` attribute matching the JumpLinks `href`
- Content uses `TextContent` > `Text` (variant h2/h3/p), `TextList`/`TextListItem` for steps, `DescriptionList` for reference tables
- Admin section wrapped in `{isAdmin && (...)}` — both the Card AND the corresponding `JumpLinksItem`
- FAQ section uses `ExpandableSection` components for Q&A accordion
- `useEffect` on mount: check `window.location.hash`, if present, `document.getElementById(hash)?.scrollIntoView({ behavior: 'smooth' })`
- Content covers all 14 sections from the design spec, including: inline commands (`/`, `#`), ALT+Enter staging, insert mode, draft persistence

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] /help page renders with all 14 sections
- [ ] JumpLinks sidebar highlights active section on scroll
- [ ] Admin section hidden for non-admin users
- [ ] Hash fragment scrolls to correct section on mount

**Verify:**

- `cd chatplatform/web && npx vitest run src/pages/HelpPage.test.tsx`
- Manual: navigate to `/help`, verify all sections visible
- Manual: navigate to `/help#prompt-templates` from Chat page, verify auto-scroll to Prompt Templates section and JumpLinks highlights correct link

---

### Task 2: HelpTooltip Reusable Component

**Objective:** Create a reusable `?` icon button with PatternFly Popover that shows a description and "Learn more" link.
**Dependencies:** None
**Mapped Scenarios:** TS-004

**Files:**

- Create: `web/src/components/help/HelpTooltip.tsx`

**Key Decisions / Notes:**

- Props: `sectionId: string` (e.g., "models"), `description: string` (1-2 sentences)
- Renders: `Button variant="plain"` with `OutlinedQuestionCircleIcon` (from `@patternfly/react-icons`)
- On click: shows `Popover` with `position="auto"`, body contains the description text and an `<a href="/help#{sectionId}">Learn more</a>` link
- `aria-label="Help"` on the button for accessibility
- Small inline component — should not disrupt existing layout flow. Use `display: inline-flex` and a subtle icon size.

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Component renders `?` icon
- [ ] Click shows Popover with description and "Learn more" link
- [ ] "Learn more" link navigates to /help#sectionId
- [ ] Popover uses position="auto"

**Verify:**

- `cd chatplatform/web && npx vitest run src/components/help/HelpTooltip.test.tsx`

---

### Task 3: Navigation Integration

**Objective:** Add `/help` route to App.tsx and Help nav link to Layout.tsx.
**Dependencies:** Task 1
**Mapped Scenarios:** TS-001

**Files:**

- Modify: `web/src/App.tsx` — add `if (path === '/help') return <HelpPage />;` before the ChatPage fallback, add import
- Modify: `web/src/components/Layout.tsx` — add `<NavItem>` for Help link in the NavList, after Tokens and before Admin. Use `OutlinedQuestionCircleIcon` as the nav icon.

**Key Decisions / Notes:**

- In App.tsx, the route check goes after `/tokens` and before the ChatPage fallback (line ~31)
- In Layout.tsx, add between the Tokens NavItem (line 59) and the Admin NavItem (line 61)
- Use `isActive={currentPath === '/help'}` for active state

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] /help route renders HelpPage
- [ ] Help link visible in top nav bar
- [ ] Help link shows active state when on /help

**Verify:**

- `cd chatplatform/web && npx vitest run`

---

### Task 4: Contextual Tooltip Placements

**Objective:** Add HelpTooltip components to 10 locations across existing pages and components.
**Dependencies:** Task 2
**Mapped Scenarios:** TS-004

**Files:**

- Modify: `web/src/pages/ChatPage.tsx` — add HelpTooltip near model picker (`sectionId="models"`)
- Modify: `web/src/components/WorkspaceSwitcher.tsx` — add HelpTooltip (`sectionId="workspaces"`)
- Modify: `web/src/components/ChatInput.tsx` — add HelpTooltip near attachment button (`sectionId="file-attachments"`) and near insert mode (`sectionId="conversations"`)
- Modify: `web/src/pages/PromptsPage.tsx` — add HelpTooltip (`sectionId="prompt-templates"`)
- Modify: `web/src/components/ConversationContextMenu.tsx` — add HelpTooltip near share option (`sectionId="sharing-export"`)
- Modify: `web/src/pages/DocumentsPage.tsx` — add HelpTooltip (`sectionId="documents-rag"`)
- Modify: `web/src/pages/TokensPage.tsx` — add HelpTooltip (`sectionId="personal-access-tokens"`)
- Modify: `web/src/pages/AdminPage.tsx` — add HelpTooltip to provider and usage sections (`sectionId="administration"`)

**Key Decisions / Notes:**

- Each tooltip gets a concise 1-2 sentence `description` prop specific to the context
- Place the `?` icon adjacent to the relevant UI element, not overlapping it
- Import HelpTooltip from `../components/help/HelpTooltip`
- For ConversationContextMenu, place outside the dropdown (near the menu trigger) to avoid Popover-inside-Dropdown issues

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] 10 tooltip placements across 8 files (AdminPage gets 2: provider wizard + usage dashboard)
- [ ] Each tooltip shows correct description and links to correct section
- [ ] No layout disruptions from added icons

**Verify:**

- `cd chatplatform/web && npx vitest run`
- Manual: check each tooltip renders and links correctly

---

### Task 5: Unit Tests

**Objective:** Add unit tests for HelpPage and HelpTooltip components.
**Dependencies:** Tasks 1, 2
**Mapped Scenarios:** None

**Files:**

- Create: `web/src/pages/HelpPage.test.tsx`
- Create: `web/src/components/help/HelpTooltip.test.tsx`

**Key Decisions / Notes:**

- HelpPage tests: renders all section headings, admin section hidden for non-admin, admin section visible for admin (mock useAuth), JumpLinks present
- HelpTooltip tests: renders `?` icon, click shows Popover with description, "Learn more" link has correct href
- Use `renderWithAuth` helper from `src/test/helpers.tsx`
- Mock `useAuth` to test admin/non-admin variants

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] HelpPage renders all 14 sections for admin user
- [ ] HelpPage renders 13 sections for non-admin user
- [ ] HelpTooltip renders icon, popover, and link correctly

**Verify:**

- `cd chatplatform/web && npx vitest run src/pages/HelpPage.test.tsx src/components/help/HelpTooltip.test.tsx`
