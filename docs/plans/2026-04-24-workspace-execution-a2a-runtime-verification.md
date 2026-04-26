# Workspace Execution A2A Runtime Verification Implementation Plan

Created: 2026-04-24
Status: PENDING
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add real-infrastructure CI/dev verification that workspace automation can invoke a published workspace interface over the A2A boundary and persist correct request/response/audit evidence.

**Architecture:** Build a minimal synchronous A2A runtime path on top of the existing interface and Agent Card foundation. Stand up a deterministic in-process A2A peer in integration tests, resolve a published interface to its A2A runtime endpoint, invoke it from an automation execution, and assert durable run state, artifacts, and audit evidence. Keep this path separate from MCP tool execution rather than forcing A2A through the MCP tool loop.

**Tech Stack:** Go, existing `internal/agents` interface model, A2A Agent Card + runtime HTTP endpoints, SpiceDB-backed authz, `//go:build integration` tests, real execution engine

---

## Summary

The repo currently has meaningful A2A discovery support but not meaningful A2A runtime execution coverage.

What exists today:

- workspace interfaces as first-class entities
- A2A Agent Card projection and discovery endpoint
- interface lifecycle coverage in `test/e2e/interfaces_test.go`

What does **not** exist today:

- execution-time A2A invocation from one automation to another interface
- engine/runtime abstractions for A2A peer calls
- durable verification of A2A request/response behavior
- authz/audit verification for runtime A2A invocation

This plan closes that gap with a narrow foundation:

- synchronous request/response A2A invocation only
- deterministic peer harness in CI/dev
- integration tests that prove execution correctness through the live engine

## User Stories

### US-16.1: Alice runs an automation that must call a published remote agent interface before finishing
- Alice installs an automation whose instructions require a response from another workspace interface
- The run invokes a real A2A runtime endpoint for that interface
- The run completes successfully using the remote response

### US-16.2: Alice can correlate run history with A2A request/response evidence
- A run performs an A2A call during execution
- Persisted execution history and audit records show the call target and outcome
- Operators can debug which remote interface was invoked and what terminal response was returned

### US-16.3: Bob is denied when attempting to invoke an interface he cannot access
- Bob runs an automation against an interface outside his visibility or invocation policy
- The engine fails safely before or during the A2A call with a clear denial
- The run remains observable and does not hang

### US-16.4: Alice sees timeout/failure behavior when the remote A2A peer is slow or unhealthy
- A remote interface stalls or returns an error
- The local run fails or times out according to the engine contract
- The terminal state and evidence are persisted durably

### US-16.5: Runtime invocation stays aligned with published interface metadata
- A run targets a published interface discovered via existing workspace interface records
- The invocation uses the interface contract and endpoint metadata, not an ad hoc side channel
- Discovery and runtime do not drift apart silently

## Scope

### In Scope

- Minimal synchronous A2A runtime invocation path for execution
- Deterministic in-process A2A peer harness for CI/dev
- Integration tests for success, denial, and remote failure/timeout
- Durable run artifact/event assertions for A2A-assisted execution
- Audit verification for A2A runtime invocation
- Validation that runtime resolution uses existing interface records and published metadata

### Out of Scope

- Full A2A task lifecycle semantics beyond synchronous request/response
- Push notifications, callbacks, or long-running remote tasks
- Browser/UI rendering of A2A execution history
- Arbitrary third-party A2A peers in CI
- Streaming A2A invocation
- Cross-organization discovery/catalog work beyond the existing interface/discovery feature
- Generic “A2A as MCP tool” shims

## Approach

**Chosen:** separate A2A runtime adapter with split provider gating

**Why:** The current ToolLoop is explicitly MCP-oriented. It routes through `mcpctrl`, creates MCP sessions, and persists MCP-specific `tool_call` / `tool_result` evidence. A2A is a different boundary: published interfaces, Agent Cards, and runtime invocation against peer endpoints. Forcing A2A through the MCP tool loop would blur protocol boundaries and produce the wrong observability model.

**Design decisions:**

1. **Separate runtime path, not MCP reuse** — implement a small A2A invocation adapter in the execution layer instead of pretending remote interfaces are MCP servers.
2. **Synchronous foundation first** — support one request/response invocation mode first. Async task polling and streaming are follow-on work.
3. **In-process deterministic peer** — start a test-owned A2A peer in integration tests using real HTTP endpoints and predictable responses.
4. **Split provider gating** — harness and resolution tests run with DB + SpiceDB only; live execution tests remain provider-gated like the MCP plan.

**Alternatives considered:**

- **Treat A2A peers as MCP tools** — rejected because it collapses two different protocols into one execution abstraction and muddies auth/audit semantics.
- **External sidecar A2A peer** — rejected because it adds process management complexity without improving the criterion being proven.
- **Mock remote responses only** — rejected as primary path because it would not prove real runtime resolution, transport, or persistence.
- **Discovery-only verification** — rejected because discovery is already covered and does not prove execution.

