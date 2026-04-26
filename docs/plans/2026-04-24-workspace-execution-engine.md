# Workspace Execution Engine Implementation Plan

Created: 2026-04-24
Author: sovereign@local
Status: COMPLETE
Approved: Yes
Iterations: 0
Worktree: Yes
Type: Feature

## Summary

**Goal:** Build the run execution engine that takes a pending `AgentRun`, loads the install + blueprint version + manifest, executes the multi-turn LLM/tool-call loop, and writes artifacts/events back to the run — making the automation system actually execute work rather than just track state.

**Architecture:** In-process bounded worker pool that polls for pending runs, claims them atomically, dispatches to worker goroutines that execute a multi-turn agent loop via the existing `StreamWithToolLoop` mechanism (adapted for headless operation), then writes results back through the existing run state machine.

**Tech Stack:** Go, pgx/pgxpool, existing `internal/mcp` tool loop, existing `internal/agents` store + scheduler, existing `internal/platform/llm` provider registry.

## Scope

### In Scope

- Run claiming (atomic `pending→running` transition with `FOR UPDATE SKIP LOCKED`)
- Worker pool (bounded goroutines, dispatch, drain)
- Executor abstraction (interface for different execution strategies)
- LLM executor (multi-turn tool loop, headless — no SSE)
- State transitions (running→completed/failed, event history writes)
- Artifact writes (structured execution results)
- Cancellation (context-based, propagated from CancelRun API)
- Timeouts (per-run execution timeout from execution contract or default)
- Engine polling loop + `SubmitRun` wake-up hook (minimal hook for interface invocation)
- Server integration (wired into `cmd/server/main.go`)

### Out of Scope

- Interface request validation/authn/authz + mapping request → run request (later plan)
- Interface callable endpoint implementation (later plan)
- Multi-instance deployment / distributed locking (single instance initially)
- External queue-based worker isolation
- Run streaming/SSE to clients (runs execute headlessly)
- Usage/billing tracking for run execution (extends existing usage system later)

## Approach

**Chosen:** In-process worker pool with adapted tool loop

**Why:** The codebase already has (1) an in-process scheduler that creates pending runs, (2) a run model with async lifecycle transitions, and (3) MCP/tool execution as reusable Go components. A bounded worker pool preserves this shape: poll for pending runs, claim, execute via the existing multi-turn tool loop, write results back. Direct inline execution would force callers to pay execution latency; external queue workers are a later scaling step.

**Alternatives considered:**
- **Inline execution** — Rejected: blocks the scheduler/handler goroutine, couples execution latency to API response time, prevents concurrent run execution.
- **External queue workers (Redis/NATS)** — Rejected for now: adds operational complexity for single-instance deployment. The worker pool design is forward-compatible — swapping the polling loop for a queue consumer is a mechanical change later.

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:**
  - `internal/agents/scheduler.go` — background goroutine lifecycle (Start/Stop/WaitGroup pattern)
  - `internal/mcp/tool_loop.go:68-341` — multi-turn LLM/tool-call iteration with SSEWriter interface
  - `internal/agents/store_runs.go:142-270` — run state transitions with event history append
  - `internal/agents/store_schedules.go:235-316` — atomic claim pattern (ClaimAndCreateRun)

- **Conventions:**
  - Store methods on `*Store` receiver, take `context.Context` first
  - State transitions validate current status before UPDATE
  - Event history is a JSONB array of `RunEventEntry` structs, truncated at 1000
  - Handler→Store→Model layering; no business logic in handlers
  - Tests use `AgentsPool` interface for DB mocking

- **Key files:**
  - `pkg/models/agent_run.go` — AgentRun model, RunEventEntry struct
  - `pkg/models/agent_blueprint.go` — BlueprintManifest, ExecutionContract, ToolRequirement
  - `pkg/models/agent_install.go` — AgentInstall, InstallOverrides
  - `internal/mcp/tool_loop.go` — StreamWithToolLoop, SSEWriter interface, StreamWithToolLoopParams
  - `internal/mcp/session_factory.go` — SessionFactory (creates per-user MCP sessions)
  - `internal/mcpctrl/store.go:169-210` — GetToolsForConversation (resolves MCP tools for workspace)
  - `internal/mcpctrl/types.go` — ToolRouting, MCPSession, SessionFactoryInterface
  - `internal/platform/llm/registry.go` — ProviderRegistry.GetProviderForModel
  - `internal/agents/scheduler.go` — Scheduler pattern (Start/Stop/poll)
  - `cmd/server/main.go:439-448` — where scheduler is wired (engine goes adjacent)

