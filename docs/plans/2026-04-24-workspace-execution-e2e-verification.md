# Workspace Execution E2E Verification Implementation Plan

Created: 2026-04-24
Status: VERIFIED
Approved: Yes
Iterations: 1
Worktree: No
Type: Feature

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add real-infrastructure CI/dev verification that a runnable workspace automation can execute end-to-end and persist correct final run state, artifacts, and audit evidence.

**Architecture:** Build a dedicated integration slice around deterministic automation fixtures, real provider/model configuration, and environment-gated test execution. The tests should create blueprints, versions, installs, and runs through the existing API/store layers, then assert on durable run records rather than ephemeral logs.

**Tech Stack:** Go, pgx/v5, existing `internal/agents` package, real LLM provider configuration in CI/dev, `//go:build integration` tests, existing auth/PAT test helpers

---

## Summary

The workspace execution engine is now merged, but the highest-value proof point is still missing: a real installed automation running against live infrastructure and producing artifacts that can be asserted automatically.

This plan closes that gap by adding an integration test harness and fixture layer for a minimal deterministic automation path:

- published blueprint version with simple instructions
- installed into a consumer workspace
- manually triggered run
- engine picks it up and executes through the real provider path
- run reaches terminal success state
- artifacts and audit evidence are asserted from durable storage

The design intentionally avoids broad product E2E UI coverage. The verification surface is backend-first and storage-first, because the correctness criteria are about execution behavior, not presentation.

## User Stories

### US-14.1: Alice triggers a real installed automation and sees a completed run
- Alice has a published blueprint installed in her workspace
- She creates a manual run for that install
- The execution engine claims and executes the run against a real configured LLM provider
- The run transitions from `pending` to `running` to `completed`

### US-14.2: Alice sees durable output artifacts for a completed run
- A real run completes successfully
- The final `agent_runs.artifacts` payload contains model metadata and generated content
- The artifact schema is stable enough for automated assertions

### US-14.3: Bob’s workspace billing and isolation remain local during execution
- Alice publishes a blueprint
- Bob installs it in his own workspace
- Bob triggers a run
- The run is stored under Bob’s workspace and billed to Bob’s workspace, not Alice’s

### US-14.4: An orphaned install version still fails clearly at execution time
- A run exists for an install whose pinned version or install linkage has become invalid
- The engine fails the run gracefully
- The failure is visible in the final run state and error message

### US-14.5: Run execution is auditable after completion
- Alice triggers a manual run
- Audit evidence exists for the run mutation path and execution-side tool/provider activity that the system is designed to emit
- An operator can reconstruct what happened from persisted records

## Scope

### In Scope

- Real-infrastructure integration tests for manual run execution
- Deterministic blueprint/install fixtures for execution verification
- CI/dev environment contract for provider secrets and enabled model selection
- Assertions on persisted run state, artifacts, and audit evidence
- Cross-workspace install/run verification for local billing and workspace ownership
- Negative-path verification for invalid/missing execution context
- [NEW] Self-documenting test execution via Makefile targets and corrected documentation
- [NEW] Demonstrated passage of DB-backed tests with captured evidence

### Out of Scope

- Browser/UI E2E tests for run monitoring
- MCP multi-turn tool-call verification (covered by the next plan)
- High-concurrency, timeout, and cancellation stress behavior (covered by the reliability plan)
- Full billing math or usage pricing verification beyond workspace attribution presence
- Production-only smoke tests outside repo automation

## Approach

**Chosen:** backend integration tests with real provider infrastructure and deterministic automation fixtures

**Why:** The criterion is fundamentally about durable execution correctness. The fastest trustworthy path is to verify state transitions and artifacts from the database/API after a real run completes, using a narrow and repeatable fixture set. This produces stable automated evidence without depending on UI timing or manual smoke procedures.

**Alternatives considered:**
- **Production smoke tests only** — rejected because they are useful but not sufficient for consistent automated verification.
- **Mock-provider integration tests** — rejected as the primary solution because they do not validate the real provider registry, real model routing, or environment wiring that frequently break first.
- **Full Playwright orchestration** — rejected because it adds UI flake without increasing confidence in the core execution criterion.

## Context For Implementer

- Existing merged engine path lives in `internal/agents/engine.go`, `executor.go`, `worker_pool.go`, and `store_runs.go`.
- Existing automation foundation already provides blueprints, versions, installs, runs, schedules, and interfaces.
- Existing integration test patterns live in `test/integration/` and use `//go:build integration`.
- Existing user stories for automation stop at blueprint/install CRUD in `docs/user-stories.md` US-13.1 through US-13.10.
- Real-provider configuration patterns already exist elsewhere in the repo for provider/model enablement and OpenAI-compatible endpoint testing.

