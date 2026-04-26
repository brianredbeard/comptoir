# MCP Server Health and Honest List Semantics

Created: 2026-04-25
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

## Summary

**Goal:** Replace the misleading "? tools" badge with honest server health semantics by consuming health fields the backend already exposes.

**Architecture:** The backend already persists health metadata (`last_tested_at`, `last_test_status`, `last_test_error`, `last_discovered_tool_count`) and returns them in the list API response. The frontend ignores these fields and renders `? tools` for every server. This plan connects the frontend to reality.

**Tech Stack:** React (PatternFly), Go (existing handler/store — no backend changes needed for Phase 1)

## Problem

The admin MCP Servers UI currently shows `? tools` for every server. This conflates three distinct states:
- **Never inspected** — no one has ever tested this server
- **Unreachable/offline** — server was tested but is not responding
- **Reachable but uncached** — server is up but tools haven't been cached yet

The result is a misleading UI where dead test servers look identical to healthy production servers.

### Key Semantic Distinction: `status` vs Health

- **`status`** (`active`/`disabled`) is an **admin config state** — whether the server is enabled for use
- **`last_test_status`** (`ok`/`offline`/`error`/`null`) is **runtime reachability** — whether the server responded to the last probe

These must not be visually conflated. The status pill shows config state; the health/tools column shows reachability and discovery state.

## Scope

### In Scope (Phase 1 — this plan)
- Frontend `MCPServer` type updated to include health fields
- Replace `? tools` badge with honest state-aware rendering
- Distinguish `status` (config) from health (runtime) visually
- Fix empty state: distinguish "load failed" from "truly empty"
- Surface health detail (last error, last checked time) in row subtitle or expanded view
- Comprehensive UI tests for each health state

### Out of Scope (Phase 2 — follow-on)
- Filter chips (Active / Offline / Not Scanned)
- Bulk delete UI and API endpoint
- Stale test-server cleanup actions
- Scheduled background health checks
- Automatic server deregistration
- Server grouping/tagging

### Already Done
- Health metadata schema and DB columns (migration 000046)
- `Store.UpdateHealth()` persists test results
- `HandleTestConnection` writes health on success/failure
- `Store.List()` and `Store.GetByID()` return health fields
- Integration test fixtures already have `t.Cleanup` for DB rows

## Approach

**Chosen:** Frontend-only consumption of existing backend health fields
**Why:** The backend already does everything needed — the schema exists, the API returns health data, the test button persists results. The only gap is that the frontend ignores all of it. This approach requires zero backend changes and is the shortest path to removing `? tools`.
**Alternatives considered:** Adding a dedicated health summary endpoint (unnecessary — List already returns everything), background health polling (Phase 2 concern, not needed for honest rendering).

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:**
  - `web/src/api/mcp.ts` — TypeScript API client. `MCPServer` interface maps to Go's `MCPServerDefinition` JSON serialization.
  - `web/src/components/admin/MCPServerManager.tsx` — Main component. Uses PatternFly `DataList`, `Badge`, `Label`, `Spinner`.
  - `internal/mcpctrl/handler.go:241-250` — `HandleList` returns `{servers: [...]}` with full health fields.
  - `pkg/models/mcp.go:30-34` — Go struct with `json:"last_tested_at,omitempty"` etc.

- **Conventions:**
  - PatternFly 6 design tokens for colors (`var(--pf-t--global--...)`).
  - `useAlerts()` for user-facing notifications.
  - `renderWithAuth()` helper for test rendering.
  - Vitest + React Testing Library for frontend tests.

- **Key files:**
  - `web/src/api/mcp.ts` — API types and client (modify `MCPServer` interface)
  - `web/src/components/admin/MCPServerManager.tsx` — Main component (modify rendering)
  - `web/src/components/admin/MCPServerManager.test.tsx` — Tests (expand significantly)

