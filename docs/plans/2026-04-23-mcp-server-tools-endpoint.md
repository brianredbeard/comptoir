# MCP Server Tools Endpoint + @ Tool Picker

Created: 2026-04-23
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 2
Worktree: No
Type: Feature

## Summary

**Goal:** Add missing `GET /mcp/servers/{id}/tools` backend endpoint, fix latent column name bug in `GetToolsForConversation`, introduce `@` trigger for MCP tools (separate from `#` documents), fix picker viewport clamping, update help text and OpenAPI spec, rebuild embedded dist.

**Architecture:** Backend adds a store method + handler for per-server tool listing from `mcp_tool_cache`. Frontend creates a dedicated `ToolPicker` component with `@` trigger, reverts MCP tool mixing from `DocumentPicker`/`#`, and fixes positioning edge cases.

**Tech Stack:** Go (backend), React/TypeScript/PatternFly (frontend), Vitest (tests)

## Scope

### In Scope

- Backend: `GET /mcp/servers/{id}/tools` endpoint (store + handler + route + tests + OpenAPI spec)
- Backend: Fix column name mismatch in `GetToolsForConversation` query
- Frontend: Revert MCP tool mixing from `#`/DocumentPicker — keep `#` for documents only (workspace-gated)
- Frontend: New `@` trigger + `ToolPicker` component for MCP tools
- Frontend: Fix viewport clamping (left can go negative, maxHeight minimum too high)
- Frontend: ToolPicker tests + ChatInput trigger integration tests
- Frontend: HelpPage + inline tooltip updates for `@` capability
- Rebuild `web/dist` → copy to `internal/assets/dist/`

### Out of Scope

- Startup tool cache population / MCP health checking (separate plan)
- MCP server `healthz`/`readyz` endpoint probing

## Design Decisions

### D1. Authorization for GET /mcp/servers/{id}/tools

This endpoint returns cached tool metadata (names, descriptions, input schemas) for a specific server. It's admin-facing — the admin UI calls it when expanding a server row.

**Decision:** Require authentication only (PrincipalFromContext check → 401 if nil). No workspace or resource permission check. Rationale: tool metadata is non-sensitive catalog information (tool names, descriptions, input schemas). Note: `HandleGet` currently has no auth check at all; `HandleInvoke` checks `mcp_server:invoke` (resource permission, not workspace). This new endpoint explicitly adds authentication to prevent anonymous access, without requiring resource-level or workspace-level permission.

### D2. @ behavior without workspace

**Decision:** `@` is workspace-gated, same as `#`. The ChatInput trigger only activates when `workspaceId` is present. Without a workspace, typing `@` does nothing — no API call, no picker.

## Approach

**Chosen:** Separate `@` trigger with dedicated ToolPicker component, workspace-gated.

**Why:** Clean semantic separation: `/` = prompt commands, `#` = document context, `@` = tool capabilities. All workspace-dependent triggers (`#`, `@`) are gated on `workspaceId`. `/` works globally.

## Context for Implementer

- **Backend pattern:** Follow `HandleGet`/`HandleList` in `internal/mcpctrl/handler.go` — parse chi URL param, query store, return JSON.
- **Store pattern:** `GetToolsForConversation` at `store.go:169` queries `mcp_tool_cache` — the new per-server method is simpler (no workspace join).
- **Frontend MCP API:** `web/src/api/mcp.ts:61` — `listTools(id)` already exists, calls `GET /mcp/servers/${id}/tools`, expects `{ tools: MCPTool[] | null }`.
- **Table schema:** `mcp_tool_cache` (migration 000026) — columns: `id`, `server_id`, `tool_name`, `description`, `input_schema`, `is_enabled`, `cached_at`.
- **Column bug:** `GetToolsForConversation` references `tc.tool_description` and `tc.tool_input_schema` but actual columns are `description` and `input_schema`.
- **OpenAPI spec:** `internal/platform/openapi/spec.go:50-52` — add new route entry.
- **Help page:** `web/src/pages/HelpPage.tsx:118-119` — documents `/` and `#` triggers, needs `@`.
- **Inline tooltip:** `web/src/components/ChatInput.tsx:529` — `HelpPopover` description mentions `/` and `#`, needs `@`.
- **Embedded dist:** `internal/assets/assets.go` embeds `all:dist`. Build with `cd web && npm run build`, copy to `internal/assets/dist/`.
- **ChatInput.tsx was modified:** `HelpTooltip` renamed to `HelpPopover` — use `HelpPopover` in all references.

## Runtime Environment