## File Map

- Create: `test/integration/agent_execution_e2e_test.go`
  Purpose: real-provider end-to-end execution scenarios
- Create: `test/integration/fixtures/agent_execution_fixture.go`
  Purpose: reusable helper to create workspace, blueprint, version, install, and manual run records
- Modify: `test/integration/integration_test.go`
  Purpose: add environment validation helpers for execution-provider prerequisites
- Modify: `docs/user-stories.md`
  Purpose: add US-14.1 through US-14.5
- Modify: `docs/guides/standard-deployment.md`
  Purpose: document required CI/dev env vars and seed expectations for execution verification; fix test execution instructions
- Modify: `Makefile`
  Purpose: add `test-execution` target for execution-specific integration tests

## Assumptions

- CI/dev environments can provision at least one enabled model provider and one enabled model for integration tests.
- The engine runs in-process in test/server bootstraps just as it does in `main`.
- A deterministic prompt can be designed to assert coarse correctness without relying on exact prose matching.
- PAT/auth test helpers are sufficient to create and query automation resources in integration tests.

## Risks And Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|------------|--------|------------|
| Real LLM output is nondeterministic | High | Medium | Assert on schema, terminal state, non-empty content, and fixture-specific markers instead of exact prose |
| CI provider configuration drifts or is missing | Medium | High | Add explicit environment preflight with skip/fail-fast messaging and required vars documentation |
| Tests run too slowly if they create all fixtures inline | Medium | Medium | Centralize fixture helpers and keep blueprint manifests minimal |
| Engine polling makes tests timing-sensitive | Medium | Medium | Poll durable run state with bounded retries instead of sleeping blindly |

## Goal Verification

### Truths

**Provable now (DB-backed — verified with dev infrastructure):**
1. Fixture layer creates a complete automation graph and validates cross-workspace ownership
2. Invalid execution context fails cleanly and durably (orphaned install → `failed` state)
3. User stories US-14.1 through US-14.5 are represented in docs and test coverage
4. Test documentation and Makefile targets enable correct execution without guesswork

**Conditional (provider-backed — requires CI/dev API key + enabled model):**
5. A real manual run completes successfully against a real provider
6. Completed runs persist non-empty artifacts with stable top-level keys
7. Consumer workspace ownership and billing attribution remain local on cross-workspace installs

### Artifacts

1. `test/integration/agent_execution_e2e_test.go`
2. `test/integration/fixtures/agent_execution_fixture.go`
3. Updated `test/integration/integration_test.go`
4. Updated `docs/user-stories.md`
5. Updated `docs/guides/standard-deployment.md`
6. Updated `Makefile` (new `test-execution` target)

## Stakeholder Feedback (2026-04-24 — Iteration 1)

**Findings:** Plan was marked VERIFIED but fresh verification by stakeholders showed all tests skip when run outside `make test-integration`. Two medium-severity findings:

1. Progress tracking overstated completion — Tasks 2-4 were structurally complete but never demonstrated passing in practice because the verification commands in the plan omit the `.env.dev` sourcing prerequisite.
2. Integration harness is healthier but not self-validating — `requireExecutionProvider()` is materially improved, but the result is "graceful skip" in the default environment, not "passing verification."

**Root cause:** Documentation at `standard-deployment.md:298-306` shows raw `go test` commands without mentioning that `make test-integration` or explicit `export $(grep -v '^#' .env.dev | xargs)` is required. The Makefile handles this via `include .env.dev` + `export` (lines 4-5), but anyone running the documented commands directly gets the test-code defaults (`localhost`) where the `chatplatform` role does not exist.

**What was confirmed working:** DB-backed tests (`TestExecutionFixturePreflight`, `TestAgentExecutionE2E_InvalidContextFails`) pass when env vars are properly exported. Provider-backed tests skip as designed when no API key is configured — this is correct gating behavior, not a bug.

**Resolution:** Add Tasks 6-7 to fix documentation and demonstrate verified passage of DB-backed tests. Provider-backed test passage remains conditional on CI/dev providing API keys, which is documented but not operationally proven.

**Verification Evidence (2026-04-24 — Task 7 completion):**

```
make test-execution

TestExecutionFixturePreflight                          PASS (0.15s)
TestAgentExecutionE2E_Success                          SKIP (provider not configured — expected)
TestAgentExecutionE2E_ConsumerWorkspaceAttribution     SKIP (provider not configured — expected)
TestAgentExecutionE2E_InvalidContextFails              PASS (0.67s)
```