- **Gotchas:**
  - `server.last_test_status` will be `null`/`undefined` for servers never tested — this is the "Not scanned" state, NOT an error.
  - `server.last_discovered_tool_count` can be `0` (server responded but has no tools) or `null` (never tested) — these are different states.
  - The existing `tools` Map state in the component holds *expanded-row tool details* fetched on toggle — it's unrelated to the tool count from health metadata. Don't confuse them.
  - The existing `{tools.get(server.id)?.length ?? '?'} tools` uses client-side tool cache, not the DB-persisted count. Replace it with `server.last_discovered_tool_count`.

- **Domain context:**
  - `status` = admin toggle (active means "this server is enabled for workspace assignment")
  - `last_test_status` = what happened when someone clicked "Test" (ok/offline/error)
  - Both are independent: a server can be `active` but `offline` (enabled but unreachable), or `disabled` but `ok` (reachable but turned off by admin).

## Runtime Environment

- **Start command:** `make dev` (Go backend) + `cd web && npm run dev` (Vite frontend)
- **Port:** Backend `:8080`, Frontend `:5173` (proxied)
- **Health check:** `GET /health`

## Assumptions

- Backend `HandleList` already returns health fields in JSON — supported by `pkg/models/mcp.go:30-34` JSON tags and `internal/mcpctrl/store.go:65-89` SELECT query — Tasks 1-4 depend on this
- `handleTestConnection` already persists health on both success and failure — supported by `internal/mcpctrl/handler.go:383-389` — Task 2 depends on this (Test button already works; we just need to re-render)
- PatternFly `Label` component supports `color` prop with values `green`, `red`, `orange`, `grey`, `blue` — Task 2 depends on this
- Null `last_test_status` means "never tested", not "error" — supported by `models.MCPServerDefinition` using pointer types — Tasks 2, 5 depend on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Backend doesn't actually serialize null health fields | Low | High | Verify by hitting `GET /mcp/servers` on running instance before starting frontend work |
| PatternFly Label color values don't include all needed colors | Low | Medium | Check PF6 docs; fall back to `style` prop or custom CSS variable |
| Relative time display ("2m ago") needs a library | Low | Low | Use simple inline helper — no external dependency needed |

## Goal Verification

### Truths

1. No server in the MCP list ever shows "? tools" — every server shows one of: "Not scanned", "N tools", "Offline", or "Error"
2. A server that has never been tested shows "Not scanned" in gray
3. A server tested successfully shows "N tools" in blue with "checked Xm ago" subtitle
4. A server that failed testing shows "Offline" in red with the error message
5. When the server list fails to load, the UI shows an error state with retry — not "No MCP servers configured"
6. The `status` pill (active/disabled) and health indicator are visually separate columns
7. TS-001 through TS-005 pass end-to-end

### Artifacts

- `web/src/api/mcp.ts` — MCPServer interface with health fields
- `web/src/components/admin/MCPServerManager.tsx` — Health-aware rendering
- `web/src/components/admin/MCPServerManager.test.tsx` — Tests for each health state

## E2E Test Scenarios

### TS-001: Server with No Health Data Shows "Not Scanned"
**Priority:** Critical
**Preconditions:** At least one MCP server exists that has never been tested (null health fields)
**Mapped Tasks:** Task 1, Task 2

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to admin MCP servers page | Server list loads |
| 2 | Find a server that has never been tested | Row visible |
| 3 | Read the health/tools column for that server | Shows "Not scanned" in gray — NOT "? tools" |
| 4 | Read the status column | Shows "active" in green (config state, independent of health) |

### TS-002: Server Tested Successfully Shows Tool Count
**Priority:** Critical
**Preconditions:** At least one MCP server exists with endpoint reachable
**Mapped Tasks:** Task 2, Task 4

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to admin MCP servers page | Server list loads |
| 2 | Click "Test" button on a reachable server | Button shows loading state |
| 3 | Wait for test to complete | Success alert shown |
| 4 | Read the health/tools column | Shows "N tools" in blue |
| 5 | Read the subtitle or expanded area | Shows "checked just now" or relative time |