## Context For Implementer

- **Current A2A support:** `internal/agents/a2a.go` projects `WorkspaceInterface` records into Agent Cards; `internal/agents/discovery.go` serves public discovery.
- **Existing A2A coverage:** `internal/agents/a2a_test.go` covers projection; `test/e2e/interfaces_test.go` covers interface lifecycle and discovery exposure.
- **Execution engine:** `internal/agents/executor.go` drives automation execution today. MCP integrations are wired through `internal/mcp/tool_loop.go`, but no analogous A2A runtime abstraction exists yet.
- **Interface records:** `internal/agents/store_interfaces.go` is the existing source of truth for published callable boundaries.
- **Auth model:** reuse the same workspace/interface visibility and invocation policy decisions already established for interfaces; do not invent a parallel visibility source. **Security principle: A2A runtime invocation MUST NOT escalate privileges beyond the initiating user.** This matches the shipped MCP execution model — automated runs execute under the initiating user's authority (SubjectType="user", SubjectID=run.InitiatedBy), not under workspace-level or service-account-level escalated permissions. The runtime mechanism may differ from MCP (A2A is not MCP), but the security invariant holds: no privilege escalation beyond the principal who started the run. If a different security model is required, it must be deliberately designed, documented, and approved before implementation.
- **Audit pattern:** follow the same audit and run-evidence conventions used by the execution engine and MCP integration path, but record A2A-specific resource identifiers rather than MCP server IDs.

## Goal Verification

### Truths

1. A run can invoke a published remote workspace interface through a real A2A runtime endpoint
2. The invocation path resolves from existing interface metadata rather than test-only wiring
3. Successful A2A invocation produces durable run artifacts that reflect the remote response
4. Authorization/visibility denial is enforced and observable
5. Remote timeout or failure produces a durable terminal run state
6. Audit evidence identifies the invoked interface and calling principal
7. Discovery metadata and runtime invocation target remain consistent

### Artifacts

1. `internal/agents/a2a_runtime.go`
2. `internal/agents/a2a_runtime_test.go`
3. `test/integration/a2a_execution_test.go`
4. `test/integration/fixtures/a2a_test_server.go`
5. Updated `test/integration/fixtures/agent_execution_fixture.go`
6. Updated `docs/user-stories.md`
7. Updated `docs/guides/standard-deployment.md`

## Progress Tracking

- [ ] Task 1: Define A2A runtime invocation contract and executor integration point
- [ ] Task 2: Build deterministic A2A integration harness
- [ ] Task 3: Add successful synchronous A2A execution test
- [ ] Task 4: Add authorization-denied A2A invocation test
- [ ] Task 5: Add remote timeout/failure execution test
- [ ] Task 6: Document user stories and harness requirements

**Total Tasks:** 6 | **Completed:** 0 | **Remaining:** 6

## Implementation Tasks

### Task 1: Define A2A Runtime Invocation Contract And Executor Integration Point

**Objective:** Introduce the minimal runtime abstraction needed for execution-time A2A calls, without conflating it with MCP tooling.

**Dependencies:** None

**Files:**
- Create: `internal/agents/a2a_runtime.go`
- Modify: `internal/agents/executor.go`
- Modify: `internal/agents/a2a_runtime_test.go`

**Key Decisions / Notes:**
- Add a small runtime client/adapter in `internal/agents` for invoking a published interface by endpoint + contract metadata.
- Keep the abstraction execution-oriented, not discovery-oriented:
  - resolve target interface metadata
  - build request payload
  - perform synchronous HTTP invocation
  - return normalized response/error to the executor
- The initial contract should support only `sync` invocation mode.
- If a run references an interface with `async` or `stream` mode, fail fast with a clear unsupported-mode error.
- Persist enough structured evidence to correlate:
  - target interface ID/slug/workspace
  - request correlation ID
  - terminal response or error classification
- Do not route through `internal/mcp`.

**Definition of Done:**
- [ ] A minimal A2A runtime adapter exists for synchronous invocation
- [ ] Executor has a clear integration point for A2A calls
- [ ] Unsupported invocation modes fail explicitly
- [ ] Unit tests cover success, unsupported mode, and transport error mapping

**Verify:**
- `go test ./internal/agents/ -run 'TestA2ARuntime|TestExecutor' -v`

### Task 2: Build Deterministic A2A Integration Harness

**Objective:** Create an in-process A2A peer and fixture graph that validate runtime resolution and auth prerequisites without requiring an LLM provider.

**Dependencies:** Task 1

**Files:**
- Create: `test/integration/fixtures/a2a_test_server.go`
- Modify: `test/integration/fixtures/agent_execution_fixture.go`
- Modify: `test/integration/integration_test.go`

**Key Decisions / Notes:**
- Start an in-process HTTP server on `127.0.0.1:0` that exposes:
  - deterministic Agent Card response
  - deterministic synchronous invocation endpoint
  - configurable delay/error modes for failure-path tests