- **Frontend dev:** `cd web && npm run dev` (port 3000, proxies API to 8080)
- **Backend:** `go run ./cmd/server/` (port 8080)
- **Rebuild dist:** `cd web && npm run build && cp -r dist/ ../internal/assets/dist/`

## Assumptions

- `mcp_tool_cache` table is populated by the test connection flow — supported by `000026` migration and `mcpApi.testConnection` — Task 1 depends on this
- Frontend `mcpApi.listTools(id)` already matches the response shape we'll return — supported by `web/src/api/mcp.ts:61-63` — Task 1 depends on this
- `@` trigger has no existing conflict in ChatInput — Task 3 depends on this
- `HelpTooltip` has been renamed to `HelpPopover` in the current source — all tasks must use `HelpPopover`

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| `mcp_tool_cache` is empty for servers that haven't been tested | High | Low | Frontend handles empty tool list gracefully; "Test" button populates cache |
| Reverting DocumentPicker tool mixing leaves stale code | Low | Medium | Clean revert: remove tools prop, revert to documents-only text, update tests |

## Goal Verification

### Truths

1. `GET /mcp/servers/{id}/tools` returns cached tools for a server
2. `GET /mcp/servers/{id}/tools` returns 404 for nonexistent server
3. Admin MCP page: expanding a server row loads tools without error
4. `@` in chat input (with workspace) opens ToolPicker with MCP tools
5. `@` in chat input (without workspace) does nothing — no picker
6. `#` in chat input opens DocumentPicker with documents only (no tools, workspace-gated)
7. Picker positioning: no scrollbar, no off-screen rendering
8. HelpPage documents all three triggers: `/`, `#`, `@`
9. OpenAPI spec includes `/mcp/servers/{id}/tools`

### Artifacts

1. `internal/mcpctrl/store.go` — `GetCachedTools` method, column fix
2. `internal/mcpctrl/handler.go` — `HandleListServerTools` handler + route
3. `internal/mcpctrl/handler_test.go` — endpoint tests
4. `internal/platform/openapi/spec.go` — new route entry
5. `pkg/models/mcp_tool.go` — `MCPCachedTool` model
6. `web/src/components/ToolPicker.tsx` — new `@` trigger picker
7. `web/src/components/ToolPicker.test.tsx` — ToolPicker tests
8. `web/src/components/ChatInput.tsx` — `@` trigger, viewport fix, help text
9. `web/src/components/ChatInput.test.tsx` — trigger integration tests
10. `web/src/components/DocumentPicker.tsx` — reverted to documents-only
11. `web/src/components/DocumentPicker.test.tsx` — reverted test expectations
12. `web/src/pages/HelpPage.tsx` — `@` documentation
13. `internal/assets/dist/` — rebuilt frontend artifacts

## E2E Test Scenarios

### TS-001: Admin MCP Tool Expansion
**Priority:** Critical
**Preconditions:** Logged in as admin, MCP server "forgejo" exists with cached tools
**Mapped Tasks:** Task 1

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Navigate to /admin, click MCP Servers | MCP server list visible |
| 2 | Click expand arrow on forgejo server | Tool list loads without error — shows tool names |

### TS-002: @ Tool Picker in Chat
**Priority:** High
**Preconditions:** Logged in, in a workspace chat conversation
**Mapped Tasks:** Task 3

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Type `@` in chat input | ToolPicker appears above input with MCP tools |
| 2 | Type `@for` to filter | Only tools matching "for" shown |
| 3 | Click a tool | `@tool_name ` inserted into input, picker closes |

## Progress Tracking

- [x] Task 1: Backend GET /mcp/servers/{id}/tools endpoint + column fix + OpenAPI
- [x] Task 2: Revert DocumentPicker to documents-only
- [x] Task 3: Create @ trigger + ToolPicker component + help text
- [x] Task 4: Fix viewport clamping
- [x] Task 5: Tests (ToolPicker + ChatInput trigger integration)
- [x] Task 6: Rebuild embedded dist

**Total Tasks:** 6 | **Completed:** 6 | **Remaining:** 0

## Implementation Tasks

### Task 1: Backend GET /mcp/servers/{id}/tools Endpoint + Column Fix + OpenAPI

**Objective:** Add per-server tool listing endpoint, fix latent column name bug, update OpenAPI spec.
**Dependencies:** None

**Files:**