- **Gotchas:**
  - `SSEWriter` in the tool loop is already nil-safe — but passing nil loses all event visibility. The engine needs a `RunEventRecorder` that implements SSEWriter and writes to the run's event history.
  - `SessionFactory.CreateSession` takes `*models.MCPServerDefinition` (concrete type at `session_factory.go:50`), but `ToolLoopSessionFactory` interface at `tool_loop.go:32` takes `serverDef interface{}`. These are **incompatible types** — need an adapter. The chat handler uses `toolLoopFactoryAdapter` (see `message_handler.go:506-507`). The executor must create a similar adapter that type-asserts `interface{}` → `*models.MCPServerDefinition` before calling `SessionFactory.CreateSession`.
  - `SessionFactory.CreateSession` takes a `userAccessToken` for OIDC forwarding. For automated runs (no user session), pass empty string — the server-level API key from Vault will still be injected via `VaultPath`.
  - `GetToolsForConversation` returns `ToolRouting` with only `ServerID` and `ServerName` — it does NOT populate `ServerDef`. The tool loop requires a `map[uuid.UUID]interface{}` of actual `MCPServerDefinition` objects. After calling `GetToolsForConversation`, iterate unique ServerIDs from the routing map and call `mcpStore.GetByID()` for each to build the `serverDefs` map. This mirrors the pattern in `message_handler.go:496-504`.
  - `GetToolsForConversation` requires a workspace ID (returns nil for nil). The run's workspace_id is always set.
  - `ProviderRegistry.GetProviderForModel` takes a full model ID like `"openai/gpt-4o"` (format: `provider/model`). The blueprint manifest's `ExecutionContract.ModelFamilies` stores family names like `"openai"`. Resolution requires mapping family → full model ID via the enabled models list.
  - The `mcpctrl.Tool` type (returned by `GetToolsForConversation`) has `Type`/`Function` fields, while `CompletionParams.Tools` uses `providers.Tool` format. The executor must convert between these formats. Check `message_handler.go` for the existing conversion pattern.
  - The `ClaimAndCreateRun` in `store_schedules.go` uses `FOR UPDATE` without `SKIP LOCKED` because it claims schedules (one per). For run claiming with multiple workers, use `FOR UPDATE SKIP LOCKED` to avoid worker contention.
  - `install_id` in `agent_runs` is nullable (`SET NULL` on install delete). The executor must handle nil `InstallID` by failing the run gracefully.
  - **ReBAC for automated runs:** `StreamWithToolLoopParams` requires a `Checker` (rebac.Checker) and `UserID`. Automated runs use a **workspace-scoped execution principal** — pass the real Checker with `SubjectType="workspace"` and `SubjectID=run.WorkspaceID.String()`. This requires adding `SubjectType`/`SubjectID` override fields to `StreamWithToolLoopParams` (see Task 3). Tools are resolved dynamically from current workspace MCP assignments, so authorization must happen at execution time, not install time.
  - **Audit logging:** Pass the existing `audit.Logger` (from `cmd/server/main.go:239`) through to `StreamWithToolLoopParams.AuditLog`. For automated runs, the actor type is `"workspace"` with `run.WorkspaceID` as actor ID.

- **Domain context:**
  - Blueprint = reusable agent product definition (has versions)
  - Install = workspace-local fork of a blueprint version (has overrides)
  - Run = execution instance of an install (pending → running → completed/failed/cancelled)
  - Manifest = immutable versioned config in blueprint version (instructions, tool requirements, execution contract)
  - Interface = callable contract at workspace boundary (later plan consumes this)

## Assumptions

- Single server instance initially — `FOR UPDATE SKIP LOCKED` is used for forward-compatibility but no distributed locking needed — supported by user confirmation on 2026-04-24 — Tasks 1, 4, 5 depend on this
- Automated runs execute under workspace-scoped authorization (not individual user permissions) — tools are resolved dynamically from current workspace MCP assignments, so authorization must happen at execution time. The ReBAC check uses `subject_type=workspace, subject_id=workspace_id`. **Requires SpiceDB schema to define workspace subjects with invoke permission on mcp_server** — must be verified during Task 3 implementation (check `internal/rebac/` for schema). If missing, add schema migration. Graceful degradation: missing schema → tool calls get "permission denied", run continues without tools — Tasks 3, 6 depend on this
- Automated runs execute without a user session (no OIDC token) — server-level API keys from Vault are sufficient for MCP server auth — supported by `session_factory.go:58-68` (Vault key injection is independent of user token) — Tasks 3, 6 depend on this
- `BlueprintManifest.Instructions` is used as the system prompt for the LLM — supported by manifest schema in `agent_blueprint.go:38` — Task 3 depends on this
- Model resolution: install overrides `ModelFamily` → execution contract `ModelFamilies[0]` → first enabled model matching that family — supported by `llm/registry.go:41` and `admin/model_store.go:119` — Task 3 depends on this
- Default execution timeout of 5 minutes, overridable via execution contract — no existing field, hardcoded default — Task 6 depends on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Run hangs on unresponsive MCP server | Medium | High | Per-run context timeout (default 5min); MCP session has 40s HTTP timeout (`session_factory.go:78`); tool loop has max iterations guard |
| Orphaned running runs on server crash | Medium | Medium | Startup recovery: query runs with status='running' and started_at older than 2×timeout, fail them with "server restarted" |
| Model resolution fails (no enabled models) | Low | Medium | Fail run with descriptive error; log warning with workspace/install context |
| Worker pool exhaustion (all workers busy) | Low | Low | Configurable pool size; pending runs stay pending until a worker is free (polling picks them up next cycle) |

## Goal Verification

### Truths

