# AI Gateway Routing Metadata and Telemetry Implementation Plan

Created: 2026-04-26
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 4
Worktree: No
Type: Feature

## Summary

**Goal:** Make routing behavior observable to clients and operators (Phase 8B / `AGW-R11`,
Phase 7 "Operational Hardening" in the
[original roadmap](2026-04-25-aigateway-library-and-rebac-roadmap.md)).

**Delivers:**
- Versioned response headers (`X-Gateway-Version: 1`) with 5 always-present + 2 conditional
  routing fields
- OTel span attributes at routing time; per-attempt span events at completion time
- Prometheus counters and histograms for routing outcomes
- Structured route execution logging
- Router filter trace surfacing which candidates were excluded and why
- Usage record enrichment for user-principal paths
- Streaming goroutine context-awareness fix (pre-existing leak risk)

**Does NOT deliver (traced per `AGW-R13`):**
| Item | Why | Destination |
|------|-----|-------------|
| Dedicated audit subsystem | No audit store exists | Future observability phase |
| Service-account usage persistence | Log-only (`usage.go:81`); needs `AGW-R6` Phase 8 | `AGW-R6` |
| Pre-route failure telemetry | Before routing; no RouteOutcome | Separate if needed |
| Route execution record DB persistence | Needs dedicated schema | Future migration |
| Optional response-body metadata | Closure plan line 360 — protocol-compatible | Future `/responses` enrichment |

**Architecture:** Two recording points per closure plan lines 367, 371:
1. **Routing-time:** `RouteOutcome` on result types → headers + OTel span attributes
2. **Completion-time:** `TelemetryRecorder.RecordCompletion` → metrics + logging + per-attempt
   OTel events. Called by runtime before returning (sync) or after stream drain (streaming).
   Runtime owns all telemetry — handlers never call TelemetryRecorder.

**Parent references:**
- [Roadmap](2026-04-25-aigateway-library-and-rebac-roadmap.md) — `AGW-R11` Phase 7;
  `pkg/aigateway/telemetry/` (line 179); protocol/openai owns response rendering (line 200)
- [Closure plan](2026-04-26-aigateway-remaining-requirements-closure.md) — Phase E (R11)
- [Phase C (VERIFIED)](2026-04-26-aigateway-catalog-identity-migration.md) — `ResolvedModel` is
  canonical request identity; dual-write in place; `X-Gateway-Model` can carry resolved identity

## Requirements Carried Forward

### Delivered

| ID | Delivery | What is NOT delivered |
|----|----------|---------------------|
| `AGW-R11` | **Partial** — headers, metrics, traces, logging, filter trace, usage enrichment | Audit subsystem, service-account persistence, pre-route telemetry, response-body metadata |
| `AGW-R12` | **Partial** — `pkg/aigateway/telemetry/` (roadmap line 179); header helper in `pkg/aigateway/protocol/openai/` (roadmap line 200) | Full `internal/platform/aigateway/` split deferred |
| `AGW-R13` | **Met** | — |

### Deferred

| ID | Item | Destination |
|----|------|-------------|
| `AGW-R11` | Audit subsystem | Future: dedicated audit service/table |
| `AGW-R11` | Service-account usage persistence | `AGW-R6` Phase 8 |
| `AGW-R11` | Pre-route failure telemetry | Separate observability phase |
| `AGW-R11` | Response-body metadata | Future `/responses` enrichment |
| `AGW-R11` | Route execution record DB persistence | Future migration |

**Traceability note:** The closure plan (line 371) calls for "an internal route execution record
for postmortems and analytics." This plan delivers that as `LogRouteOutcome` — one structured
JSON log entry per completed request containing the full routing trace (provider, deployment,
model, fallback, retry count, degraded status, all attempts including skipped candidates with
reasons). The log IS the route execution record. DB persistence of that record is deferred.

## Prerequisites