- Modify: `internal/mcpctrl/store.go` — add `GetCachedTools(ctx, serverID)`, fix column names in `GetToolsForConversation`
- Modify: `internal/mcpctrl/handler.go` — add `HandleListServerTools`, add `GetCachedTools` to `StoreInterface`, register route
- Modify: `internal/mcpctrl/handler_test.go` — add tests, update mock store, extend route registration test
- Modify: `internal/platform/openapi/spec.go` — add `/mcp/servers/{id}/tools` entry
- Create: `pkg/models/mcp_tool.go` — `MCPCachedTool` model struct

**Key Decisions / Notes:**

- New store method `GetCachedTools(ctx, serverID uuid.UUID) ([]MCPCachedTool, error)`: queries `SELECT tool_name, description, input_schema, is_enabled, cached_at FROM mcp_tool_cache WHERE server_id = $1 ORDER BY tool_name`.
- `MCPCachedTool` model: `ToolName string json:"tool_name"`, `Description string json:"description"`, `InputSchema json.RawMessage json:"input_schema"`, `IsEnabled bool json:"is_enabled"`, `CachedAt time.Time json:"cached_at"`.
- Handler `HandleListServerTools`: parse `{id}` from chi, require auth (PrincipalFromContext → 401 if nil), call `store.GetByID` first to verify server exists (404 if not), then `store.GetCachedTools`, return `{"tools": [...]}`.
- Route: `r.Get("/mcp/servers/{id}/tools", h.HandleListServerTools)`.
- Column fix: `tc.tool_description` → `tc.description`, `tc.tool_input_schema` → `tc.input_schema`.
- OpenAPI: add `"/mcp/servers/{id}/tools": pathItem("GET", "List cached tools for MCP server", "mcp", 200)`.

**Definition of Done:**

- [ ] All tests pass
- [ ] GET /mcp/servers/{id}/tools returns tool list
- [ ] GET /mcp/servers/{id}/tools returns 401 for unauthenticated
- [ ] GET /mcp/servers/{id}/tools returns 404 for missing server
- [ ] Column names fixed in GetToolsForConversation
- [ ] OpenAPI spec includes new route
- [ ] `go test ./internal/mcpctrl/ -v` passes

**Verify:**

- `go test ./internal/mcpctrl/ -run TestHandleListServerTools -v`
- `go vet ./internal/mcpctrl/`

---

### Task 2: Revert DocumentPicker to Documents-Only

**Objective:** Remove MCP tool mixing from `#`/DocumentPicker — keep `#` for documents only, workspace-gated.
**Dependencies:** None

**Files:**

- Modify: `web/src/components/DocumentPicker.tsx` — remove `tools` prop, `onSelectTool` prop, `MenuGroup` import, tool filtering/rendering. Revert empty state text. Remove `AvailableTool` import.
- Modify: `web/src/components/DocumentPicker.test.tsx` — revert test expectations to documents-only text
- Modify: `web/src/components/ChatInput.tsx` — remove `cachedTools` state, `handleToolSelect`, MCP tool fetch from `#` handler, `tools`/`onSelectTool` props from DocumentPicker. Restore `workspaceId &&` gate on `#` trigger.

**Key Decisions / Notes:**

- DocumentPicker loading text: `"Loading documents..."` (was `"Loading..."`).
- DocumentPicker empty: `"No documents in this workspace"` when docs array is empty, `"No matching documents"` when filter produces no results.
- `#` trigger: restore `workspaceId &&` gate — `#` only works in workspace context.
- Remove `AvailableTool` and `mcpApi` imports from ChatInput (re-added in Task 3 for `@`).
- Remove `cachedTools` from useCallback dependency array.

**Definition of Done:**

- [ ] DocumentPicker has no tools prop
- [ ] `#` only triggers in workspace context
- [ ] DocumentPicker tests pass with original text expectations
- [ ] `npm test -- --run src/components/DocumentPicker.test.tsx` passes

**Verify:**

- `npm test -- --run src/components/DocumentPicker.test.tsx`

---

### Task 3: Create @ Trigger + ToolPicker Component + Help Text

**Objective:** Add `@` trigger in ChatInput for MCP tools (workspace-gated) with a dedicated ToolPicker component. Update help page and inline tooltip.
**Dependencies:** Task 2 (DocumentPicker reverted)

**Files:**

- Create: `web/src/components/ToolPicker.tsx` — new component
- Modify: `web/src/components/ChatInput.tsx` — add `@` trigger logic, state, handler, update placeholder + HelpPopover tooltip
- Modify: `web/src/pages/HelpPage.tsx` — add `@` trigger documentation

**Key Decisions / Notes:**

