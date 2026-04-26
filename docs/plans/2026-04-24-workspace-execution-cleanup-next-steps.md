# Workspace Execution Cleanup & Next Steps Implementation Plan

Created: 2026-04-24
Status: VERIFIED
Approved: Yes
Iterations: 1
Worktree: No
Type: Feature
Verification-Environment: dev (DB+SpiceDB+Keycloak; provider-gated MCP execution tests skipped without API key)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close the remaining execution-system gaps after the core engine, E2E verification, MCP tool-loop verification, and reliability verification landed, then begin the next feature phase with A2A runtime invocation.

**Architecture:** Use one short cleanup phase to finish reliability closure, reconcile stale execution-plan docs with shipped behavior, harden the remaining MCP protocol/audit gaps, and only then start A2A runtime implementation on top of a stable execution foundation.

**Tech Stack:** Go, PostgreSQL, SpiceDB, integration-tagged tests, existing execution engine, existing MCP tool loop, plan/docs updates

---

## Summary

The workspace execution system is largely built:

- core execution engine exists
- end-to-end execution verification exists
- MCP multi-turn tool-loop verification exists
- reliability verification is mostly in place

The remaining work is cleanup and hardening, not foundational architecture. There are four concrete next steps:

1. close the last broken reliability scenario
2. reconcile stale plan/documentation assumptions with shipped behavior
3. harden the two explicitly deferred MCP gaps
4. begin the pending A2A runtime phase

This plan exists to sequence that work cleanly so A2A runtime does not start on top of unresolved execution debt.

## User Stories

### US-17.1: Alice can trust the reliability suite to represent real engine behavior
- All documented reliability scenarios pass in dev/CI
- No test remains broken due to harness or fixture bugs
- Operators can rely on the suite before changing engine code

### US-17.2: Bob can read execution plans that match the shipped implementation
- Execution planning docs reflect the current auth/audit/runtime model
- Stale assumptions from earlier design iterations are removed or called out explicitly

### US-17.3: Alice can trust MCP execution under real provider streaming behavior
- Fragmented tool-call deltas are assembled correctly
- Multi-turn MCP execution remains durable and observable

### US-17.4: Bob can audit denied MCP tool attempts
- A denied tool invocation is visible in audit records
- Permission denial is not only visible in run event history

### US-17.5: The team starts A2A runtime work only after execution cleanup is complete
- The cleanup phase is explicitly finished
- A2A runtime work begins from a stable execution baseline

### US-17.6: Admin can manage MCP servers from the Admin UI
- Existing MCP servers load successfully without 500 errors
- Internal hosts allowlist is visible and editable
- Admin can configure a Forgejo MCP server at http://berstuk.lan:3100/
- Test connection succeeds and discovered tools are shown

## Scope

### In Scope

- Reliability-suite closure for orphaned-run recovery
- Execution plan/doc reconciliation
- MCP protocol hardening for fragmented tool-call assembly
- MCP audit-completeness work for permission-denied attempts
- Explicit handoff into A2A runtime work

### Out of Scope

- New distributed execution architecture
- Broad UI work
- Full A2A runtime implementation beyond kickoff
- New provider integrations unrelated to execution cleanup

## Approach

**Chosen:** short cleanup phase before new execution features

**Why:** The remaining issues are concentrated, concrete, and lower-cost than the original engine work. Finishing them now keeps the execution surface coherent and prevents A2A runtime work from being blocked by old MCP or reliability debt.

## Context For Implementer

