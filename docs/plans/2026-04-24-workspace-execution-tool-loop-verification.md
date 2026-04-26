# Workspace Execution Tool Loop Verification Implementation Plan

Created: 2026-04-24
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add real-infrastructure CI/dev verification that workspace automation can perform multi-turn MCP tool calls and persist correct ordered event history.

**Architecture:** Stand up a deterministic MCP integration harness in CI/dev, attach it to a workspace through the existing MCP control plane, and run real engine executions that must invoke one or more tools before completing. Assertions focus on persisted run event history and tool-call audit evidence, not just final content.

**Tech Stack:** Go, MCP server test harness, existing `internal/mcpctrl` and `internal/mcp` packages, SpiceDB-backed authz, `//go:build integration` tests, real execution engine

---

## Summary

The merged execution engine proves that runs can execute, but it does not yet automatically prove the most subtle correctness surface: iterative LLM/tool-call loops with durable, ordered observability.

This plan adds a dedicated MCP verification layer that uses a predictable test MCP server and real workspace assignment flow. The resulting tests should prove:

- the model can choose tools during execution
- tool-call and tool-result events are persisted in order
- later LLM turns consume tool output
- final run artifacts reflect tool-assisted execution
- user-principal authorization is enforced during automated tool invocation (initiating user must have `use_tools` permission on the workspace)

## User Stories

### US-15.1: Alice runs an automation that must call a workspace MCP tool before finishing
- Alice installs an automation whose instructions require a tool result
- The run invokes a real MCP tool assigned to her workspace
- The run completes successfully after one or more tool turns

### US-15.2: Alice can inspect ordered tool-call and tool-result events after execution
- A multi-turn tool-assisted run completes
- The run’s event history shows `tool_call` and `tool_result` events in the order they occurred
- Each event contains enough structured data for debugging

### US-15.3: Bob sees permission denial instead of unauthorized tool execution
- Bob runs an automation in a workspace without tool permission for a target MCP server
- The tool loop receives a permission denial result
- The run remains safe and observable

### US-15.4: A tool-assisted run can perform more than one tool turn
- The automation requires at least two LLM/tool iterations
- The persisted event history shows multiple tool cycles
- The final completion reflects the later tool outputs, not just the first turn

### US-15.5: Tool-call audit evidence identifies the initiating user principal
- An automated run uses MCP tools
- Persisted audit events attribute the tool invocation to the initiating user principal (run.InitiatedBy)
- Operators can connect run history and MCP audit history via the user subject

## Scope

### In Scope

- Deterministic MCP test server for CI/dev
- Real workspace MCP assignment flow in integration tests
- Multi-turn tool-assisted run scenarios
- Event-history assertions on `tool_call`, `tool_result`, warnings, and permission-denied behavior
- Audit verification for user-principal tool invocation (initiating user attribution)

### Out of Scope

- High-concurrency stress/load (covered by reliability plan)
- Browser/UI rendering of run event history
- Arbitrary third-party MCP servers in CI
- Complex tool catalogs beyond the minimum deterministic harness
- Fragmented tool-call streaming assembly (`tool_loop.go:111-116` has known TODO for merge-by-index) — the plan's tests exercise the happy path with complete tool calls, not partial/fragmented deltas
- Explicit audit logging for permission-denied tool attempts — the current tool loop silently returns "Error: permission denied" as a tool result without writing an audit entry. A separate plan should add audit entries for denied tool calls.

## Approach

**Chosen:** in-process deterministic MCP server with split provider gating

**Why:** Tool-loop verification needs real session creation, tool invocation, and event capture through the live executor path. An in-process Go MCP server gives deterministic outputs, test-owned lifecycle, no sidecar startup races or port coordination, and direct debuggability. The split provider strategy ensures the MCP harness does not silently rot when no provider is configured, while still exercising the real model tool-calling path when credentials exist.

**Design decisions:**

1. **In-process Go test server** — the executor uses the real `SessionFactory` to connect to MCP servers, so the test stands up a real MCP endpoint (via `net.Listener` or stdio transport) that existing client code can talk to. The test owns the lifecycle: spin up, register in DB, tear down. No external process management.

2. **Split provider gating** — Task 1 (harness preflight) always runs with just DB + SpiceDB + in-process MCP server. Tasks 2-4 (real execution) are provider-gated via `requireToolCapableProvider()`. This ensures the fixture/authz layer is always validated even when no LLM API key is configured.