Phase 8A (`AGW-R10`) delivered the execution loop, types, and explicit TODO markers for 8B:
- `RoutePlan`, retry/fallback loop, `HealthTracker`, `HealthFilter`, `PriorityScorer`
- `RouteOutcome`/`RouteAttempt` types with `Degraded` field (intended for 8B)
- `RouteOutcome` on `ExecuteResult` — partial, TODO at runtime.go:199-210
- `RouteOutcome` on `StreamResult` — `nil`, TODO at runtime.go:551
- `ClassifyError` — retryable: 429, 500-504, timeouts, net errors

Phase C (`AGW-R8`, VERIFIED) delivered:
- `ResolvedModel` with `UpstreamModelID`, `OfferingID`, `ModelFamilyID`, `ProviderName`
- Dual-write migration for usage rows
- Runtime resolves through catalog before routing

## Design Decisions (all resolved)

### D1: Runtime owns all telemetry — handlers never call TelemetryRecorder

Runtime calls `TelemetryRecorder.RecordCompletion` before returning on ALL post-route paths
(success, fallback, all-failed, non-retryable, post-route policy denial, context cancel). Handlers
only read `RouteOutcome` for headers on success. No `RouteError` typed wrapper needed. This
eliminates the carrier question and the telemetry ownership confusion.

**Post-route failure paths that get telemetry** (all return from inside the routing loop):
- Post-route policy denial (runtime.go:180) — RouteOutcome has current deployment + prior attempts
- Non-retryable error (runtime.go:233) — RouteOutcome has current deployment attempt
- Context cancellation (runtime.go:226) — RouteOutcome has attempts so far
- All-deployments-failed (runtime.go:239) — RouteOutcome has all attempts

Each of these calls `RecordCompletion` with `FinalStatus: "error"` before returning.

### D2: OTel — two recording points

```go
type TelemetryRecorder interface {
    AnnotateRouting(ctx context.Context, outcome *core.RouteOutcome)
    RecordCompletion(ctx context.Context, outcome *core.RouteOutcome)
}
```

- `AnnotateRouting`: OTel span attributes. Called at routing commit (sync: after loop selects
  deployment; streaming: at first-chunk receipt, before forwardStream returns).
- `RecordCompletion`: Prometheus metrics + structured log + per-attempt OTel events. Called after
  execution completes (sync: before Execute returns; streaming: after goroutine drain).

### D3: Header count

Normal success: **5 headers** (Version, Provider, Deployment, Model, RetryCount).
Fallback: **6** (+Fallback). Degraded: **+1** (+Degraded). Max = 7.
`X-Gateway-Fallback` and `X-Gateway-Degraded` are absent when not applicable.

### D4: Feature flag — disabled by default

`GATEWAY_HEADERS_ENABLED=true` to enable. Default: headers OFF. Staged rollout per closure plan
line 480. Telemetry (metrics/traces/logs) always emits regardless.

### D5: X-Gateway-Degraded — implemented via health threading

`PriorityScorer.healthScore` already queries `HealthTracker.GetHealth(deploymentID)`.
Thread health state: `ScoredCandidate` gains `HealthStatus` field, `RoutePlanner.Plan` copies
it to `RouteDecision`, runtime copies to `RouteOutcome.Degraded`. No runtime-to-router health
query needed — health state flows through the existing planning pipeline.

### D6: X-Gateway-Model maps to ResolvedModel.UpstreamModelID

Phase C is VERIFIED. The closure plan (line 350) says "final model / offering identity."
`ResolvedModel` has two identity fields: `UpstreamModelID` (the model string the provider
executes — e.g., `"gpt-4o"`, `"models/gemini-2.5-flash"`) and `OfferingID` (internal UUID FK
to `provider_models`). `X-Gateway-Model` carries `UpstreamModelID` because it is the
client-meaningful resolved identity — what the client asked for after alias resolution, and
what the provider executed. `OfferingID` is an internal FK with no meaning to API consumers.
`X-Gateway-Deployment` (`RouteDecision.DeploymentID`, also `provider_models.id`) provides the
specific offering context. Together, `X-Gateway-Model` + `X-Gateway-Deployment` satisfy the
"final model / offering identity" requirement: the model name and the specific deployment
(offering) that served it.

