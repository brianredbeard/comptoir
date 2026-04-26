# Workspace Execution Reliability Verification Implementation Plan

Created: 2026-04-24
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add automated CI/dev verification for timeout, cancellation, recovery, and bounded-concurrency correctness of the workspace execution engine under realistic load.

**Architecture:** Build a stress-oriented integration suite using real server/engine bootstraps, deterministic slow fixtures, and timing-tolerant polling assertions. The suite should exercise concurrency, cancellation, timeout, and restart-recovery semantics through durable run state rather than unstable log timing.

**Tech Stack:** Go, real execution engine, integration-tagged tests, deterministic slow fixtures, optional MCP slow-tool harness, PostgreSQL, real provider infrastructure in CI/dev

---

## Summary

The execution engine is merged and functionally verified, but the most failure-prone behavior is timing-sensitive: worker pool saturation, timeout enforcement, cancellation propagation, and restart recovery.

This plan adds a dedicated reliability verification slice with real infrastructure and controlled slow scenarios. The tests should verify not just that individual code paths exist, but that the final durable states under load are correct and repeatable.

This plan intentionally builds on the MCP tool-loop verification work but does not subsume two deferred hardening items from that slice:

- fragmented tool-call streaming assembly remains a separate protocol-hardening follow-on and should be addressed before calling MCP execution fully production-hardened
- audit logging for permission-denied MCP tool attempts remains a separate audit-completeness follow-on and is not considered proven by the reliability scenarios here

## User Stories

### US-16.1: Alice triggers several runs and the engine respects worker-pool bounds
- Multiple runnable installs are triggered at once
- The engine claims only as many runs as it can dispatch safely
- No claimed run is stranded without execution ownership

### US-16.2: Alice cancels a long-running run and sees it stop cleanly
- A run enters active execution
- Alice cancels it while it is in flight
- The final run state is `cancelled`
- No later failure/completion transition corrupts the state

### US-16.3: Bob sees a slow run fail with timeout rather than hanging forever
- A run exceeds the execution timeout budget
- The engine transitions it to `failed`
- The stored error message explains the timeout

### US-16.4: An interrupted server recovers orphaned running runs on restart
- The process stops after marking runs `running`
- On restart, the engine fails stale orphaned runs
- Operators are not left with indefinite `running` rows

### US-16.5: Alice can reason about run outcomes under contention
- Under concurrent execution load, completed, failed, and cancelled runs all end in durable, mutually consistent states
- No duplicate completion or invalid terminal transitions occur

## Scope

### In Scope

- Bounded-concurrency integration verification
- Long-running/cancellable fixture scenarios
- Timeout verification through real engine execution
- Restart recovery verification for orphaned `running` runs
- Stress-oriented durable-state assertions
- Explicit sequencing notes for MCP follow-on hardening that this plan depends on or intentionally excludes

### Out of Scope

- Clustered multi-instance execution
- Full chaos testing or fault injection beyond single-process interruption
- UI load testing
- Provider throughput benchmarking
- Fixing fragmented MCP tool-call delta assembly itself — this plan may reuse MCP slow-tool fixtures, but the protocol merge-by-index/id hardening belongs to a separate follow-on plan
- Adding audit events for permission-denied MCP tool attempts — reliability tests may assert safe terminal behavior, but audit-completeness work belongs to a separate follow-on plan

## Approach

**Chosen:** deterministic stress-oriented integration tests with timing-tolerant assertions

**Why:** Reliability criteria are about end states under adverse timing, not raw throughput. A small number of well-controlled slow scenarios gives better confidence than large-volume random load, while still exercising the real engine architecture.

**Alternatives considered:**
- **Pure code review only** — rejected because timing bugs regress easily and need automated verification.
- **Massive load benchmark suite** — rejected because it adds cost and flake before the core correctness signals are automated.
- **Unit-test-only race simulation** — rejected because worker-pool, polling, timeout, and restart behavior depend on real persistence and lifecycle interactions.

## Context For Implementer

- Existing engine behavior now includes:
  - capacity-gated claim/dispatch
  - timeout handling
  - cancel notifier integration
  - orphaned-run recovery on startup