1. A pending run created by the scheduler transitions to running→completed with artifacts containing the LLM response content
2. A pending run created by the manual API (`POST /runs`) transitions to running→completed when the engine picks it up
3. The tool loop executes multi-turn tool calls during run execution (tool call and result events appear in event history)
4. A cancelled run (via `POST /runs/{id}/cancel`) stops execution within one poll cycle
5. A run that exceeds the timeout transitions to failed with a timeout error message
6. The engine starts and stops gracefully alongside the scheduler in the server lifecycle

### Artifacts

1. `internal/agents/engine.go` — Engine struct with Start/Stop/SubmitRun/CancelRun
2. `internal/agents/executor.go` — Executor interface, LLMExecutor, runSessionFactoryAdapter
3. `internal/agents/event_recorder.go` — RunEventRecorder (SSEWriter for headless execution)
4. `internal/agents/worker_pool.go` — WorkerPool with capacity-gated dispatch
5. `internal/mcp/tool_loop.go` — SubjectType/SubjectID override fields (modified)
6. `internal/agents/store_runs.go` — ClaimPendingRuns, LoadExecutionContext, FailOrphanedRuns (extended)
7. `internal/agents/handler.go` — CancelNotifier interface, WithCancelNotifier (modified)
8. `internal/agents/handler_runs.go` — HandleCancelRun calls CancelNotifier (modified)
9. `cmd/server/main.go` — Engine wiring (modified)
10. `pkg/models/agent_run.go` — RunEventEntry.Data field (modified)
11. Tests: `engine_test.go`, `executor_test.go`, `event_recorder_test.go`, `worker_pool_test.go`, `store_runs_test.go`, `tool_loop_test.go`

## Progress Tracking

- [x] Task 1: Store extensions — run claiming + execution context
- [x] Task 2: Run event recorder
- [x] Task 3: Executor interface + LLM executor
- [x] Task 4: Worker pool
- [x] Task 5: Engine + submit hook + server integration
- [x] Task 6: Cancellation + timeouts + startup recovery

**Total Tasks:** 6 | **Completed:** 6 | **Remaining:** 0

## Implementation Tasks

### Task 1: Store Extensions — Run Claiming + Execution Context

**Objective:** Add store methods for atomically claiming pending runs and loading the full execution context needed by the executor.

**Dependencies:** None

**Files:**

- Modify: `pkg/models/agent_run.go`
- Modify: `internal/agents/store_runs.go`
- Modify: `internal/agents/store_runs_test.go`

**Key Decisions / Notes:**

- Add `Data map[string]interface{}` field to `RunEventEntry` (`pkg/models/agent_run.go:30`) for structured execution events (tool calls, results). JSON tag `"data,omitempty"` — backward-compatible, existing entries deserialize fine.
- **New methods go on concrete `*Store` only** (NOT on `StoreInterface`). The engine uses `*Store` directly, like the `Scheduler` does. `StoreInterface` is for HTTP handler testing and doesn't need engine-internal methods.
- `ClaimPendingRuns(ctx, limit int) ([]*AgentRun, error)` — use a CTE pattern: `WITH claimed AS (SELECT id FROM agent_runs WHERE status='pending' ORDER BY created_at ASC LIMIT $1 FOR UPDATE SKIP LOCKED) UPDATE agent_runs SET status='running', started_at=NOW(), event_history = event_history || '[{"status":"running","timestamp":"..."}]'::jsonb WHERE id IN (SELECT id FROM claimed) RETURNING *`. This claims and appends the event atomically in one query.
- `LoadExecutionContext(ctx, run *AgentRun) (*ExecutionContext, error)` — loads install, blueprint version, parses manifest. Returns `ExecutionContext{Install, Version, Manifest}`. Fails gracefully if install_id is nil (install was deleted after run creation).
- Define `ExecutionContext` struct in `store_runs.go`:
  ```go
  type ExecutionContext struct {
      Install  *models.AgentInstall
      Version  *models.AgentBlueprintVersion
      Manifest *models.BlueprintManifest
  }
  ```

**Definition of Done:**

- [ ] `RunEventEntry` has `Data` field with `json:"data,omitempty"` tag
- [ ] `ClaimPendingRuns` atomically claims up to N pending runs
- [ ] `ClaimPendingRuns` returns empty slice (not error) when no pending runs exist
- [ ] `LoadExecutionContext` loads install + version + parsed manifest
- [ ] `LoadExecutionContext` returns descriptive error when install_id is nil
- [ ] All tests pass

**Verify:**

- `cd /Users/bharrington/Projects/redhat/chatui/chatplatform && go test ./internal/agents/... -run TestClaim -v`
- `cd /Users/bharrington/Projects/redhat/chatui/chatplatform && go test ./internal/agents/... -run TestLoadExecution -v`

---

### Task 2: Run Event Recorder

**Objective:** Implement an `SSEWriter` that records execution events to the run's event history instead of streaming via SSE, enabling headless tool loop execution.

**Dependencies:** Task 1 (RunEventEntry.Data field)

**Files:**

- Create: `internal/agents/event_recorder.go`
- Create: `internal/agents/event_recorder_test.go`

**Key Decisions / Notes:**