### D7: Filter trace via TracingFilter

```go
type TracingFilter interface {
    FilterWithTrace(ctx context.Context, candidates []core.Deployment) (
        passed []core.Deployment, filtered []core.FilteredCandidate, err error)
}
```

Both `HealthFilter` and `AuthorizationCandidateFilter` implement `TracingFilter`:
- HealthFilter: reasons "unhealthy", "degraded+excluded", "cooldown"
- AuthorizationCandidateFilter: reason "unauthorized"
- Other filters: `applyFilters` diffs input/output, generic "removed by {type}"

### D8: Streaming goroutine fix — context-aware sends

Pre-existing bug: handler returns on write failure (handler.go:197-199), `forwardStream`
goroutine blocks on `outChunks <- chunk` when buffer fills. Fix: context-aware sends:

```go
select {
case outChunks <- chunk:
case <-ctx.Done():
    return // context canceled, stop forwarding
}
```

This unblocks the goroutine when the request context cancels (Go HTTP server cancels
`r.Context()` when `ServeHTTP` returns — documented guarantee, not an assumption).

**Context for post-drain work:** The goroutine must NOT pass the canceled request context to
DB-writing code (`store.RecordWithActor` → `pool.Exec(ctx)` would fail). Instead, create a
detached context that preserves the OTel trace span but not the cancellation signal:

```go
detachedCtx := trace.ContextWithSpan(context.Background(), trace.SpanFromContext(ctx))
```

Use `detachedCtx` for `recordUsage` and `RecordCompletion` after drain. This preserves trace
correlation while allowing DB writes and telemetry to complete after the handler returns.
The existing `context.Background()` at runtime.go:318 was intentional — it must stay
background-based but gain the trace span.

Also add Flusher pre-check before `ExecuteStream` to eliminate `NewSSEWriter` failure path.

### D9: Headers in `pkg/aigateway/protocol/openai/`

Per roadmap line 200-206: protocol/openai owns "OpenAI response rendering." Headers are response
rendering. `setGatewayHeaders` goes in `pkg/aigateway/protocol/openai/headers.go`.
`internal/openaicompat/` handlers call it as a thin adapter.

### D10: Skipped RouteAttempt fields

For candidates removed by filters: `DeploymentID` and `ProviderName` from
`FilteredCandidate`, `ModelID` from `core.Deployment.ModelID` (available on filtered candidate),
`AttemptNum = 0`, `Duration = 0`, `ErrorClass = ""`, `Skipped = true`, `SkipReason` from filter.

### D11: Usage rollback safety

**Deployment order:** Migration runs FIRST (CI/CD pipeline), then code deploys. Standard practice.
The INSERT gains the new `route_metadata` column; since migration already ran, the column exists.

**Rollback order:** Roll back code FIRST (removes column reference from INSERT), then drop column.

**Schema detection fallback** (if migration-first cannot be guaranteed): At `UsageAdapter`
initialization, query `information_schema.columns` once for the `route_metadata` column.
Cache the result in a `hasRouteMetadata bool` field. Use two INSERT paths:
- `hasRouteMetadata=true` → include `route_metadata` in INSERT
- `hasRouteMetadata=false` → use existing INSERT (no new column)

This is a one-time startup check, not per-request. The adapter caches the result for the
process lifetime.

### D12: Scope of "every request" in acceptance criteria

"Every request **that reaches the routing phase**" — including requests where all candidates are
filtered out. Pre-route failures (preflight policy, resolver, pricing, budget) happen before the
router runs. They are outside R11 scope. But route-not-found AFTER filtering IS within scope:
the router ran, candidates were listed, filters removed them. The filter trace exists and is the
most valuable observability signal for this case.