- Current tests prove happy-path engine behavior but not realistic timing stress with real infrastructure.
- The MCP harness from the previous plan can be reused for deterministic “slow tool” scenarios.
- Sequencing expectation:
  - First, finish MCP tool-loop verification.
  - Next, harden fragmented tool-call streaming assembly (`tool_loop.go` merge-by-index/id behavior) before treating provider/tool-loop behavior as fully production-hardened under varied model output.
  - Then run this reliability plan for load/timing semantics.
  - Audit logging for permission-denied MCP attempts should be handled in a separate audit-completeness follow-on; this plan does not claim to verify that signal.

## File Map

- Create: `test/integration/agent_execution_reliability_test.go`
  Purpose: stress-oriented execution verification scenarios
- Modify: `test/integration/fixtures/agent_execution_fixture.go`
  Purpose: add helpers for creating multiple runs and long-running manifests
- Modify: `test/integration/fixtures/mcp_test_server.go`
  Purpose: add slow/cancellable tools if the prior plan is implemented first
- Modify: `docs/user-stories.md`
  Purpose: add US-16.1 through US-16.5
- Modify: `docs/guides/standard-deployment.md`
  Purpose: document runtime costs and CI/dev expectations for reliability verification

## Assumptions

- CI/dev can tolerate several slower integration tests with bounded wall-clock time.
- The engine can be started and stopped explicitly in test harnesses.
- Slow scenarios can be induced either through a deterministic MCP tool or a deliberately blocking provider interaction fixture.
- Restart recovery can be tested by manipulating persisted run state and starting a fresh engine instance.

## Risks And Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|------------|--------|------------|
| Timing-based tests become flaky | High | High | Assert via eventual durable state with generous but bounded polling windows |
| Slow scenarios make CI too expensive | Medium | Medium | Keep scenario count small and isolate reliability suite behind integration tag |
| Cancellation semantics differ depending on exact timing | Medium | Medium | Encode allowed terminal outcomes precisely where races are expected and disallow all others |
| Restart recovery is hard to simulate cleanly | Medium | Medium | Test by creating stale `running` rows directly or via controlled partial execution setup |
| Reliability failures are confounded with pre-existing MCP protocol assembly bugs | Medium | High | Treat fragmented tool-call streaming assembly hardening as a prerequisite/follow-on dependency, not a bug to diagnose inside reliability scenarios |
| Operators assume denied MCP attempts are audit-complete because reliability tests pass | Medium | Medium | State explicitly that denied-attempt audit logging is deferred and tracked outside this plan |

## Goal Verification

### Truths

1. Worker-pool capacity and claim gating behave correctly under concurrent run creation
2. Cancellation results in durable `cancelled` terminal state without invalid later transitions
3. Timed-out runs fail durably with timeout-specific messaging
4. Restarted engine instances recover stale `running` runs
5. User stories US-16.1 through US-16.5 are represented in docs and automated tests
6. The plan explicitly documents that fragmented MCP tool-call assembly hardening is a separate prerequisite/follow-on item
7. The plan explicitly documents that audit logging for permission-denied MCP attempts is a separate follow-on item

### Artifacts

1. `test/integration/agent_execution_reliability_test.go`
2. Updated `test/integration/fixtures/agent_execution_fixture.go`
3. Updated `test/integration/fixtures/mcp_test_server.go` if needed
4. Updated `docs/user-stories.md`
5. Updated `docs/guides/standard-deployment.md`

## Progress Tracking

- [x] Task 1: Add bounded-concurrency verification scenario
- [x] Task 2: Add cancellation-in-flight verification scenario
- [x] Task 3: Add timeout verification scenario
- [x] Task 4: Add orphaned-run recovery verification scenario
- [x] Task 5: Document user stories and operational guidance

**Total Tasks:** 5 | **Completed:** 5 | **Remaining:** 0

## Implementation Tasks

### Task 1: Add Bounded-concurrency Verification Scenario

**Objective:** Prove that worker-pool limits and claim gating hold under several concurrent runs.