- `RunEventRecorder` implements `mcp.SSEWriter` interface (`tool_loop.go:16-23`).
- `WriteToken` — accumulates content in a buffer (no per-token events — too verbose for event history).
- `WriteToolCall` — appends event with status="tool_call", detail=tool name, data={id, name, arguments}.
- `WriteToolResult` — appends event with status="tool_result", detail=tool name, data={tool_call_id, content preview (truncated to 500 chars)}.
- `WriteWarning` — appends event with status="warning", detail=message.
- `WriteError` — appends event with status="error", detail=code+message.
- `WriteDone` — no-op (completion is handled by the executor via CompleteRun).
- `Events() []models.RunEventEntry` — returns accumulated events for batch write.
- `FlushTo(ctx, store *Store, workspaceID, runID uuid.UUID) error` — writes accumulated events to the run's event history in DB and clears the buffer. Called periodically (after each tool loop iteration) for crash-recovery observability — if the server crashes mid-execution, events up to the last flush are preserved. Trade-off: one extra DB write per tool iteration vs. losing all events on crash.
- Thread-safe via mutex (tool loop calls from single goroutine, but defensive).

**Definition of Done:**

- [ ] `RunEventRecorder` implements `mcp.SSEWriter`
- [ ] Tool call events include tool name and arguments in Data
- [ ] Tool result events include truncated content preview in Data
- [ ] `Events()` returns all accumulated events in order
- [ ] All tests pass

**Verify:**

- `cd /Users/bharrington/Projects/redhat/chatui/chatplatform && go test ./internal/agents/... -run TestRunEventRecorder -v`

---

### Task 3: Executor Interface + LLM Executor

**Objective:** Define the executor abstraction, implement the LLM executor, and extend the tool loop to support workspace-scoped authorization for automated runs.

**Dependencies:** Task 1 (ExecutionContext, store methods), Task 2 (RunEventRecorder)

**Files:**

- Create: `internal/agents/executor.go`
- Create: `internal/agents/executor_test.go`
- Modify: `internal/mcp/tool_loop.go` (add SubjectType/SubjectID override fields to StreamWithToolLoopParams)
- Modify: `internal/mcp/tool_loop_test.go` (test subject override behavior)

**Key Decisions / Notes:**

- `Executor` interface:
  ```go
  type Executor interface {
      Execute(ctx context.Context, run *models.AgentRun, execCtx *ExecutionContext) error
  }
  ```
- `LLMExecutor` struct holds dependencies: `mcpStore *mcpctrl.Store`, `sessionFactory *mcp.SessionFactory`, `providerRegistry *llm.ProviderRegistry`, `agentStore *Store`, `modelStore *admin.ModelStore`, `auditLogger *audit.Logger` (for event/artifact writes and audit trail).
- **SessionFactory adapter:** `SessionFactory.CreateSession` takes `*models.MCPServerDefinition` but `ToolLoopSessionFactory` interface takes `interface{}`. Create a `runSessionFactoryAdapter` (same pattern as `toolLoopFactoryAdapter` in `message_handler.go:506`) that type-asserts `interface{}` → `*models.MCPServerDefinition` before calling through.
- **Model resolution** (in order):
  1. Parse install overrides (`Overrides` field) → if `model_family` contains `"/"`, use as full model ID
  2. Else parse manifest `ExecutionContract.ModelFamilies[0]` → if contains `"/"`, use as full model ID
  3. Else query enabled models (`modelStore.ListEnabledModels`) → find first where `ProviderName` matches the family → compose `providerName + "/" + modelID`
  4. Error if no model resolved
- **Prompt construction:** System message from `Manifest.Instructions`. No user message for automated runs (the LLM acts on instructions + tools alone). If `AgentSchedule.InputParams` are available (via `TriggerRef` → schedule lookup), include as user message context.
- **Tool resolution (3 steps):**
  1. Call `mcpStore.GetToolsForConversation(ctx, "", &run.WorkspaceID)` — returns `[]mcpctrl.Tool` and `map[string]mcpctrl.ToolRouting`
  2. **Build serverDefs map:** Iterate unique `ServerID` values from the routing map, call `mcpStore.GetByID(ctx, serverID)` for each to get the full `*models.MCPServerDefinition`. Build `map[uuid.UUID]interface{}` for the tool loop.
  3. **Convert tool format:** Convert `mcpctrl.Tool` (with `Type`/`Function` fields) to `providers.Tool` format needed by `CompletionParams.Tools`. Map `mcpctrl.ToolFunction{Name, Description, Parameters}` → `providers.Tool{Type, Function}`.