**All-filtered-out path:** Router wraps the `ErrRouteNotFound` error in a typed
`FilteredRouteError{Err error, FilteredCandidates []core.FilteredCandidate}`. Runtime extracts
via `errors.As`, builds `RouteOutcome` with `FinalStatus: "error"`, only skipped `RouteAttempt`
entries from the filter trace, and calls `RecordCompletion`.

## Header Contract (v1)

| Header | Value | When present |
|--------|-------|-------------|
| `X-Gateway-Version` | `"1"` | Every successful response |
| `X-Gateway-Provider` | Provider name from `RouteDecision.ProviderName` | Every successful response |
| `X-Gateway-Deployment` | Deployment UUID from `RouteDecision.DeploymentID` | Every successful response |
| `X-Gateway-Model` | `ResolvedModel.UpstreamModelID` (canonical per Phase C) | Every successful response |
| `X-Gateway-Retry-Count` | Total non-skipped attempts across all deployments − 1 | Every successful response |
| `X-Gateway-Fallback` | `"true"` | Only when fallback used |
| `X-Gateway-Degraded` | `"true"` | Only when serving deployment was degraded |

Normal = 5 headers. Fallback = 6. Degraded = 6. Both = 7.
Error responses = 0 `X-Gateway-*` headers.

**Feature flag:** `GATEWAY_HEADERS_ENABLED=true` to enable (default: OFF).
**CORS:** `ExposedHeaders` in `cmd/server/main.go:140`.
**RetryCount:** Total non-skipped attempts − 1 across ALL deployments. Skipped candidates excluded.

## Progress Tracking

- [x] Task 1: Thread health state and filter trace through routing pipeline
- [x] Task 2: Complete RouteOutcome on all post-route paths
- [x] Task 3: Streaming goroutine context-awareness fix
- [x] Task 4: TelemetryRecorder (two methods) and runtime integration
- [x] Task 5: Telemetry package (metrics, tracing, logging)
- [x] Task 6: Header helper in protocol/openai + handler integration
- [x] Task 7: Wire TelemetryAdapter, CORS, feature flag in main.go
- [x] Task 8: Usage enrichment with route_metadata column
- [x] Task 9: Integration tests

**Total Tasks:** 9 | **Completed:** 9 | **Remaining:** 0

## Implementation Tasks

### Task 1: Thread health state and filter trace through routing pipeline

**Objective:** Make health state and filter reasons available in RoutePlan/RouteOutcome.

**Dependencies:** None

**Files:**
- Modify: `pkg/aigateway/core/types.go` — `FilteredCandidate` type
- Modify: `pkg/aigateway/runtime/interfaces.go` — `FilteredCandidates` on `RoutePlan`;
  `Degraded bool` on `RouteDecision`
- Create: `pkg/aigateway/router/tracing_filter.go` — `TracingFilter` interface
- Modify: `pkg/aigateway/router/router.go` — `applyFilters` uses TracingFilter
- Modify: `pkg/aigateway/router/health.go` — HealthFilter implements TracingFilter
- Modify: `pkg/aigateway/router/filter.go` — AuthorizationCandidateFilter implements TracingFilter
- Modify: `pkg/aigateway/router/scorer.go` — `ScoredCandidate` gains `HealthStatus`
- Modify: `pkg/aigateway/router/planner.go` — `RouteDecision.Degraded` set from `ScoredCandidate`
- Tests: `router_test.go`, `health_test.go`, `planner_test.go`

**Implementation:**
- `FilteredCandidate{DeploymentID, ProviderName, ModelID, FilterName, Reason string}` in core
- `TracingFilter` interface (see D7); HealthFilter + AuthorizationCandidateFilter implement it
- `ScoredCandidate.HealthStatus DeploymentStatus` set by PriorityScorer
- `RoutePlanner.Plan` sets `RouteDecision.Degraded = (scored.HealthStatus == StatusDegraded)`
- `RoutePlan.FilteredCandidates` populated from `applyFilters`
- All-filtered-out (router.go:129): wrap `ErrRouteNotFound` in `FilteredRouteError{Err,
  FilteredCandidates}` so runtime can extract filter trace even when no plan is created