**Files:**
- Create: `test/integration/agent_execution_reliability_test.go`
- Modify: `test/integration/fixtures/agent_execution_fixture.go`

**Key Decisions / Notes:**
- Create more pending runs than `MaxWorkers`.
- Assert:
  - no stranded `running` rows without eventual terminal outcome
  - total terminal outcomes equal total created runs
  - claim/dispatch behavior is consistent with bounded capacity
- Favor state-based assertions over trying to inspect goroutine timing.

**Definition of Done:**
- [ ] Concurrent-run scenario passes with real engine and DB
- [ ] No run remains indefinitely `running` or `pending` past bounded polling windows without explanation

**Verify:**
- `go test -tags=integration ./test/integration/ -run TestExecutionReliability_BoundedConcurrency -v`

### Task 2: Add Cancellation-in-flight Verification Scenario

**Objective:** Prove that a running execution can be cancelled cleanly under real conditions.

**Files:**
- Modify: `test/integration/agent_execution_reliability_test.go`
- Modify: `test/integration/fixtures/mcp_test_server.go`

**Key Decisions / Notes:**
- Use a deterministic slow fixture, preferably a slow MCP tool such as `sleep_short`.
- Start a run, wait until durable `running`, call cancel API/handler path, then assert:
  - final state `cancelled`
  - no later `failed` or `completed` overwrite
  - event history remains readable and consistent

**Definition of Done:**
- [ ] Cancellation path is exercised through the real notifier/store path
- [ ] Final durable state is `cancelled`

**Verify:**
- `go test -tags=integration ./test/integration/ -run TestExecutionReliability_CancelInFlight -v`

### Task 3: Add Timeout Verification Scenario

**Objective:** Prove that slow executions fail due to timeout rather than hanging.

**Files:**
- Modify: `test/integration/agent_execution_reliability_test.go`

**Key Decisions / Notes:**
- Configure a test-only shorter timeout if needed to keep CI practical.
- Use a deterministic slow operation that exceeds the budget.
- Assert:
  - final state `failed`
  - `error_message` includes timeout semantics
  - no indefinite in-flight state remains

**Definition of Done:**
- [ ] Timeout scenario is deterministic enough for CI/dev
- [ ] Run fails durably with timeout messaging

**Verify:**
- `go test -tags=integration ./test/integration/ -run TestExecutionReliability_Timeout -v`

### Task 4: Add Orphaned-run Recovery Verification Scenario

**Objective:** Prove that a fresh engine instance fails stale orphaned `running` runs on startup.

**Files:**
- Modify: `test/integration/agent_execution_reliability_test.go`

**Key Decisions / Notes:**
- Create or update a run row into stale `running` state with `started_at` older than recovery threshold.
- Start a fresh engine instance.
- Assert:
  - recovery path marks the run `failed`
  - failure message identifies orphaned-restart condition
- This test should not depend on actually crashing the process.

**Definition of Done:**
- [ ] Startup recovery is automatically verified
- [ ] Orphaned `running` rows do not survive engine startup

**Verify:**
- `go test -tags=integration ./test/integration/ -run TestExecutionReliability_RecoverOrphanedRuns -v`

### Task 5: Document User Stories And Operational Guidance

**Objective:** Record reliability user stories and how CI/dev should run the heavier verification slice.

**Files:**
- Modify: `docs/user-stories.md`
- Modify: `docs/guides/standard-deployment.md`

**Key Decisions / Notes:**
- Add US-16.1 through US-16.5.
- Document:
  - expected test duration
  - recommended CI gating
  - when to run reliability verification locally vs in CI
  - that fragmented MCP tool-call streaming assembly hardening should be completed before treating MCP-based reliability failures as actionable engine timing regressions
  - that permission-denied MCP audit logging is not covered by this plan and must be handled in a separate follow-on

**Definition of Done:**
- [ ] User stories are added in the existing format
- [ ] Deployment guide explains cost/latency expectations for this suite

**Verify:**
- `rg -n "US-16\\." docs/user-stories.md`
- `rg -n "reliability verification|timeout|cancellation|orphaned" docs/guides/standard-deployment.md`