- **Workspace-scoped execution principal (security model):**
  - Automated runs execute under the **workspace's authority**, not any individual user's. This is analogous to GitHub Actions (workflow runs as the repository, not the pusher). Rationale: tools are resolved dynamically from current workspace MCP assignments (`GetToolsForConversation` queries `mcp_workspace_servers`), not frozen at install creation time. A nil Checker would bypass all authorization, allowing runs to invoke tools even if the workspace loses access.
  - **Implementation:** Add optional `SubjectType string` and `SubjectID string` override fields to `StreamWithToolLoopParams`. When set, the tool loop uses these instead of deriving subject from `PrincipalFromContext`. The executor sets `SubjectType="workspace"` and `SubjectID=run.WorkspaceID.String()`.
  - **Modify `internal/mcp/tool_loop.go`:** Add `SubjectType`/`SubjectID` fields to `StreamWithToolLoopParams`. In the ReBAC check block (lines 166-183), if `params.SubjectType != ""`, use those values instead of deriving from principal context. This is a small, backward-compatible change — existing callers don't set these fields and continue using principal-based derivation.
  - **SpiceDB schema validation (REQUIRED before runtime):** The ReBAC check will query SpiceDB for `workspace:W#invoke@mcp_server:S`. This requires the SpiceDB schema to define `workspace` as a valid subject type on `mcp_server` resources with the `invoke` permission. **Task 3 must verify this by reading the SpiceDB schema definition** (check `internal/rebac/` for schema setup or migration files). If the schema does NOT define this relationship: (a) the tool loop's `Checker.Check` will return `err != nil` or `!allowed`, (b) each tool call will get a "permission denied" result sent back to the LLM — the run won't crash, but no tools will work. In this case, Task 3 must add a SpiceDB schema migration that grants workspace subjects `invoke` permission on assigned MCP servers, or write the relationships when servers are assigned to workspaces.
  - **Graceful degradation:** Even without the schema relationship, runs are safe — `Checker.Check` failures result in "permission denied" tool results (not run failures), so the LLM continues with reduced capability. This is a runtime misconfiguration, not a crash.
  - Pass the real `Checker` (not nil) — let the ReBAC system enforce workspace-level permissions. For `UserID`, use `run.InitiatedBy` if set, else `uuid.Nil` (used only for audit actor derivation, not authorization).
  - Pass the `auditLogger` through to `StreamWithToolLoopParams.AuditLog` — audit trail for automated tool calls uses actor type `"workspace"` with `run.WorkspaceID` as actor ID, plus `run.InitiatedBy` in event detail for traceability.