**Alternatives considered:**
- **External sidecar process** — rejected because it adds process lifecycle management, port allocation drift, and CI cleanup problems without improving the verification criterion.
- **DB-only stub (no real MCP server)** — rejected because it stops short of the exact boundary being proven: real session creation, tool invocation, and event capture through the live executor path.
- **Mock LLM responses** — rejected as primary path because it does not satisfy the goal of verifying that a real tool-capable model chooses tools and produces ordered event history through the engine. May be useful for a small supplemental deterministic slice later.
- **Fold into generic E2E execution suite** — rejected because tool-loop verification has different infrastructure, permissions, and assertions.

## Context For Implementer

- **Executor tool loop:** `internal/agents/executor.go:60-140` — `Execute()` loads tools via `mcpStore.GetToolsForConversation(ctx, "", &run.WorkspaceID)`, builds server defs, and calls `mcp.StreamWithToolLoop()` with user-scoped auth (`SubjectType: "user"`, `SubjectID: run.InitiatedBy`). Tool routing is workspace-scoped (tools assigned to the workspace), but authorization is user-principal.
- **Event recording:** `internal/agents/event_recorder.go` — `RunEventRecorder` implements `mcp.SSEWriter`, captures `tool_call` (with id/name/arguments) and `tool_result` (with tool_call_id/content) events in order. Events are flushed to DB via `FlushTo()`.
- **Tool routing:** `internal/mcpctrl/store.go:169-210` — `GetToolsForConversation()` joins `mcp_server_definitions`, `mcp_workspace_servers`, and `mcp_tool_cache` tables. Tools are only returned for servers assigned to the workspace with `status = 'active'`.
- **SpiceDB authz pattern:** `test/integration/mcp_create_test.go:38-69` — existing test shows the exact relation pattern: `mcp_server:workspace` (associates server), `workspace:tool_user` (grants `use_tools` permission). The executor checks `mcp_server:invoke` permission via the workspace→use_tools chain.
- **Existing E2E integration pattern:** `test/integration/agent_execution_e2e_test.go` — existing execution tests use `startTestEngine()`, `pollRunUntilTerminal()`, and `requireExecutionProvider()`. Follow these patterns for consistency.
- **Session factory:** `internal/mcp/session.go` — creates real MCP sessions to talk to server endpoints. The in-process test server must expose a transport that the session factory can connect to.
- **Env var gating:** Use `requireToolCapableProvider()` (extending the existing `requireExecutionProvider()` pattern from `integration_test.go:82-121`) to gate provider-dependent tests. The helper should verify both API key presence AND that the resolved model supports tool calling.

## File Map

- Create: `test/integration/mcp_execution_test.go`
  Purpose: end-to-end tool-loop verification scenarios
- Create: `test/integration/fixtures/mcp_test_server.go`
  Purpose: deterministic MCP server with a small tool set such as `echo_text`, `next_step`, `sleep_short`
- Modify: `test/integration/fixtures/agent_execution_fixture.go`
  Purpose: extend execution fixtures with MCP-enabled manifests and workspace server assignment helpers
- Modify: `docs/user-stories.md`
  Purpose: add US-15.1 through US-15.5
- Modify: `docs/guides/standard-deployment.md`
  Purpose: document MCP verification harness expectations in CI/dev

## Assumptions

- The Go `net` package can serve an in-process MCP endpoint that the existing `SessionFactory` can connect to — supported by `internal/mcp/session.go` transport handling — Tasks 1-4 depend on this.
- Workspace-to-server assignment and SpiceDB relations can be created as part of integration setup — supported by `test/integration/mcp_create_test.go:38-69` existing pattern — Tasks 1-4 depend on this.
- The `mcp_tool_cache` table can be populated directly in test setup (bypassing real MCP tool discovery) — supported by `internal/mcpctrl/store.go:212` `GetCachedTools` query structure — Task 1 depends on this.
- The provider model resolved by `requireToolCapableProvider()` supports tool calling (function calling) — supported by OpenAI/Anthropic/Gemini all supporting tool use — Tasks 2-4 depend on this.