**DB-backed tests verified passing** with dev infrastructure (berstuk.lan). Provider-backed tests correctly skip when LLM API keys are absent.

## Progress Tracking

- [x] Task 1: Define execution test fixture layer — complete (DB-backed proof verified)
- [~] Task 2: Add successful end-to-end run integration test — implemented, pending CI/dev provider proof
- [~] Task 3: Add cross-workspace attribution integration test — implemented, pending CI/dev provider proof
- [x] Task 4: Add invalid execution context failure test — complete (DB-backed proof verified)
- [x] Task 5: Document user stories and CI/dev prerequisites — complete
- [x] Task 6: [NEW] Fix test documentation and add execution Makefile target — complete
- [x] Task 7: [NEW] Demonstrate DB-backed test passage with captured evidence — complete

**Total Tasks:** 7 | **Complete:** 5 | **Implemented (awaiting CI/dev provider credentials):** 2 | **Remaining:** 0

## Implementation Tasks

### Task 1: Define Execution Test Fixture Layer

**Objective:** Create reusable integration helpers that provision the minimum automation graph needed for execution verification.

**Files:**
- Create: `test/integration/fixtures/agent_execution_fixture.go`
- Modify: `test/integration/integration_test.go`

**Key Decisions / Notes:**
- Central fixture helper should create:
  - publisher workspace
  - consumer workspace
  - blueprint
  - immutable blueprint version with execution manifest
  - install in consumer workspace
  - manual run for that install
- Keep manifest instructions intentionally narrow, for example requiring the model to return a short JSON object or a sentinel phrase.
- Add provider/model preflight helper that fails fast with a crisp message if execution-provider env vars or enabled models are absent.

**Definition of Done:**
- [ ] Fixture helper creates a runnable install and manual run with one function call
- [ ] Integration preflight clearly reports missing provider/model prerequisites
- [ ] Helper cleanup or unique-ID isolation is documented and reliable

**Verify:**
- `make test-execution` or `export $(grep -v '^#' .env.dev | xargs) && go test -tags=integration ./test/integration/ -run TestExecutionFixturePreflight -v`

### Task 2: Add Successful End-to-End Run Integration Test

**Objective:** Prove that a real manual run completes and persists correct artifacts.

**Files:**
- Create: `test/integration/agent_execution_e2e_test.go`

**Key Decisions / Notes:**
- Boot the server/engine with real provider config and a real DB.
- Create the fixture install/run via API or store helpers that mirror production usage.
- Poll `agent_runs` or the run GET endpoint until terminal state with a bounded timeout.
- Assert:
  - status is `completed`
  - `started_at` and `completed_at` are set
  - `artifacts.content` is non-empty
  - `artifacts.model` is non-empty
  - `artifacts.iterations` exists
- Avoid exact-text assertions; use structural assertions and fixture-specific hints only.

**Definition of Done:**
- [ ] Integration test passes in CI/dev with real provider infra
- [ ] Assertions rely on durable run state, not logs
- [ ] Failure output is diagnosable when runs remain pending/running too long

**Verify:**
- `make test-execution` (provider-backed — skips without API key)

### Task 3: Add Cross-workspace Attribution Integration Test

**Objective:** Prove that execution remains local to the consumer workspace even when the blueprint originates elsewhere.

**Files:**
- Modify: `test/integration/agent_execution_e2e_test.go`

**Key Decisions / Notes:**
- Create publisher and consumer workspaces explicitly.
- Publish in one workspace, install and run in another.
- Assert:
  - run `workspace_id` equals consumer workspace
  - `billing_workspace_id` equals consumer workspace
  - referenced install belongs to consumer workspace
  - publisher workspace does not gain a run record for the consumer execution

**Definition of Done:**
- [ ] Cross-workspace run attribution is asserted automatically
- [ ] Test uses real install visibility/version flow rather than shortcutting DB state

**Verify:**
- `make test-execution` (provider-backed — skips without API key)

### Task 4: Add Invalid Execution Context Failure Test

**Objective:** Prove that the engine fails broken run context cleanly instead of hanging or crashing.

**Files:**
- Modify: `test/integration/agent_execution_e2e_test.go`

**Key Decisions / Notes:**
- Create a run whose install or pinned version is removed/orphaned before execution.
- Trigger engine pickup and assert:
  - terminal state is `failed`
  - `error_message` is populated
  - event history reflects failure rather than silent stall
- This is the durable safety net for broken publisher/install lifecycle interactions.

**Definition of Done:**
- [ ] Broken execution context leads to durable `failed` state
- [ ] No indefinite `running` or `pending` orphan remains