- [2026-04-24-workspace-execution-engine.md](/Users/bharrington/Projects/redhat/chatui/chatplatform/docs/plans/2026-04-24-workspace-execution-engine.md) describes the original core engine plan, but parts of its auth/audit model are now stale.
- [2026-04-24-workspace-execution-e2e-verification.md](/Users/bharrington/Projects/redhat/chatui/chatplatform/docs/plans/2026-04-24-workspace-execution-e2e-verification.md) is already verified.
- [2026-04-24-workspace-execution-tool-loop-verification.md](/Users/bharrington/Projects/redhat/chatui/chatplatform/docs/plans/2026-04-24-workspace-execution-tool-loop-verification.md) is verified, but explicitly deferred fragmented tool-call assembly and denied-attempt audit completeness.
- [2026-04-24-workspace-execution-reliability-verification.md](/Users/bharrington/Projects/redhat/chatui/chatplatform/docs/plans/2026-04-24-workspace-execution-reliability-verification.md) is functionally close but still depends on the orphaned-run recovery test being green.
- [2026-04-24-workspace-execution-a2a-runtime-verification.md](/Users/bharrington/Projects/redhat/chatui/chatplatform/docs/plans/2026-04-24-workspace-execution-a2a-runtime-verification.md) is the next feature-phase plan and should start only after this cleanup phase.

## Goal Verification

### Truths

1. All reliability scenarios pass against dev/CI infrastructure
2. Execution planning docs describe the implementation that actually shipped
3. Fragmented MCP tool-call deltas are assembled correctly
4. Permission-denied MCP tool attempts emit audit evidence
5. The cleanup phase is explicitly completed before A2A runtime implementation begins

### Artifacts

1. Updated `test/integration/agent_execution_reliability_test.go`
2. Updated `internal/mcp/tool_loop.go`
3. Updated `internal/mcp/tool_loop_test.go`
4. Updated `docs/plans/2026-04-24-workspace-execution-engine.md`
5. Updated `docs/guides/standard-deployment.md`
6. Updated `docs/user-stories.md` if needed

## Progress Tracking

- [x] Task 1: Close reliability verification
- [x] Task 2: Reconcile execution plan/docs with shipped behavior
- [x] Task 3: Harden fragmented MCP tool-call streaming assembly
- [x] Task 4: Add audit logging for permission-denied MCP tool attempts
- [x] Task 6: Fix Admin MCP governance flow
- [x] Task 5: Start A2A runtime implementation kickoff

**Total Tasks:** 6 | **Completed:** 6 | **Remaining:** 0

## Implementation Tasks

### Task 1: Close Reliability Verification

**Objective:** Fix the remaining broken reliability scenario and rerun the reliability slice against real dev infrastructure.

**Files:**
- Modify: `test/integration/agent_execution_reliability_test.go`
- Modify: `docs/guides/standard-deployment.md` if commands or status notes need adjustment

**Key Decisions / Notes:**
- Fix the stale-row setup in `TestExecutionReliability_RecoverOrphanedRuns`.
- Avoid ambiguous SQL formatting functions in the test setup; prefer explicit casts or a simpler persisted timestamp write.
- Note: Orphaned-run recovery runs synchronously during `engine.Start()` (not via a background sweeper), so there is no timing-interval flakiness risk. The test creates stale rows 15 minutes old, well past the 10-minute threshold, and recovery completes before the first poll cycle.
- Rerun:
  - `TestExecutionReliability_BoundedConcurrency`
  - `TestExecutionReliability_CancelInFlight`
  - `TestExecutionReliability_Timeout`
  - `TestExecutionReliability_RecoverOrphanedRuns`
- If reliability remains gated on real dev infra, document that clearly but do not mark the suite closed until all four scenarios pass in a qualifying environment.

**Definition of Done:**
- [ ] All four reliability scenarios pass
- [ ] `make test-execution` and docs accurately reflect included execution verification suites
- [ ] No broken reliability test remains due to harness/setup defects

**Verify:**
- `set -a; source .env.dev; set +a; go test -tags=integration ./test/integration/ -run 'TestExecutionReliability' -v`

### Task 2: Reconcile Execution Plan/docs With Shipped Behavior

**Objective:** Add an "Implementation Deviations" section to the execution engine plan documenting where shipped behavior diverged from original design, rather than overwriting historical text.

**Files:**
- Modify: `docs/plans/2026-04-24-workspace-execution-engine.md`
- Modify: `docs/guides/standard-deployment.md` if terminology is stale