### TS-003: Server Test Failure Shows Offline State
**Priority:** Critical
**Preconditions:** At least one MCP server exists with unreachable endpoint
**Mapped Tasks:** Task 2, Task 4

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to admin MCP servers page | Server list loads |
| 2 | Click "Test" on an unreachable server | Button shows loading state |
| 3 | Wait for test to fail | Failure alert shown |
| 4 | Read the health/tools column | Shows "Offline" in red |
| 5 | Read the subtitle or expanded area | Shows error message (e.g., "connection refused") |

### TS-004: Empty State vs Error State
**Priority:** High
**Preconditions:** Logged in as admin
**Mapped Tasks:** Task 3

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to admin MCP servers page with no servers | Shows "No MCP servers configured" with Add Server guidance |
| 2 | Simulate API failure (network error) | Shows error message with "Retry" button |
| 3 | Click "Retry" | Attempts to reload servers |

### TS-005: Status Pill Independent of Health
**Priority:** High
**Preconditions:** Server exists that is active but offline (tested and failed)
**Mapped Tasks:** Task 2

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to admin MCP servers page | Server list loads |
| 2 | Find server that is active but offline | Row visible |
| 3 | Read status column | Shows "active" in green |
| 4 | Read health column | Shows "Offline" in red |
| 5 | Verify they are visually distinct columns | Status and health are not conflated |

## Progress Tracking

- [x] Task 1: MCPServer type + API client health fields
- [x] Task 2: Health-aware badge rendering
- [x] Task 3: Empty state vs error state fix
- [x] Task 4: Health detail subtitle
- [x] Task 5: Comprehensive UI tests

**Total Tasks:** 5 | **Completed:** 5 | **Remaining:** 0

## Implementation Tasks

### Task 1: Add Health Fields to MCPServer TypeScript Interface

**Objective:** Update the frontend API types so health metadata from the backend is available to components.
**Dependencies:** None
**Mapped Scenarios:** TS-001

**Files:**

- Modify: `web/src/api/mcp.ts`

**Key Decisions / Notes:**

- Add four fields matching the Go JSON serialization at `pkg/models/mcp.go:30-34`:
  - `last_tested_at?: string` (ISO timestamp or null)
  - `last_test_status?: string` (`"ok"` | `"offline"` | `"error"` | null)
  - `last_test_error?: string`
  - `last_discovered_tool_count?: number` (null means never tested; 0 means tested but no tools)
- All fields are optional (nullable in Go → `omitempty` → may be absent from JSON)
- No API client method changes — `listServers()` already returns whatever the backend sends

**Definition of Done:**

- [ ] `MCPServer` interface includes all four health fields
- [ ] TypeScript compiles with no errors
- [ ] No runtime changes (fields are just now typed)

**Verify:**

- `cd web && npx tsc --noEmit`

---

### Task 2: Replace "? tools" Badge with Health-Aware Rendering

**Objective:** Replace the misleading `? tools` badge with honest state rendering based on health metadata. Visually separate `status` (config) from health (runtime).
**Dependencies:** Task 1
**Mapped Scenarios:** TS-001, TS-002, TS-003, TS-005

**Files:**

- Modify: `web/src/components/admin/MCPServerManager.tsx`

**Key Decisions / Notes:**

- Replace `<Badge>{tools.get(server.id)?.length ?? '?'} tools</Badge>` (line 181) with a function that reads `server.last_test_status` and `server.last_discovered_tool_count`:

  | `last_test_status` | `last_discovered_tool_count` | Render |
  |---|---|---|
  | `null`/`undefined` | any | `<Label color="grey">Not scanned</Label>` |
  | `"ok"` | `N > 1` | `<Badge isRead={false}>{N} tools</Badge>` (blue) |
  | `"ok"` | `1` | `<Badge isRead={false}>1 tool</Badge>` (blue, singular) |
  | `"ok"` | `0` | `<Label color="grey">0 tools</Label>` |
  | `"ok"` | `null`/`undefined` | `<Label color="grey">Healthy</Label>` (defensive fallback) |
  | `"offline"` | any | `<Label color="red">Offline</Label>` |
  | `"error"` | any | `<Label color="orange">Error</Label>` |