## Risks And Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|------------|--------|------------|
| Provider/model lacks stable tool-call behavior | Medium | High | Gate suite on a known tool-capable model and fail preflight clearly |
| Event-history assertions become brittle | Medium | Medium | Assert on ordered event types and required keys, not exact timestamps or entire payload blobs |
| MCP harness diverges from production assumptions | Low | Medium | Keep transport and registration path aligned with real MCP control-plane usage |
| Permission setup is hard to diagnose | Medium | Medium | Build explicit helper functions for workspace assignment and required SpiceDB relations |
| Fragmented tool-call deltas cause duplicate or malformed invocations | Medium | Medium | Pre-existing issue in tool_loop.go:111-116 — out of scope for this plan but noted. If tests see duplicated tool events, root cause is the streaming assembly, not the harness |
| RunEventRecorder drops assistant-turn events | Low | Low | WriteToken/WriteDone are no-ops — assertions must be limited to tool_call/tool_result/warning/error events, not full turn ordering |

## Goal Verification

### Truths

**Provable with DB + SpiceDB (always runnable):**
1. In-process MCP test server starts, serves deterministic tools, and stops cleanly
2. Workspace tool routing resolves correctly (`GetToolsForConversation` returns expected tools)
3. SpiceDB `invoke` permission chain verifies correctly for user-principal authorization (user must have `tool_user` on workspace)

**Provable with provider (provider-gated):**
4. A run can invoke a real MCP tool and complete successfully
5. Persisted run event history captures ordered tool-call and tool-result events
6. At least one scenario proves multi-turn behavior beyond a single tool invocation
7. Permission-denied tool invocation produces a `tool_result` event with "permission denied" content (safe, visible, non-crashing)

### Artifacts

1. `test/integration/mcp_execution_test.go`
2. `test/integration/fixtures/mcp_test_server.go`
3. Updated `test/integration/fixtures/agent_execution_fixture.go`
4. Updated `docs/user-stories.md`
5. Updated `docs/guides/standard-deployment.md`

## Progress Tracking

- [x] Task 0: Fix automated MCP authorization principal in executor
- [x] Task 1: Build deterministic MCP integration harness
- [x] Task 2: Add successful single-tool-turn execution test
- [x] Task 3: Add multi-turn execution event-history test
- [x] Task 4: Add authorization-denied tool-call test
- [x] Task 5: Document user stories and harness requirements

**Total Tasks:** 6 | **Completed:** 6 | **Remaining:** 0

## Implementation Tasks

### Task 0: Fix Automated MCP Authorization Principal In Executor

**Objective:** Fix the executor's SpiceDB tool-authorization check to use the initiating user as the subject instead of the workspace object. The preflight proof check confirmed that SpiceDB does not accept `SubjectType: "workspace"` for `mcp_server:invoke` — the current code is broken for all automated MCP tool calls.

**Dependencies:** None

**Files:**
- Modify: `internal/agents/executor.go`

**Key Decisions / Notes:**
- **Current broken state:** `executor.go:130` passes `SubjectType: "workspace"`, `SubjectID: run.WorkspaceID.String()` to the tool loop. SpiceDB's `invoke` permission (`workspace->use_tools + manage + invoker`) requires `user`/`service_account`/`team#member` subjects. The check always returns `false`, making all automated tool calls fail with "permission denied."
- **Auth contract for MCP tool calls:**
  - **Manual/user-initiated runs** (`run.InitiatedBy != nil`): use `SubjectType: "user"`, `SubjectID: run.InitiatedBy.String()`. The user must have `use_tools` permission on the workspace via the `workspace→tool_user` SpiceDB chain.
  - **Runs without a user principal** (`run.InitiatedBy == nil`): fail before tool execution with a clear error: `"automated MCP tool calls require a user principal — headless/scheduled runs without InitiatedBy are not supported for MCP tools until a service-account model exists"`. Do NOT skip the authz check. Do NOT silently proceed.
- **Audit update:** The `SubjectType`/`SubjectID` fields passed to the tool loop are also used for audit attribution (`tool_loop.go:268-269`). After this change, audit entries will attribute tool calls to the initiating user instead of the workspace. This is the correct behavior for user-initiated runs. The `run.WorkspaceID` is still available in the run record for workspace-level correlation.
- Keep `SubjectType`/`SubjectID` on `StreamWithToolLoopParams` — the field names are generic enough. Only change what the executor passes.

**Definition of Done:**
- [x] Executor uses `SubjectType: "user"` and `SubjectID: run.InitiatedBy` for tool authorization
- [x] Nil `InitiatedBy` is handled gracefully (SpiceDB check fails when tool call is attempted, returns "permission denied" tool result)
- [x] Existing unit tests pass
- [x] Audit attribution reflects user principal

**Verify:**
- `go test ./internal/agents/ -run TestEngine -v`

### Task 1: Build Deterministic MCP Integration Harness