- **Tool loop call:** Use `mcp.StreamWithToolLoop` with `RunEventRecorder` as SSE writer. Set `MaxIterations=20` (higher than chat's 10 — automated runs may need more turns). Set `MaxToolTokens=64000`.
- **Post-execution state transition rules:**
  - **On success (tool loop returns without error):** Flush final recorder events, build artifacts JSON `{"content": "...", "model": "...", "usage": {...}, "iterations": N}`, call `store.CompleteRun`.
  - **On `context.Canceled`:** The run was cancelled externally (via API). The DB row is already in `cancelled` state (the handler set it before notifying the engine). **Do NOT call FailRun or CompleteRun** — the transition would hit `ErrInvalidState` since the row is no longer `running`. Instead: best-effort flush of recorder events using a fresh `context.Background()` (the original context is cancelled), log cooperative shutdown, return nil (not an error — cancellation is expected).
  - **On `context.DeadlineExceeded`:** The run hit its timeout. The DB row is still `running`. Call `store.FailRun` with "execution timeout exceeded (5m0s)".
  - **On other errors:** The tool loop returned an error. The DB row may be `running` or `cancelled` (race). Attempt `store.FailRun` — if it returns `ErrInvalidState`, the row was concurrently cancelled; log and move on. Best-effort flush of recorder events.
  - **General rule:** After execution ends, if `context.Err() == context.Canceled`, skip all state transitions. The canceller owns the final state.
- Tests mock all dependencies (mcpStore, providerRegistry, sessionFactory, agentStore, modelStore, auditLogger).

**Definition of Done:**

- [ ] `Executor` interface defined
- [ ] `runSessionFactoryAdapter` adapts concrete SessionFactory to ToolLoopSessionFactory interface
- [ ] `LLMExecutor` resolves model from overrides → manifest → enabled models
- [ ] `LLMExecutor` loads MCP tools and builds serverDefs map (via mcpStore.GetByID per server)
- [ ] `LLMExecutor` converts mcpctrl.Tool to providers.Tool format
- [ ] `StreamWithToolLoopParams` has `SubjectType`/`SubjectID` override fields (backward-compatible)
- [ ] Tool loop uses overrides when set, falls back to principal-based derivation otherwise
- [ ] `LLMExecutor` calls `StreamWithToolLoop` with `RunEventRecorder`, real Checker, SubjectType="workspace", and auditLogger
- [ ] Successful execution writes structured artifacts and completes the run
- [ ] Failed execution fails the run with descriptive error
- [ ] Nil install_id handled gracefully (run failed, not panicked)
- [ ] All tests pass

**Verify:**

- `cd /Users/bharrington/Projects/redhat/chatui/chatplatform && go test ./internal/agents/... -run TestLLMExecutor -v`

---

### Task 4: Worker Pool

**Objective:** Implement a bounded goroutine pool that accepts runs and dispatches them to the executor, with graceful drain on shutdown.

**Dependencies:** Task 3 (Executor interface)

**Files:**

- Create: `internal/agents/worker_pool.go`
- Create: `internal/agents/worker_pool_test.go`

**Key Decisions / Notes:**

- `WorkerPool` struct:
  ```go
  type WorkerPool struct {
      executor Executor
      store    *Store
      work     chan *models.AgentRun // buffered to pool size
      wg       sync.WaitGroup
      size     int
  }
  ```
- `NewWorkerPool(executor, store, size int) *WorkerPool` — creates pool with `work` channel buffered to `size`.
- `Start()` — launches `size` worker goroutines. Each reads from `work` channel, calls `store.LoadExecutionContext`, then `executor.Execute`. On error, calls `store.FailRun`.
- **No public `Submit` method.** The engine writes directly to `pool.work` after claiming — see capacity-gated claiming in Task 5. This eliminates the claim/dispatch split bug: the engine only claims runs it has guaranteed capacity to dispatch.
- `Available() int` — returns `cap(work) - len(work)` — how many runs the pool can accept right now. The engine calls this before `ClaimPendingRuns` to ensure every claimed run has a guaranteed worker slot.
- `Dispatch(run *AgentRun)` — writes run to work channel. **Panics** if channel is full — this is a programming error (engine must check `Available()` first). The panic is a safety net, not expected flow.
- `Stop()` — closes work channel, waits for all workers to finish (graceful drain).
- Workers catch panics via `defer recover()` and fail the run instead of crashing.
- Follow `scheduler.go` lifecycle pattern (Start/Stop/WaitGroup).

**Definition of Done:**

- [ ] Worker pool starts N goroutines
- [ ] `Available()` accurately reports remaining capacity
- [ ] `Dispatch` sends runs to workers
- [ ] Workers call `LoadExecutionContext` then `Execute`
- [ ] Workers catch panics and fail the run
- [ ] `Stop` drains in-flight work before returning
- [ ] All tests pass

**Verify:**

- `cd /Users/bharrington/Projects/redhat/chatui/chatplatform && go test ./internal/agents/... -run TestWorkerPool -v`

---

### Task 5: Engine + Submit Hook + Server Integration

**Objective:** Build the orchestrator that polls for pending runs, dispatches to the worker pool, provides a `SubmitRun` hook for immediate execution, and wire into the server.

**Dependencies:** Task 1 (ClaimPendingRuns), Task 4 (WorkerPool)

**Files:**

- Create: `internal/agents/engine.go`
- Create: `internal/agents/engine_test.go`
- Modify: `cmd/server/main.go`

**Key Decisions / Notes:**

- `EngineConfig` struct:
  ```go
  type EngineConfig struct {
      Store            *Store
      MCPStore         *mcpctrl.Store
      ProviderRegistry *llm.ProviderRegistry
      SessionFactory   *mcp.SessionFactory
      ModelStore       *admin.ModelStore
      AuditLogger      *audit.Logger // optional, nil = no audit trail
      MaxWorkers       int           // default: 5
      PollInterval     time.Duration // default: 10s
      ClaimBatchSize   int           // default: 5
  }
  ```
- `Engine` struct owns a `WorkerPool` and runs a polling loop.
- `Start(ctx)` — creates `LLMExecutor` with dependencies, creates `WorkerPool`, starts workers, starts polling goroutine.
- **Capacity-gated polling loop:** ticker-based (like scheduler). Each cycle: (1) check `pool.Available()` — if 0, skip (all workers busy, pending runs stay pending until next cycle). (2) Call `ClaimPendingRuns(ctx, min(claimBatchSize, available))` — only claim as many runs as the pool has guaranteed capacity for. (3) Call `pool.Dispatch(run)` for each claimed run — guaranteed to succeed because we only claimed `available` many, and only the engine goroutine writes to the work channel. This eliminates the claim/dispatch split bug: a claimed run is always dispatched to a worker.
- `SubmitRun(runID uuid.UUID)` — sends a signal on a wake-up channel. The polling goroutine selects on both the ticker and the wake-up channel. On wake-up, it runs an immediate claim cycle. This is the **minimal hook for interface invocation** — the interface handler (later plan) just calls `engine.SubmitRun(runID)` after creating a pending run.
- `Stop()` — cancels context, stops worker pool, waits.
- **Server wiring** (`cmd/server/main.go:439-448`): after creating `agentStore` and `agentScheduler`, create and start the engine:
  ```go
  mcpStore := mcpctrl.NewStore(rt.DB.Pool.Pool)
  mcpSessionFactory := mcp.NewSessionFactory(vaultClient)
  modelStore := admin.NewModelStore(rt.DB.Pool.Pool)
  agentEngine := agents.NewEngine(agents.EngineConfig{
      Store:            agentStore,
      MCPStore:         mcpStore,
      ProviderRegistry: providerRegistry,
      SessionFactory:   mcpSessionFactory,
      ModelStore:        modelStore,
      MaxWorkers:       5,
      PollInterval:     10 * time.Second,
  })
  agentEngine.Start(ctx)
  defer agentEngine.Stop()
  ```
  **Important:** `mcpStore` is currently created at line 410 inside the `MCPGovernance` capability guard. The engine's `mcpStore` must be created **outside** that guard, inside the same `if rt.DB.Pool != nil` block where `agentStore` is created (line 436-445). The engine should start unconditionally when Postgres is available — runs can exist without MCP governance being enabled. Creating a second `mcpctrl.NewStore(pool)` is cheap (it's just a struct with a pool ref).

