# MCP UI Empty State Fix Plan

Created: 2026-04-24
Author: redbeard@redhat.com
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Bugfix

## Scope

- In scope: `web/src/components/admin/MCPServerManager.tsx`
- In scope: `web/src/components/admin/MCPServerManager.test.tsx`
- Out of scope: broader frontend warnings or failures in unrelated admin components
- Out of scope: backend, integration, and E2E test harness behavior unless it blocks validation of this UI fix

## Summary

**Symptom:** Admin MCP Servers UI shows "No MCP servers configured" both when the server list is genuinely empty AND when loading fails with an error — user cannot distinguish between the two states.
**Trigger:** When `loadServers()` fails (network error, API error), the error is caught and alerted, but `servers` stays `[]`, so the empty-state UI renders identically to a successful-but-empty load.
**Root Cause:** `MCPServerManager.tsx` — original code had a single `{servers.length === 0 && ...}` check with no error state tracking, so both "load failed" and "genuinely empty" showed the same message.

## Investigation

- Original code (committed in `ff28477`, refined in `dfafc58` and `ccffb28`) used a single condition: `{servers.length === 0 && <div>No MCP servers configured</div>}`
- No `loadError` state existed — the catch block only called `addAlert()` (toast), which is ephemeral and doesn't affect the empty-state render
- **Fix already implemented as uncommitted changes** — `loadError` state added, conditional rendering splits error state (with Retry) from empty state (with guidance text)
- Additionally, `renderHealthBadge()` and `formatRelativeTime()` were added for per-server health status display (Not scanned / Offline / Error / OK with tool counts)
- 10 tests written and passing covering: error state with retry, empty state, health badges (Not scanned, Offline, Error, OK), relative time, singular/plural tool counts

## Fix Approach

**Chosen:** Track error state separately and branch rendering
**Why:** Minimal change — one new state variable, clear conditional, no structural refactor needed

**Validation boundary:** This plan verifies the MCP server manager's empty/error-state behavior. Separate test-suite or unrelated component issues should be tracked independently unless they prevent this component from being exercised.

**Files:** `web/src/components/admin/MCPServerManager.tsx` (already modified, uncommitted)
**Tests:** `web/src/components/admin/MCPServerManager.test.tsx` (already written, uncommitted, 10/10 passing)

## Progress

- [x] Task 1: Implement fix + tests (already done — uncommitted local changes)
- [x] Task 2: Verify full suite passes

      **Tasks:** 2 | **Done:** 2

## Tasks

### Task 1: Fix (ALREADY COMPLETE)

**Objective:** Add `loadError` state, conditional render for error vs empty
**Files:** `MCPServerManager.tsx`, `MCPServerManager.test.tsx`
**Status:** Code and tests exist as uncommitted changes. All 10 tests pass.

### Task 2: Verify

**Objective:** Full test suite passes, no regressions from uncommitted changes
**Verify:** `cd web && npx vitest run && npx tsc --noEmit`