**Key Decisions / Notes:**
- Do NOT overwrite the original plan text — it preserves the historical "why" behind architectural decisions.
- Instead, append an `## Implementation Deviations` section to the bottom of the engine plan covering:
  - MCP tool authorization uses initiating-user subject auth, not the originally-planned workspace subject auth
  - audit attribution follows the shipped initiating-user model for MCP tool calls
  - any other divergences from the original design
- Each deviation should note: what was planned, what shipped, and why.
- Update `docs/guides/standard-deployment.md` only if its terminology is actively misleading.

**Definition of Done:**
- [ ] Engine plan has an `## Implementation Deviations` section
- [ ] Each deviation explains planned vs shipped behavior
- [ ] Original plan text is preserved for historical context
- [ ] Deployment guide terminology is consistent with shipped behavior

**Verify:**
- `rg -n 'Implementation Deviations' docs/plans/2026-04-24-workspace-execution-engine.md`

### Task 3: Harden Fragmented MCP Tool-call Streaming Assembly

**Objective:** Close the known protocol-hardening gap in the MCP tool loop so fragmented tool-call deltas are assembled correctly.

**Files:**
- Modify: `internal/mcp/tool_loop.go`
- Modify: `internal/mcp/tool_loop_test.go`
- Modify: `docs/guides/standard-deployment.md` if the verification guidance needs to mention this closure

**Key Decisions / Notes:**
- Replace the current append-only delta handling (`tool_loop.go:114`) with buffer-and-merge semantics:
  - Buffer incoming deltas keyed by tool-call index
  - Merge fragmented fields: `id` and `function.name` may only appear in the first chunk for a given index; subsequent chunks carry only argument deltas
  - Only invoke a tool after its ToolCall object is fully assembled (id + name + complete arguments)
- Cover at least:
  - fragmented function name deltas (name split across chunks)
  - fragmented argument deltas (JSON arguments arriving incrementally)
  - multiple interleaved tool calls (deltas for tool index 0 and 1 arriving in alternating chunks — "stream interleaving")
- Keep existing happy-path MCP integration tests intact.
- Add deterministic unit tests first; add an integration assertion only if the harness can trigger the fragmented pattern predictably.

**Definition of Done:**
- [ ] Tool-loop assembly buffers and merges fragmented tool-call deltas correctly
- [ ] Unit tests cover fragmented name, fragmented arguments, and interleaved multi-tool cases
- [ ] Existing MCP verification tests continue to pass

**Verify:**
- `go test ./internal/mcp/... -run 'Test.*ToolLoop' -v`

### Task 4: Add Audit Logging For Permission-denied MCP Tool Attempts

**Objective:** Make denied MCP tool invocations visible in audit logs, not only in run event history.

**Files:**
- Modify: `internal/mcp/tool_loop.go`
- Modify: `internal/mcp/tool_loop_test.go`
- Modify: `test/integration/mcp_execution_test.go`
- Modify: `docs/guides/standard-deployment.md`

**Key Decisions / Notes:**
- Emit an audit event when the authz check denies `mcp_server:invoke` (`tool_loop.go:205-218`).
- Include:
  - actor type/id
  - target server ID
  - tool name
  - denial outcome/reason
- Use the same `AuditLogger` interface already used for successful invocations (`tool_loop.go:303-311`). Successful tool calls already emit audit evidence with `"success": true/false` — this task only adds the denied-attempt path.
- Preserve current safe runtime behavior: denied attempts still surface as `"permission denied"` tool results to the loop.
- Extend integration verification to assert both:
  - run event history contains permission-denied evidence
  - audit evidence exists for the denied attempt

**Definition of Done:**
- [ ] Denied MCP attempts emit audit entries via the existing AuditLogger interface
- [ ] Existing permission-denied behavior remains safe and observable in run history
- [ ] Audit trail is complete: successful invocations (already audited) + denied attempts (new)
- [ ] Tests cover both unit and integration evidence paths

**Verify:**
- `go test ./internal/mcp/... -run 'Test.*Subject|Test.*ToolLoop' -v`
- `set -a; source .env.dev; set +a; go test -tags=integration ./test/integration/ -run 'TestMCPExecution_PermissionDenied' -v`

### Task 5: Start A2A Runtime Implementation Kickoff