**Definition of Done:**

- [ ] Engine polls for pending runs on configured interval
- [ ] Engine claims and dispatches runs to worker pool
- [ ] `SubmitRun` triggers an immediate claim cycle
- [ ] Engine starts and stops gracefully (no goroutine leaks)
- [ ] Engine is wired into `cmd/server/main.go`
- [ ] `go build ./cmd/server/...` succeeds
- [ ] All tests pass

**Verify:**

- `cd /Users/bharrington/Projects/redhat/chatui/chatplatform && go test ./internal/agents/... -run TestEngine -v`
- `cd /Users/bharrington/Projects/redhat/chatui/chatplatform && go build ./cmd/server/...`

---

### Task 6: Cancellation + Timeouts + Startup Recovery

**Objective:** Implement per-run cancellation propagation, execution timeouts, and recovery of orphaned runs on server startup.

**Dependencies:** Task 5 (Engine)

**Files:**

- Modify: `internal/agents/engine.go`
- Modify: `internal/agents/executor.go`
- Modify: `internal/agents/store_runs.go`
- Modify: `internal/agents/handler.go` (add CancelNotifier interface + WithCancelNotifier)
- Modify: `internal/agents/handler_runs.go` (call notifier in HandleCancelRun)
- Modify: `cmd/server/main.go` (wire handler with engine as CancelNotifier)
- Modify: `internal/agents/engine_test.go`

**Key Decisions / Notes:**

- **Cancellation:**
  - Engine maintains a `map[uuid.UUID]context.CancelFunc` of active run contexts (mutex-protected).
  - When a worker starts executing a run, register its cancel func. Remove on completion.
  - Add `Engine.CancelRun(runID uuid.UUID)` — looks up the cancel func and calls it. The executor's context is cancelled, causing the tool loop to exit.
  - The existing `Store.CancelRun` (HTTP handler) only sets DB status. The engine's `CancelRun` cancels the context. Wire them: either the engine polls for cancelled runs, or the HTTP handler calls `engine.CancelRun` directly.
  - Define a `CancelNotifier` interface in the agents package: `type CancelNotifier interface { CancelRun(runID uuid.UUID) }`. Add to `Handler` via `WithCancelNotifier(n CancelNotifier) *Handler` (same `With-` pattern as other optional dependencies). The handler calls `notifier.CancelRun(runID)` after `store.CancelRun` succeeds. `Engine` implements `CancelNotifier`. In tests, notifier is nil (no engine needed).