- `ToolPicker` props: `filterText: string`, `tools: AvailableTool[] | null`, `onSelect: (tool: AvailableTool) => void`, `position: { top: number; left: number; maxHeight?: number }`.
- ToolPicker styling: same fixed-position pattern as SlashCommandPicker.
- ChatInput `@` trigger: detect `@` in content (similar to `#` — use `lastIndexOf`). **Workspace-gated:** only activate when `workspaceId` is present. Parse `afterAt` as filter text. Fetch tools via `mcpApi.listAvailableTools(workspaceId)` once (cache in `cachedTools` state).
- `handleToolSelect`: replace `@filter` text with `@tool_name ` (trailing space).
- Placeholder: `'Type a message... (/ for prompts, # for docs, @ for tools, Enter to send)'`.
- HelpPopover tooltip at ChatInput.tsx:529: update description to include `@ for tools`.
- HelpPage.tsx: add `<li><strong>@</strong> (at): Open MCP tool picker to reference available tools</li>` after the `#` entry. Add keyboard shortcut entry in the shortcuts section.

**Definition of Done:**

- [ ] `@` opens ToolPicker above input (workspace context only)
- [ ] `@` without workspace does nothing
- [ ] Typing after `@` filters tools
- [ ] Selecting a tool inserts `@tool_name ` into input
- [ ] Escape closes ToolPicker
- [ ] HelpPage documents `@` trigger
- [ ] HelpPopover tooltip includes `@`
- [ ] Build succeeds (`npm run build`)

**Verify:**

- `npm run build`

---

### Task 4: Fix Viewport Clamping

**Objective:** Fix picker positioning edge cases on small screens.
**Dependencies:** Task 3

**Files:**

- Modify: `web/src/components/ChatInput.tsx` — viewport clamping fixes for all three picker position calculations

**Key Decisions / Notes:**

- Viewport left clamp: `Math.max(0, Math.min(rect.left, window.innerWidth - 320))` — prevents negative left on narrow viewports.
- Viewport maxHeight: `Math.max(0, Math.min(320, availableAbove))` — clamps to 0 not 120. On extremely short viewports the picker simply doesn't appear (no off-screen rendering).
- Apply same clamping to all three pickers: slash, doc, tool.

**Definition of Done:**

- [ ] Left position never negative
- [ ] maxHeight never exceeds available space above textarea
- [ ] Build succeeds

**Verify:**

- `npm run build`

---

### Task 5: Tests (ToolPicker + ChatInput Trigger Integration)

**Objective:** Add ToolPicker unit tests and ChatInput trigger integration tests covering all three picker triggers.
**Dependencies:** Task 3

**Files:**

- Create: `web/src/components/ToolPicker.test.tsx`
- Modify: `web/src/components/ChatInput.test.tsx` — add trigger integration tests

**Key Decisions / Notes:**

- **ToolPicker tests:** loading state (tools === null), empty state (tools = []), renders tool list, filters by name/description, calls onSelect with correct tool.
- **ChatInput trigger tests:**
  - `/` at position 0 shows slash picker (existing behavior, verify)
  - `#` with workspace shows doc picker
  - `#` without workspace does NOT show doc picker
  - `@` with workspace shows tool picker
  - `@` without workspace does NOT show tool picker
  - Escape key closes active picker
  - Tool selection replaces `@filter` with `@tool_name `
- ChatInput tests need mock for `mcpApi.listAvailableTools` and `documentsApi.list` — use `vi.mock`.

**Definition of Done:**

- [ ] ToolPicker tests pass
- [ ] ChatInput trigger tests cover `/`, `#`, `@` activation and workspace gating
- [ ] All picker tests pass: `npm test -- --run src/components/DocumentPicker.test.tsx src/components/SlashCommandPicker.test.tsx src/components/ToolPicker.test.tsx`
- [ ] Full test suite passes: `npm test -- --run`

**Verify:**

- `npm test -- --run`

---

### Task 6: Rebuild Embedded Dist

**Objective:** Rebuild frontend and copy to `internal/assets/dist/` so the embedded server serves current code.
**Dependencies:** Tasks 1-5

**Files:**

- Modify: `internal/assets/dist/` — rebuilt artifacts

**Key Decisions / Notes:**

- `cd web && npm run build`
- `rm -rf ../internal/assets/dist/ && cp -r dist/ ../internal/assets/dist/`
- Verify: `go build ./cmd/server/` succeeds with new embedded dist.

**Definition of Done:**

- [ ] `internal/assets/dist/index.html` references current JS/CSS hashes
- [ ] `go build ./cmd/server/` succeeds
- [ ] Full Go test suite passes

**Verify:**

- `go build ./cmd/server/`
- `go test ./... -count=1 2>&1 | tail -5`

---

## Open Questions

None — all design decisions resolved.