**DoD:**
- [ ] HealthFilter returns "unhealthy"/"degraded+excluded"/"cooldown" reasons
- [ ] AuthorizationCandidateFilter returns "unauthorized" reasons
- [ ] RouteDecision.Degraded set from health state
- [ ] RoutePlan.FilteredCandidates populated
- [ ] All-filtered-out returns FilteredRouteError with complete filter trace
- [ ] All existing router/health/planner tests pass

**Verify:** `go test ./pkg/aigateway/router/... -v`

---

### Task 2: Complete RouteOutcome on all post-route paths

**Objective:** Replace 8A TODO markers. Build RouteOutcome on every path that reaches routing.

**Dependencies:** Task 1

**Files:**
- Modify: `pkg/aigateway/runtime/runtime.go` — Execute, ExecuteStream, attemptWithRetries,
  tryStreamWithRetries
- Modify: `pkg/aigateway/runtime/interfaces.go` — fix StreamResult.RouteOutcome comment
- Modify: `pkg/aigateway/runtime/runtime_test.go`

**Implementation:**
- `attemptWithRetries` → `(*ChatCompletion, []core.RouteAttempt, error)` with per-attempt timing
- `tryStreamWithRetries` → `(*StreamResult, []core.RouteAttempt, error)`
- Outer loop accumulates `[]RouteAttempt`. FilteredCandidates → `RouteAttempt{Skipped:true}`
  entries (see D10 for field values: `ModelID` from `FilteredCandidate.ModelID`, `AttemptNum=0`).
- `RouteOutcome.Degraded` copied from `RouteDecision.Degraded`
- `RetryCount` = total non-skipped attempts − 1

**All post-route paths produce RouteOutcome (7 paths):**
- Sync success/fallback: fully populated (replaces TODO runtime.go:199-212)
- Streaming: header fields populated before forwardStream returns (replaces nil at runtime.go:551)
- Post-route policy denial (runtime.go:180): outcome with attempts so far, FinalStatus="error"
- Non-retryable (runtime.go:233): outcome with current attempt, FinalStatus="error"
- Context cancel (runtime.go:226): outcome with attempts so far, FinalStatus="error"
- All-deployments-failed (runtime.go:239): outcome with all attempts, FinalStatus="error"
- All-filtered-out (route returns FilteredRouteError): runtime extracts via `errors.As`,
  builds outcome with only skipped RouteAttempt entries, FinalStatus="error"

**DoD:**
- [ ] RouteOutcome on ALL post-route paths (7 paths listed above)
- [ ] StreamResult.RouteOutcome non-nil before return
- [ ] Skipped candidates as RouteAttempt (ModelID from Deployment, AttemptNum=0)
- [ ] Degraded threaded from RouteDecision
- [ ] All existing runtime tests pass

**Verify:** `go test ./pkg/aigateway/runtime/... -v`

---

### Task 3: Streaming goroutine context-awareness fix

**Objective:** Fix pre-existing goroutine leak. Ensure telemetry/usage recording completes
even when handler returns early on write failure.

**Dependencies:** None (pre-existing bug fix, independent of other tasks)

**Files:**
- Modify: `pkg/aigateway/runtime/runtime.go` — `forwardStream` goroutine
- Modify: `internal/openaicompat/handler.go` — Flusher pre-check before ExecuteStream
- Modify: `internal/openaicompat/responses.go` — same
- Tests: runtime_test.go, handler_test.go

**Implementation:**
- `forwardStream` goroutine: replace `outChunks <- chunk` with context-aware send (see D8)
- When context cancels, goroutine stops forwarding, still completes health report + usage
  recording (existing behavior preserved, just unblocked)