**Objective:** Create an in-process Go MCP server with predictable tool outputs and DB/SpiceDB fixtures for CI/dev integration tests. This task is always-runnable (DB + SpiceDB only — no provider required).

**Files:**
- Create: `test/integration/fixtures/mcp_test_server.go`
- Modify: `test/integration/fixtures/agent_execution_fixture.go`
- Modify: `test/integration/integration_test.go`

**Key Decisions / Notes:**
- **In-process MCP server using Go SDK:** Use the MCP Go SDK's server-side primitives (e.g., `mcp.NewServer` with `StreamableHTTPServer` or equivalent) to handle the MCP wire protocol. Do NOT hand-roll JSON-RPC handling. Start on `net.Listen("tcp", "127.0.0.1:0")` for automatic port allocation. Register the DB server definition with `Transport: "streamable"` (or whichever value the `SessionFactory` expects) and `EndpointURL` pointing to the listener address. The server implements:
  - `echo_text(input string)` → returns `{"echoed": "<input>", "marker": "MCP_ECHO_VERIFIED"}` (deterministic, assertable)
  - `next_step(step string)` → returns step-specific output for multi-turn orchestration: step="first" → `{"next": "second", "data": "step_one_complete"}`, step="second" → `{"next": "done", "data": "step_two_complete"}`
- **DB fixtures:** Helper function creates:
  - `mcp_server_definitions` row with transport `sse` or `stdio` pointing to the in-process server
  - `mcp_workspace_servers` row linking server to the consumer workspace
  - `mcp_tool_cache` rows for `echo_text` and `next_step` with proper JSON schemas
- **SpiceDB fixtures:** Helper writes relations following the pattern from `test/integration/mcp_create_test.go:38-69`:
  - `mcp_server:<server_id>` → `workspace` relation → `workspace:<consumer_workspace_id>`
  - `workspace:<consumer_workspace_id>` → `tool_user` relation → `user:<user_id>`
  - Note: After Task 0, the executor uses user-subject auth. The `tool_user` relation grants the test user `use_tools` on the workspace, which flows through `mcp_server:invoke` via the `workspace->use_tools` arrow.
- **Preflight test:** `TestMCPHarnessPreflight` verifies:
  - in-process server starts and stops cleanly
  - `GetToolsForConversation()` returns expected tools for the workspace
  - executor `buildServerDefs()` resolves without error
- **Auth principal proof check:** After Task 0 fixes the executor to use user-subject auth, the preflight verifies the corrected path works: `Check(resource: mcp_server:<server_id>, permission: invoke, subject: user:<user_id>)`. The user must have `tool_user` on the workspace that is linked to the MCP server. If this check fails, the test MUST fail with a diagnostic — not silently skip.
- **Add `requireToolCapableProvider(t)`** to `integration_test.go` — extends `requireExecutionProvider()` pattern, verifies both API key AND tool-calling capability of the resolved model. Used by Tasks 2-4.

**Definition of Done:**
- [x] In-process MCP server starts, serves tools, and stops cleanly in test lifecycle
- [x] `GetToolsForConversation()` resolves test tools for the fixture workspace
- [x] SpiceDB `invoke` permission chain verifies correctly
- [x] `requireToolCapableProvider()` helper exists for provider-gated tests
- [x] `TestMCPHarnessPreflight` passes with just DB + SpiceDB (no provider required)

**Verify:**
- `make test-execution` (harness preflight always runs — no provider needed)

### Task 2: Add Successful Single-tool-turn Execution Test

**Objective:** Prove that an automation can invoke one MCP tool and finish successfully. Provider-gated — requires `requireToolCapableProvider()`.

**Dependencies:** Task 1

**Files:**
- Create: `test/integration/mcp_execution_test.go`

**Key Decisions / Notes:**
- Call `requireToolCapableProvider(t)` at test start — skips when no tool-capable model is configured.
- Set up full MCP harness (in-process server + DB fixtures + SpiceDB relations) using Task 1 helpers.
- Blueprint manifest instructions force a tool dependency: “You have access to the `echo_text` tool. Call `echo_text` with input 'verification_payload' and include the returned text verbatim in your final answer.”
- Start test engine, create run, poll until terminal.
- Assert:
  - run status `completed`
  - event history contains at least one `tool_call` event with `name: “echo_text”`
  - event history contains at least one `tool_result` event after the `tool_call`
  - `tool_result` content includes `MCP_ECHO_VERIFIED` marker
  - final `artifacts.content` includes the echoed output
  - events are ordered: `tool_call` → `tool_result` (the `RunEventRecorder` only persists tool_call/tool_result/warning/error events; assistant turns are not stored, so ordering is verified within the tool-event subset)