- **Cancellation contract with executor:** The executor (Task 3) already handles `context.Canceled` correctly — it skips state transitions and returns nil. The engine's responsibility is: (1) register the cancel func when dispatching, (2) call it when `CancelRun` is invoked, (3) clean up the map entry when the worker finishes (regardless of outcome). The handler's responsibility is: (1) set DB status to cancelled via `store.CancelRun`, (2) notify engine via `CancelNotifier.CancelRun`. **Ordering: DB first, then engine — always.** The handler calls `store.CancelRun` (transitions `running→cancelled` in DB), then calls `engine.CancelRun` (cancels the context). The executor detects `context.Canceled`, finds the row already `cancelled`, and skips state transitions. No race exists because the handler sequences these calls.
  - **Concurrent timeout + cancel race:** If the execution timeout fires at the same moment as a cancel request: (a) timeout may call `FailRun` (`running→failed`) before the handler's `store.CancelRun` runs — the handler's cancel then returns the "not found or invalid state" error, and the handler returns 409 to the client (correct — the run already failed, it wasn't cancelled). (b) handler's `store.CancelRun` may run first (`running→cancelled`), then the executor detects `context.Canceled` (from engine cancel) and skips `FailRun` — correct. Both orderings produce correct end states.
  - **Note on `store.CancelRun` error handling:** The current `CancelRun` (`store_runs.go:225`) returns an error when `RowsAffected() == 0` (row not in `pending` or `running`). The handler already returns 409 Conflict for this case (`handler_runs.go:363`). No change needed — if the run is already in a terminal state when the cancel arrives, the 409 tells the client truthfully.
- **Timeouts:**
  - `LLMExecutor.Execute` wraps the run context with `context.WithTimeout(ctx, timeout)`.
  - Timeout resolution: `ExecutionContract` could specify a timeout (add later), for now use a default of 5 minutes.
  - On timeout (`context.DeadlineExceeded`), the executor calls `FailRun` with "execution timeout exceeded" — this is distinct from cancellation (`context.Canceled`), which skips state transitions.
- **Startup recovery:**
  - `Engine.Start` calls `RecoverOrphanedRuns(ctx)` before starting the polling loop.
  - `RecoverOrphanedRuns` queries `SELECT id FROM agent_runs WHERE status='running' AND started_at < NOW() - INTERVAL '10 minutes'` and fails them with "server restarted — run was orphaned".
  - Add `Store.FailOrphanedRuns(ctx, olderThan time.Duration) (int, error)`.

**Definition of Done:**

- [ ] Cancelling a run via API stops the executing tool loop
- [ ] Cancelled run does NOT attempt FailRun/CompleteRun (no ErrInvalidState)
- [ ] Cancelled run does best-effort event flush with background context
- [ ] Runs that exceed the timeout are failed with "execution timeout exceeded" (DeadlineExceeded, not Canceled)
- [ ] Concurrent cancel during execution handles race gracefully (ErrInvalidState from FailRun is logged, not propagated)
- [ ] Orphaned running runs are recovered on engine startup
- [ ] Cancellation map is cleaned up on run completion (no memory leak)
- [ ] All tests pass

**Verify:**

- `cd /Users/bharrington/Projects/redhat/chatui/chatplatform && go test ./internal/agents/... -run TestCancel -v`
- `cd /Users/bharrington/Projects/redhat/chatui/chatplatform && go test ./internal/agents/... -run TestTimeout -v`
- `cd /Users/bharrington/Projects/redhat/chatui/chatplatform && go test ./internal/agents/... -run TestRecoverOrphaned -v`

## Open Questions

None — all architectural decisions resolved via user input.

## Deferred Ideas

- **Multi-instance deployment:** Replace `FOR UPDATE SKIP LOCKED` polling with a distributed claim mechanism (Redis, advisory locks). The worker pool + executor abstraction supports this without changes.
- **Run streaming:** Add WebSocket/SSE endpoint for clients to watch run execution in real-time. The `RunEventRecorder` already captures events — stream them to connected clients.
- **Usage/billing tracking:** Extend the executor to record token usage via the existing `usage.Store`.
- **Retry policy:** Add configurable retry on transient failures (MCP server unreachable, provider rate limit). Currently runs fail on first error.
- **Execution contract timeout field:** Add `Timeout` to `ExecutionContract` so blueprint authors can specify per-blueprint execution limits.

## Implementation Deviations

This section documents where the shipped implementation diverged from the original plan. The original plan text is preserved above for historical context.

### Authorization Model: Initiating-User Subject vs. Workspace-Scoped Principal

**Planned (Task 3, lines 272-279):**
- MCP tool authorization uses a workspace-scoped execution principal
- `SubjectType="workspace"` and `SubjectID=run.WorkspaceID.String()`
- Rationale: Tools are resolved dynamically from workspace MCP assignments (not frozen at install time), so authorization should happen at execution time under workspace authority, analogous to GitHub Actions

**Shipped (`internal/agents/executor.go:100-139`):**
- MCP tool authorization uses the initiating user as the subject
- `SubjectType="user"` and `SubjectID=run.InitiatedBy.String()`
- Authorization checks `mcp_server:invoke` via the `workspace->use_tools` SpiceDB chain (user must have `tool_user` relation on workspace)
- If `run.InitiatedBy` is nil (scheduled/headless runs), tool authorization fails and returns "permission denied" as a tool result (run continues but cannot invoke tools)

**Why the deviation:**
- SpiceDB schema requires user or service_account subjects for the `invoke` permission
- The `workspace->use_tools` relation chain enforces that the workspace grants tool access, but the subject must still be a user/service_account
- Workspace-scoped principal would require schema changes to support workspace-as-subject for `invoke` checks

**Security implications:**
- Workspace-level permission control is preserved: users without `tool_user` on the workspace cannot invoke tools even if they initiate runs
- Scheduled/headless runs (no initiating user) cannot invoke tools unless the schema adds service-account-based run execution
- Tool access is tied to the user who initiated the run, not the workspace boundary

### Audit Attribution: Initiating-User vs. Workspace Actor

**Planned (Task 3, line 279):**
- Audit events for MCP tool calls use actor type `"workspace"` with `run.WorkspaceID` as actor ID
- `run.InitiatedBy` included in event detail for traceability

**Shipped (`internal/agents/executor.go:111-139`, `internal/mcp/tool_loop.go:270-282`):**
- Audit events use actor type `"user"` with `run.InitiatedBy` as actor ID
- Attribution follows the same initiating-user model as authorization

**Why the deviation:**
- Consistent with the authorization model: the user who initiated the run is the authorization subject, so they are also the audit actor
- Simplifies audit trail interpretation: tool invocations are attributed to the human/service who triggered the run

### SubjectType/SubjectID Override Fields: Present but Unused for Workspace Auth

**Planned (Task 3, line 274-276):**
- Add `SubjectType` and `SubjectID` override fields to `StreamWithToolLoopParams`
- Executor sets these to `"workspace"` and `run.WorkspaceID.String()`

**Shipped (`internal/mcp/tool_loop.go:67-68`, `internal/agents/executor.go:137-138`):**
- Override fields exist in `StreamWithToolLoopParams`
- Tool loop checks and uses them if set (lines 173-175 for authz, lines 270-272 for audit)
- Executor sets them to `"user"` and `run.InitiatedBy.String()`, not workspace values
- Fields remain available for future workspace-scoped or service-account-scoped execution models

**Impact:**
- The infrastructure for override-based subject selection is in place
- Switching to workspace-scoped auth would require (1) SpiceDB schema changes, (2) changing two lines in `executor.go` to set `SubjectType="workspace"` and `SubjectID=workspaceID`