- Handlers: add `if _, ok := w.(http.Flusher); !ok { error 500; return }` before ExecuteStream
  (eliminates NewSSEWriter failure path entirely)

**DoD:**
- [ ] forwardStream goroutine uses `select` with `ctx.Done()` on channel sends
- [ ] Post-drain work uses detached context (`trace.ContextWithSpan(context.Background(), ...)`)
- [ ] Goroutine completes health/usage/telemetry even after handler returns
- [ ] Flusher pre-check in both streaming handlers
- [ ] Test: handler returns on write failure, goroutine still records usage
- [ ] Test: verify `ctx.Done()` unblocks goroutine (relies on Go HTTP server context cancel)

**Verify:** `go test ./pkg/aigateway/runtime/... ./internal/openaicompat/... -v`

---

### Task 4: TelemetryRecorder (two methods) and runtime integration

**Objective:** Completion-time and routing-time telemetry hooks. Fix context.Background.

**Dependencies:** Tasks 2, 3

**Files:**
- Modify: `pkg/aigateway/runtime/interfaces.go` — `TelemetryRecorder` (see D2)
- Modify: `pkg/aigateway/runtime/runtime.go` — `WithTelemetryRecorder`, call sites, context fix
- Modify: `pkg/aigateway/runtime/runtime_test.go`