- The `status` column stays as-is (line 178-179): `<Label color={server.status === 'active' ? 'green' : 'grey'}>{server.status}</Label>`
- After a successful Test Connection, call `loadServers()` to refresh health data (already happens at line 90)
- Remove the dependency on `tools` Map for the badge column. **Do NOT remove the `tools` state or `setTools`** — the Map is still used by the expanded-row `DataListContent` (line 194-201) which fetches and displays per-server tool details on toggle. Only the badge column changes data source.
- Use singular "tool" when count is 1, plural "tools" otherwise

**Definition of Done:**

- [ ] No server shows "? tools" in any state
- [ ] "Not scanned" renders for servers with null health fields
- [ ] "N tools" renders for servers with `last_test_status === "ok"` and known count
- [ ] "Offline" renders in red for servers with `last_test_status === "offline"`
- [ ] "Error" renders in orange for servers with `last_test_status === "error"`
- [ ] Status pill and health indicator are in separate cells (not conflated)

**Verify:**

- `cd web && npx tsc --noEmit`
- `cd web && npx vitest run --reporter=verbose`

---

### Task 3: Fix Empty State — Distinguish Load Failure from Empty List

**Objective:** The component currently shows "No MCP servers configured" when `servers.length === 0` regardless of whether the API call succeeded or failed. Add error state tracking.
**Dependencies:** None (independent of Tasks 1-2)
**Mapped Scenarios:** TS-004

**Files:**

- Modify: `web/src/components/admin/MCPServerManager.tsx`

**Key Decisions / Notes:**

- Add `loadError` state (`useState<string | null>(null)`)
- In `loadServers()` catch block (line 42-44): set `loadError` to error message, clear on success
- Conditional render after the DataList:
  - `loadError && servers.length === 0` → Error state with retry button
  - `!loadError && servers.length === 0` → "No MCP servers configured" with guidance
- Follow existing pattern: uses `addAlert` for toast AND sets component state for inline display
- Reference `web/src/components/admin/MCPServerManager.tsx:206` for the current empty state location
- **Stale data behavior:** If a previous successful load populated `servers` and a subsequent refresh fails, the error only shows as a toast (via `addAlert`), not inline — because `servers.length > 0` (stale data still rendered). This is acceptable: the user sees stale server data plus a toast warning. The inline error state only appears when `servers` is empty AND load failed (first load failure or all servers deleted).

**Definition of Done:**

- [ ] Failed API load shows error message with Retry button (not "No MCP servers configured")
- [ ] Successful empty load shows "No MCP servers configured" with Add Server guidance
- [ ] Retry button calls `loadServers()` and clears error on success
- [ ] Error state clears when a subsequent load succeeds

**Verify:**

- `cd web && npx vitest run --reporter=verbose`

---

### Task 4: Surface Health Detail in Row Subtitle

**Objective:** Show last-checked time and error details so admins get context without clicking Test again.
**Dependencies:** Task 1, Task 2
**Mapped Scenarios:** TS-002, TS-003

**Files:**

- Modify: `web/src/components/admin/MCPServerManager.tsx`

**Key Decisions / Notes:**

- Add a subtitle line below or beside the health badge showing:
  - For `ok`: `"checked 2m ago"` (relative time from `last_tested_at`)
  - For `offline`/`error`: `"connection refused · checked 1h ago"` (error + relative time)
  - For not scanned: no subtitle (or "never tested")
- Relative time helper: simple inline function using `Date.now() - new Date(server.last_tested_at).getTime()`. Outputs "just now", "Xm ago", "Xh ago", "Xd ago". No external library needed.
- Place subtitle in the same DataListCell as the health badge, styled with `fontSize: '0.85em'` and subtle text color (matches existing description style at line 171)

**Definition of Done:**