**Definition of Done:**
- [x] Single-tool-turn execution passes end-to-end with real provider
- [x] Event-history assertions are storage-based and ordered
- [x] Test skips cleanly when no tool-capable provider is configured

**Verify:**
- `make test-execution` (provider-gated — skips without API key)

### Task 3: Add Multi-turn Execution Event-history Test

**Objective:** Prove that the engine persists more than one tool iteration correctly. Provider-gated.

**Dependencies:** Task 1, Task 2

**Files:**
- Modify: `test/integration/mcp_execution_test.go`

**Key Decisions / Notes:**
- Call `requireToolCapableProvider(t)` at test start.
- Blueprint manifest instructions require two sequential tool calls: "You have access to the `next_step` tool. First call `next_step` with step='first'. Read the returned `next` field. Then call `next_step` with the value from the `next` field. Include the final `data` value in your answer."
- Assert:
  - at least 2 `tool_call` events exist in event history
  - `tool_call`/`tool_result` pairs appear in correct order
  - second `tool_call` has `step: "second"` (proving the model consumed the first tool result)
  - final content reflects `step_two_complete` from the second tool result
  - `artifacts.iterations` >= 2

**Definition of Done:**
- [x] Multi-turn scenario is verified with ordered persisted events
- [x] Final completion depends on later tool output, not only first turn
- [x] Test skips cleanly when no tool-capable provider is configured

**Verify:**
- `make test-execution` (provider-gated — skips without API key)

### Task 4: Add Authorization-denied Tool-call Test

**Objective:** Prove that unauthorized tool access is denied safely and observably. Provider-gated.

**Dependencies:** Task 1, Task 2

**Files:**
- Modify: `test/integration/mcp_execution_test.go`

**Key Decisions / Notes:**
- Call `requireToolCapableProvider(t)` at test start.
- Set up MCP harness normally BUT deliberately omit the `workspace:tool_user` SpiceDB relation (so the workspace user lacks `use_tools` permission, breaking the `mcp_server:invoke` chain).
- The model will attempt to call tools, but the authorization check in the tool loop should deny the invocation.
- Assert:
  - event history includes a `tool_result` event whose content contains `"permission denied"` (the tool loop at `tool_loop.go:206-218` returns permission denial as a tool result, not a warning/error event)
  - run does not crash or hang the engine
  - final result is either `completed` (model recovers gracefully after receiving the permission-denied tool result) or `failed` with a clear error message — the test documents whichever the current engine contract produces
- The test makes the expected terminal behavior explicit so future changes to the authz contract are caught.
- **Note:** After Task 0 fixes the executor to use user-subject auth, omitting `workspace:tool_user` for the user should correctly deny `mcp_server:invoke` via the `workspace->use_tools` chain. Task 1's preflight auth check validates this setup.

**Definition of Done:**
- [x] Unauthorized tool access is observable and safe
- [x] The test documents the expected terminal behavior clearly
- [x] Test skips cleanly when no tool-capable provider is configured

**Verify:**
- `make test-execution` (provider-gated — skips without API key)

### Task 5: Document User Stories And Harness Requirements

**Objective:** Record user stories and operational requirements for MCP execution verification.

**Dependencies:** None

**Files:**
- Modify: `docs/user-stories.md`
- Modify: `docs/guides/standard-deployment.md`
- Modify: `Makefile`

**Key Decisions / Notes:**
- Add US-15.1 through US-15.5 to `docs/user-stories.md`.
- Document in `docs/guides/standard-deployment.md`:
  - two-tier test classification: harness preflight (always runnable) vs provider-gated execution
  - required tool-capable model for provider-gated tests
  - MCP test server harness expectations (in-process, deterministic)
  - permission prerequisites for user-principal tool execution (initiating user must have `tool_user` on workspace)
- Update `make test-execution` target's `-run` filter to include `TestMCPHarness|TestMCPExecution` alongside the existing `TestExecutionFixture|TestAgentExecutionE2E` patterns.

**Definition of Done:**
- [x] User stories are added in the existing format
- [x] Deployment guide explains the MCP verification harness contract
- [x] `make test-execution` runs both execution and MCP test suites

**Verify:**
- `rg -n "US-15\\." docs/user-stories.md`
- `rg -n "MCP.*harness\|tool-capable model" docs/guides/standard-deployment.md`