- Extend fixture creation to produce:
  - publisher workspace with active public or org-visible interface
  - consumer workspace with installed automation that targets that interface
  - any required visibility/auth relationships for the caller principal
- Add a preflight test `TestA2AHarnessPreflight` that verifies:
  - interface metadata resolves to the runtime endpoint
  - allowed caller principal passes the interface visibility/invocation checks
  - denied caller principal fails the same checks
  - the test peer starts and stops cleanly
- Add `requireA2AProvider(t)` only if the runtime design still depends on an LLM to choose or consume the remote call in Tasks 3-5. If the runtime path is deterministic and executor-driven, keep Task 2 entirely non-provider.

**Definition of Done:**
- [ ] In-process A2A peer starts and stops cleanly
- [ ] Interface/runtime fixture graph resolves in integration tests
- [ ] Preflight proves allowed and denied auth paths
- [ ] Harness is runnable in CI/dev without provider credentials where possible

**Verify:**
- `make test-execution` (A2A harness preflight always runs)

### Task 3: Add Successful Synchronous A2A Execution Test

**Objective:** Prove that an automation can invoke a real A2A peer and complete successfully using the returned result.

**Dependencies:** Task 1, Task 2

**Files:**
- Create: `test/integration/a2a_execution_test.go`

**Key Decisions / Notes:**
- If the executor path still uses the LLM to decide or shape the invocation, gate this test with `requireA2AProvider(t)`.
- Otherwise, keep the scenario deterministic and non-provider.
- Use a fixture where the remote interface returns a known payload such as:
  - `{"status":"ok","result":"A2A_VERIFIED","source":"peer-agent"}`
- Assert:
  - run status `completed`
  - final artifacts include the remote result marker
  - persisted execution evidence includes target interface identity
  - audit trail includes an A2A invocation record

**Definition of Done:**
- [ ] Successful A2A invocation passes end-to-end
- [ ] Final run output reflects the remote response
- [ ] Runtime evidence is storage-based, not only in-memory

**Verify:**
- `make test-execution`

### Task 4: Add Authorization-denied A2A Invocation Test

**Objective:** Prove that the engine safely blocks invocation of an interface the caller cannot access.

**Dependencies:** Task 1, Task 2

**Files:**
- Modify: `test/integration/a2a_execution_test.go`

**Key Decisions / Notes:**
- Construct the same fixture graph as Task 3 but omit or alter the relationship that grants the caller access to the target interface.
- Assert:
  - run does not hang
  - terminal state is explicit (`failed`, unless implementation chooses a different documented contract)
  - persisted error/evidence indicates authorization or visibility denial
  - no successful remote invocation audit entry is emitted

**Definition of Done:**
- [ ] Denial path is safe, explicit, and durable
- [ ] Test documents the expected terminal contract clearly
- [ ] Authz failure is distinguishable from transport failure

**Verify:**
- `make test-execution`

### Task 5: Add Remote Timeout/failure Execution Test

**Objective:** Prove that a slow or unhealthy A2A peer produces correct timeout/failure behavior in the local run.

**Dependencies:** Task 1, Task 2

**Files:**
- Modify: `test/integration/a2a_execution_test.go`

**Key Decisions / Notes:**
- Configure the in-process A2A peer to:
  - delay beyond the executor timeout budget, or
  - return a deterministic server error
- Assert:
  - local run reaches terminal `failed` state
  - persisted error classification distinguishes timeout from remote server error
  - artifacts/event history preserve enough evidence for diagnosis
  - retries are not silently invented unless explicitly designed

**Definition of Done:**
- [ ] Timeout path is durably verified
- [ ] Remote-error path is durably verified
- [ ] Terminal behavior matches the documented engine contract

**Verify:**
- `make test-execution`

### Task 6: Document User Stories And Harness Requirements

**Objective:** Record the runtime A2A verification stories and CI/dev requirements.

**Dependencies:** None

**Files:**
- Modify: `docs/user-stories.md`
- Modify: `docs/guides/standard-deployment.md`
- Modify: `Makefile`

**Key Decisions / Notes:**
- Add `US-16.1` through `US-16.5` to `docs/user-stories.md`.
- Document in `docs/guides/standard-deployment.md`:
  - distinction between A2A discovery and A2A runtime invocation
  - deterministic in-process A2A peer harness expectations
  - auth/visibility prerequisites for runtime invocation tests
  - whether provider credentials are required for the execution slice
- Update `make test-execution` to include `TestA2AHarness|TestA2AExecution` alongside existing execution verification suites.

**Definition of Done:**
- [ ] User stories are added in the existing format
- [ ] Deployment guide explains the A2A runtime verification contract
- [ ] `make test-execution` runs the A2A verification suite

**Verify:**
- `rg -n "US-16\\." docs/user-stories.md`
- `rg -n "A2A runtime|A2A peer|A2A invocation" docs/guides/standard-deployment.md`