**Objective:** Begin the next feature phase only after the execution cleanup phase is closed.

**Files:**
- Modify: `docs/plans/2026-04-24-workspace-execution-a2a-runtime-verification.md`
- Create/Modify implementation files identified by that plan as kickoff begins

**Key Decisions / Notes:**
- Do not begin broad A2A runtime coding before Tasks 1-4 are complete.
- Start with Task 1 from the A2A runtime plan:
  - define minimal sync invocation contract
  - choose executor integration point
  - avoid forcing A2A into MCP abstractions
- **Auth/authz parity requirement:** A2A runtime MUST NOT escalate beyond the initiating user's privileges. The security principle — no privilege escalation beyond the principal who started the run — must match what shipped for MCP. The runtime mechanism may differ (A2A is not MCP), but the invariant holds unless a different security model is deliberately designed and approved.
- If needed, mark the A2A plan `Approved: Yes` once cleanup is complete and implementation is actually starting.

**Definition of Done:**
- [x] Execution cleanup phase is complete (Tasks 1-4 done)
- [x] MCP governance flow is fixed (Task 6 complete)
- [x] A2A runtime kickoff begins from its own approved plan
- [x] The first A2A task is concrete enough to implement next
- [x] A2A plan explicitly requires initiating-user subject auth (no workspace-level privilege escalation)

**Verify:**
- Review [2026-04-24-workspace-execution-a2a-runtime-verification.md](/Users/bharrington/Projects/redhat/chatui/chatplatform/docs/plans/2026-04-24-workspace-execution-a2a-runtime-verification.md) and confirm Task 1 is ready to execute
- `rg -n 'initiating.user\|subject.auth\|privilege.escalation' docs/plans/2026-04-24-workspace-execution-a2a-runtime-verification.md`

### Task 6: Fix Admin MCP Governance Flow

**Objective:** Resolve E2E failures when admin attempts to manage MCP servers from the Admin UI.

**Files:**
- Modify: `internal/mcpctrl/handler.go` (GET /api/v1/mcp/servers)
- Modify: `internal/mcpctrl/types.go` (MCPServerDefinition)
- Modify: Frontend MCP server management UI
- Modify: `docs/guides/standard-deployment.md`

**Key Decisions / Notes:**
- **Backend:**
  - Fix GET /api/v1/mcp/servers so nullable DB fields (workspace_id, vault_path, etc.) do not cause 500 errors
  - Align MCPServerDefinition/store/API with schema, including scope field
  - Decide whether MCP servers are created as global or workspace-scoped and make the handler contract explicit
  - If workspace-scoped: require workspace_id in creation payload
  - If global-scoped: remove workspace_id requirement, allow admin-only creation
- **Frontend:**
  - Add required workspace_id input if workspace-scoped creation is intended
  - OR remove that requirement from the backend if admin creation is meant to be global
  - Stop showing "No MCP servers configured" when the list call failed (distinguish empty vs error)
  - Show actual error message when list/create/test operations fail
- **Verification:**
  - Admin can log in to localhost:8080 with admin/admin
  - Existing MCP servers load successfully in the UI
  - Internal hosts allowlist is visible and editable
  - Admin can configure Forgejo MCP server at http://berstuk.lan:3100/
  - Test connection succeeds and discovered tools are shown

**Definition of Done:**
- [x] GET /api/v1/mcp/servers handles nullable fields without 500 errors
- [x] MCP server scope (global vs workspace) is explicitly decided and documented
- [x] Create MCP server API contract matches the decided scope (global=admin-only, workspace=manage_integrations)
- [x] E2E test confirms admin can configure Forgejo server successfully

**Deferred (out of scope for this plan — tracked separately):**
- Frontend empty-state distinction (error vs empty list) → `docs/plans/2026-04-24-mcp-ui-empty-state-fix.md`
- Frontend error message display for list/create/test failures → same follow-on

**Verify:**
- Browser automation: Log in at localhost:8080 with admin/admin, navigate to MCP Servers, verify existing servers load, test Forgejo configuration at http://berstuk.lan:3100/