**Verify:**
- `make test-execution` (DB-backed — should pass with dev infrastructure)

### Task 5: Document User Stories And CI/Dev Prerequisites

**Objective:** Add testable user stories and document the real-infrastructure execution requirements.

**Files:**
- Modify: `docs/user-stories.md`
- Modify: `docs/guides/standard-deployment.md`

**Key Decisions / Notes:**
- Add US-14.1 through US-14.5 to `docs/user-stories.md`.
- Document:
  - required env vars/secrets
  - enabled model requirement
  - recommended CI gating/tag usage
  - expected runtime cost/latency caveats

**Definition of Done:**
- [ ] User stories are added in the existing numbered format
- [ ] Deployment guide explains how CI/dev enables this suite

**Verify:**
- `rg -n "US-14\\." docs/user-stories.md`
- `rg -n "execution verification|integration provider|enabled model" docs/guides/standard-deployment.md`

### Task 6: [NEW] Fix Test Documentation and Add Execution Makefile Target

**Objective:** Close the documentation gap that caused stakeholders to run tests incorrectly. Make the "Running Execution Tests" section in `standard-deployment.md` self-evident by leading with `make` targets instead of raw `go test` commands, and add a dedicated Makefile target for execution-only tests.

**Dependencies:** Task 5

**Files:**
- Modify: `docs/guides/standard-deployment.md`
- Modify: `Makefile`

**Key Decisions / Notes:**
- The root cause is that `standard-deployment.md:298-306` shows raw `go test -tags=integration` commands without mentioning that `.env.dev` must be sourced (or `make` used). Anyone running those commands directly gets the test-code defaults (`localhost:5432` with user `chatplatform`) which fails because that role doesn't exist locally.
- The Makefile already handles this correctly via `include .env.dev` + `export` (lines 4-5), so `make test-integration` works. Add a narrower `test-execution` target that runs only the execution E2E tests.
- The new `test-execution` target must use a `-run` filter to scope to execution tests only: `go test -tags integration -v -count=1 -run 'TestExecutionFixture|TestAgentExecutionE2E' ./test/integration/...`
- Update the `.PHONY` declaration (Makefile line 7-8) to include `test-execution`.
- Rewrite the "Running Execution Tests" section to lead with `make test-execution` as the primary command. Move raw `go test` commands to a "Manual" subsection with an explicit prerequisite about env var export.
- Reference `.env.dev` as the canonical source of dev env vars: ".env.dev in the repository root contains all required variables pre-configured for the dev environment (berstuk.lan services)."
- Add a note explaining the two tiers of tests: DB-backed (always runnable with dev infra) vs provider-backed (requires API key + enabled model).
- Also update the plan's own Task 1-4 `Verify:` commands to use `make test-execution` or the explicit `export` form so future reviewers don't hit the same gap.

**Definition of Done:**
- [ ] `make test-execution` target exists and runs execution E2E tests with correct env
- [ ] `standard-deployment.md` "Running Execution Tests" section leads with make targets
- [ ] Raw `go test` instructions include explicit env var export prerequisite
- [ ] Two-tier test classification (DB-backed vs provider-backed) is documented

**Verify:**
- `make -n test-execution` (dry-run — prints the command)
- `rg -n "make test-execution\|export.*env.dev" docs/guides/standard-deployment.md`

### Task 7: [NEW] Demonstrate DB-Backed Test Passage With Captured Evidence

**Objective:** Run the DB-backed tests (`TestExecutionFixturePreflight`, `TestAgentExecutionE2E_InvalidContextFails`) via the new `make test-execution` target and capture passing output as verification evidence. Update the plan's verification status to reflect demonstrated passage for DB-backed tests and conditional status for provider-backed tests.

**Dependencies:** Task 6

**Files:**
- Modify: `docs/plans/2026-04-24-workspace-execution-e2e-verification.md` (this file — update Goal Verification)

**Key Decisions / Notes:**
- Run `make test-execution` and confirm both DB-backed tests pass (not skip).
- Provider-backed tests will correctly skip — document this as expected behavior, not a failure.
- Update Goal Verification truths to distinguish "proven" vs "conditional on provider credentials."
- Update the `Iterations` header field from `0` to `1`.

**Definition of Done:**
- [ ] `TestExecutionFixturePreflight` passes (not skips) via `make test-execution`
- [ ] `TestAgentExecutionE2E_InvalidContextFails` passes (not skips) via `make test-execution`
- [ ] Goal Verification truths updated with proven/conditional status
- [ ] Plan `Iterations` incremented to `1`

**Verify:**
- `make test-execution 2>&1 | grep -E 'PASS|SKIP|FAIL'`