- [ ] Servers with `last_test_status === "ok"` show relative time since last check
- [ ] Servers with `last_test_status === "offline"` or `"error"` show error message + relative time
- [ ] Relative time is human-readable ("2m ago", "1h ago", "3d ago")
- [ ] Not-scanned servers show no time subtitle

**Verify:**

- `cd web && npx vitest run --reporter=verbose`

---

### Task 5: Comprehensive UI Tests for Health States

**Objective:** Expand the thin test suite to cover all health rendering states and the empty/error distinction.
**Dependencies:** Tasks 1-4
**Mapped Scenarios:** TS-001 through TS-005

**Files:**

- Modify: `web/src/components/admin/MCPServerManager.test.tsx`

**Key Decisions / Notes:**

- Current tests only verify "renders server list" and "shows add server button" — too thin
- **Pre-existing mock gap:** The existing mock module omits `getAllowedHosts`. Add `getAllowedHosts: vi.fn().mockResolvedValue({ env_hosts: [], dynamic_hosts: [] })` to the vi.mock block — without it, `loadAllowedHosts()` relies on a silent catch and will produce unhandled promise rejection noise in test output.
- Add test cases for each health state by varying the mock return from `mcpApi.listServers`:

  | Test Case | Mock Data | Expected |
  |---|---|---|
  | Server never tested | `last_test_status: undefined` | "Not scanned" visible |
  | Server ok with tools | `last_test_status: "ok", last_discovered_tool_count: 5` | "5 tools" visible |
  | Server ok with 1 tool | `last_test_status: "ok", last_discovered_tool_count: 1` | "1 tool" visible (singular) |
  | Server ok with zero tools | `last_test_status: "ok", last_discovered_tool_count: 0` | "0 tools" visible |
  | Server offline | `last_test_status: "offline", last_test_error: "connection refused"` | "Offline" visible, error text visible |
  | Server error | `last_test_status: "error", last_test_error: "TLS handshake failed"` | "Error" visible |
  | Empty list (success) | `[]` | "No MCP servers configured" visible |
  | Load failure | `listServers` rejects | Error state with Retry visible, NOT "No MCP servers configured" |
  | Relative time display | `last_tested_at: <recent ISO>` | "checked Xm ago" visible |

- Use `vi.fn().mockResolvedValueOnce()` to vary mock data per test
- Follow existing pattern: `renderWithAuth(<MCPServerManager />)` + `screen.findByText()`

**Definition of Done:**

- [ ] Tests exist for: not scanned, ok with count, ok with zero, offline, error, empty success, load failure, relative time
- [ ] All tests pass
- [ ] No test depends on another test's state

**Verify:**

- `cd web && npx vitest run --reporter=verbose`

## Deferred Ideas (Phase 2)

- **Filter chips** (Active / Offline / Not Scanned) — backend `?status=` query param + frontend chip rendering
- **Bulk delete** — `POST /mcp/servers/bulk-delete` with `{ids: [...]}`, checkbox selection UI
- **Stale test-server cleanup** — admin action to purge `test-mcp-*` rows offline > N days
- **Background health checks** — periodic probe on a schedule, not just on-demand
- **Automatic deregistration** — remove servers unreachable for > N days

## E2E Results

| Scenario | Priority | Result | Fix Attempts | Notes |
|----------|----------|--------|--------------|-------|
| TS-001   | Critical | PASS   | 0            | Never-tested servers show "Not scanned" — confirmed on ~90 `test-mcp-*` rows |
| TS-002   | Critical | NOT_VERIFIED | 0       | No server with `last_test_status=ok` in DB — unit tests cover this path |
| TS-003   | Critical | PASS   | 0            | "Test E2E MCP" shows "Offline" with "connection refused · checked 2h ago" |
| TS-004   | High     | NOT_VERIFIED | 0       | Empty/error states require DB manipulation — unit tests cover both paths |
| TS-005   | High     | PASS   | 0            | Status "active" and health "Offline" render in separate columns |

## Open Questions

None — Phase 1 scope is well-defined and all backend support exists.