**Implementation:**
- Two-method interface (see D2): `AnnotateRouting` + `RecordCompletion`
- `WithTelemetryRecorder` functional option; nil → no-op
- Runtime calls (see D1):
  - **Sync success/fallback:** `AnnotateRouting` then `RecordCompletion` before return
  - **Sync all-failed/non-retryable/policy/cancel:** `RecordCompletion` (no AnnotateRouting —
    headers aren't set on errors) before return
  - **Streaming:** `AnnotateRouting` before `forwardStream` returns; `RecordCompletion` inside
    goroutine after drain with updated `TotalLatency`/`FinalStatus`
- Fix `context.Background()` at runtime.go:318: use detached context with trace span
  (`trace.ContextWithSpan(context.Background(), trace.SpanFromContext(ctx))`) for `recordUsage`
  and `RecordCompletion` in forwardStream goroutine. Preserves OTel correlation without
  failing DB writes on canceled request context.

**DoD:**
- [ ] AnnotateRouting called at routing time (sync success + streaming)
- [ ] RecordCompletion called on ALL post-route paths (7 paths from Task 2)
- [ ] Streaming: RecordCompletion in goroutine after drain
- [ ] Request context used (not context.Background)
- [ ] Nil recorder → no panic

**Verify:** `go test ./pkg/aigateway/runtime/... -v`

---

### Task 5: Telemetry package (metrics, tracing, logging)

**Objective:** `pkg/aigateway/telemetry/` per roadmap line 179.

**Dependencies:** Task 4 (interface definition)

**Files:**
- Create: `pkg/aigateway/telemetry/telemetry.go`
- Create: `pkg/aigateway/telemetry/telemetry_test.go`

**Implementation — concrete API:**
- `NewMetrics(prometheus.Registerer) *Metrics` — registers 3 metrics
- `func (m *Metrics) ObserveOutcome(outcome *core.RouteOutcome)` — counters + histograms
- `func AnnotateSpan(ctx, outcome)` — OTel span attributes (`aigateway.route.*`)
- `func AddAttemptEvents(ctx, outcome)` — per-attempt OTel events (including skipped: AttemptNum=0)
- `func LogRouteOutcome(logger, outcome)` — structured log

Prometheus: `aigateway_requests_total` (provider, fallback_used, status — no UUID),
`aigateway_routing_duration_seconds` (provider), `aigateway_request_duration_seconds` (provider, status).
Tests use `prometheus.NewRegistry()`.

**DoD:**
- [ ] 5 public functions with defined signatures
- [ ] 3 Prometheus metrics (no UUID on counters)
- [ ] OTel attributes + per-attempt events
- [ ] Structured log
- [ ] All nil-guarded
- [ ] Tests use NewRegistry (not default)

**Verify:** `go test ./pkg/aigateway/telemetry/... -v`

---

### Task 6: Header helper in protocol/openai + handler integration

**Objective:** `setGatewayHeaders` in `pkg/aigateway/protocol/openai/` per roadmap.
Handlers call it. Feature flag gated.

**Dependencies:** Task 2

**Files:**
- Create: `pkg/aigateway/protocol/openai/headers.go`
- Create: `pkg/aigateway/protocol/openai/headers_test.go`
- Modify: `internal/openaicompat/handler.go` — call setGatewayHeaders
- Modify: `internal/openaicompat/responses.go` — same
- Modify: handler/responses tests

**Implementation:**
- `oaiproto.SetGatewayHeaders(w, outcome, enabled)`: 5 always + Fallback + Degraded conditional
- Sync: set before `WriteJSON`
- Streaming: set AFTER `NewSSEWriter` (which cannot fail post-Task-3 Flusher pre-check),
  before first chunk write
- Nil outcome or enabled=false → no-op
- Feature flag: `os.Getenv("GATEWAY_HEADERS_ENABLED") == "true"`, read at handler construction

**DoD:**
- [ ] `SetGatewayHeaders` in `protocol/openai/headers.go` with tests
- [ ] 5-header normal, 6-header fallback, 7-header fallback+degraded
- [ ] Nil outcome → no-op; enabled=false → no-op
- [ ] Streaming: after NewSSEWriter, before first chunk
- [ ] Both handlers updated

**Verify:** `go test ./pkg/aigateway/protocol/openai/... ./internal/openaicompat/... -v`

---

### Task 7: Wire TelemetryAdapter, CORS, feature flag

**Objective:** Platform adapter, main.go wiring.

**Dependencies:** Tasks 5, 6

**Files:**
- Create: `internal/platform/aigateway/telemetry_adapter.go`
- Create: `internal/platform/aigateway/telemetry_adapter_test.go`
- Modify: `cmd/server/main.go`

**Implementation:**
- `TelemetryAdapter` implements `runtime.TelemetryRecorder`:
  - `AnnotateRouting` → `telemetry.AnnotateSpan`
  - `RecordCompletion` → `telemetry.ObserveOutcome` + `telemetry.AddAttemptEvents` +
    `telemetry.LogRouteOutcome`
- main.go: `NewMetrics(prometheus.DefaultRegisterer)`, adapter, `WithTelemetryRecorder`,
  env read `GATEWAY_HEADERS_ENABLED`, CORS `ExposedHeaders`

**DoD:**
- [ ] TelemetryAdapter with both methods, tested
- [ ] main.go wires adapter, CORS, feature flag
- [ ] `go build ./cmd/server/...` succeeds

**Verify:** `go test ./internal/platform/aigateway/... -v && go build ./cmd/server/...`

---

### Task 8: Usage enrichment with route_metadata column

**Objective:** Persist route metadata in user-principal usage records.

**Dependencies:** Task 2

**Files:**
- Modify: `pkg/aigateway/core/types.go` — route fields on UsageEvent
- Modify: `pkg/aigateway/runtime/runtime.go` — populate in recordUsage
- Modify: `internal/platform/aigateway/usage.go` — pass to store
- Modify: `internal/usage/store.go` — nullable `route_metadata JSONB` column
- Create: migration file
- Modify: `internal/platform/aigateway/adapters_test.go`

**Implementation:**
- `UsageEvent` gains `DeploymentID`, `FallbackUsed`, `RetryCount`
- `recordUsage` populates from RouteOutcome (nil-safe)
- Code tolerates missing column (see D11): write conditionally, deployed before migration
- Service accounts: route fields in existing `slog.Info` (no DB persistence)
- No route logging in UsageAdapter — telemetry package only (R12)
- Tests in `adapters_test.go`; store-level changes tested at store layer if adapter seam
  is not injectable (see finding 7 — test at appropriate seam)

**DoD:**
- [ ] UsageEvent route fields populated
- [ ] Migration adds nullable JSONB column
- [ ] Code tolerates missing column (rollback-safe)
- [ ] User records carry route metadata
- [ ] Service-account log includes route fields
- [ ] Tests at appropriate seam (adapters_test.go or store-level)

**Verify:** `go test ./pkg/aigateway/core/... ./internal/platform/aigateway/... ./internal/usage/... -v`

---

### Task 9: Integration tests

**Dependencies:** Tasks 4, 6, 7, 8

**Files:**
- Create: `internal/openaicompat/headers_integration_test.go`
- Additions to existing test files for cross-package verification

**Header matrix:**

Full 2×2×3 matrix (endpoint × mode × scenario) + edge cases:

| # | Endpoint | Mode | Scenario | Headers |
|---|----------|------|----------|---------|
| 1 | completions | sync | normal | 5 |
| 2 | completions | sync | fallback | 6 |
| 3 | completions | sync | fallback+degraded | 7 |
| 4 | completions | streaming | normal | 5 |
| 5 | completions | streaming | fallback | 6 |
| 6 | completions | streaming | fallback+degraded | 7 |
| 7 | responses | sync | normal | 5 |
| 8 | responses | sync | fallback | 6 |
| 9 | responses | sync | fallback+degraded | 7 |
| 10 | responses | streaming | normal | 5 |
| 11 | responses | streaming | fallback | 6 |
| 12 | responses | streaming | fallback+degraded | 7 |
| 13 | any | any | all-failed error | 0 |
| 14 | any | any | all-filtered-out (FilteredRouteError) | 0 (telemetry recorded) |
| 15 | any | streaming | non-Flusher | 500 before ExecuteStream |
| 16 | any | any | nil RouteOutcome | 0 |
| 17 | any | any | flag=false (default) | 0 |
| 18 | any | any | flag=true | 5+ |

**Cross-package verifications (in appropriate test files):**
- Runtime: TelemetryRecorder.RecordCompletion on all 7 post-route paths (incl. all-filtered-out)
- Runtime: AnnotateRouting on success paths only
- Runtime: goroutine completes telemetry after handler early return
- main.go: CORS ExposedHeaders includes all X-Gateway-* names (build test or main_test.go)
- main.go: Prometheus metrics registered on default registry
- Router: filter trace with specific reasons from HealthFilter and AuthFilter
- Usage: route_metadata written for user principals; log for service accounts

**DoD:**
- [ ] 18 header/edge-case matrix entries
- [ ] Runtime telemetry recording on all 6 post-route paths
- [ ] Goroutine drain test
- [ ] CORS, Prometheus, filter trace, usage tests in appropriate packages

**Verify:** `go test ./internal/openaicompat/... ./pkg/aigateway/runtime/... ./pkg/aigateway/router/... ./internal/platform/aigateway/... -v`

## Acceptance Criteria

1. Every request that reaches routing and succeeds has 5+ versioned `X-Gateway-*` headers
   (when feature flag enabled).
2. Every request that reaches the routing phase and completes (success, any post-route failure,
   or all-filtered-out) emits a completion-time telemetry record via `RecordCompletion`.
3. Operators can answer from telemetry: which deployment served, whether fallback/retry,
   whether degraded, why a candidate was skipped (specific reasons from HealthFilter + AuthFilter).
4. No `X-Gateway-*` headers on error responses. Streaming pre-checks Flusher.
5. User-principal usage records carry route metadata. Service-account logs include route fields.
6. Headers: versioned (v1), feature-flagged (default OFF), CORS-exposed.
7. Telemetry in `pkg/aigateway/telemetry/`; header helper in `pkg/aigateway/protocol/openai/` (R12).
8. Streaming goroutine uses context-aware sends; completes telemetry on handler early return.
9. No regression.
