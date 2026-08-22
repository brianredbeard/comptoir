# Phase 8B Implementation Progress

Started: 2026-04-27
Plan: docs/plans/2026-04-26-aigateway-routing-metadata-and-telemetry.md
Status: Complete (all 9 tasks landed; see docs/reviews/2026-04-27-phase-8b-code-review.md)

## Completed

### Task 1: Thread health state and filter trace through routing pipeline ✅

**Changes:**
- Added `FilteredCandidate` type to `pkg/aigateway/core/types.go`
- Added `FilteredCandidates []core.FilteredCandidate` to `RoutePlan`
- Added `Degraded bool` to `RouteDecision`
- Created `TracingFilter` interface in `router/tracing_filter.go`
- Implemented `FilterWithTrace` in `HealthFilter` with specific reasons: "unhealthy", "degraded+excluded", "cooldown"
- Implemented `FilterWithTrace` in `AuthorizationCandidateFilter` with reason: "unauthorized"
- Added `HealthStatus` field to `ScoredCandidate`, populated by `PriorityScorer`
- Threaded health state: `ScoredCandidate.HealthStatus` → `RouteDecision.Degraded` via `makeDecision`
- Created `FilteredRouteError` wrapper for all-filtered-out case
- Updated `Router.applyFilters` to return filter trace, wrap all-filtered-out error
- Updated `planner.Plan` signature to accept `filteredCandidates` parameter

**Tests:** All router tests pass (health_test.go, planner_test.go, router_test.go, scorer_test.go)

### Task 2: Complete RouteOutcome on all post-route paths ✅

- Modified `attemptWithRetries` to return `(resp, []core.RouteAttempt, error)`
- Updated `Execute` success path to:
  - Convert `FilteredCandidates` to skipped `RouteAttempt` entries (AttemptNum=0, Skipped=true)
  - Accumulate attempts from all deployments in `allAttempts []core.RouteAttempt`
  - Calculate `RetryCount` as non-skipped attempts - 1
  - Thread `Degraded` from `RouteDecision`
  - Populate `RouteOutcome.Attempts` with complete attempt history
- Added `ErrorClassString` helper to convert `ErrorClass` enum to string
- `RouteOutcome` now built and telemetry recorded on all post-route paths in both
  `Execute` and `ExecuteStream` (post-route policy denial, non-retryable, context
  cancel, all-failed, all-filtered-out, success)

## Completed (Tasks 3-9)

All remaining tasks landed and were reviewed in
`docs/reviews/2026-04-27-phase-8b-code-review.md`:

- Task 3: Streaming goroutine context-awareness fix ✅
- Task 4: TelemetryRecorder interface ✅
- Task 5: Telemetry package (`pkg/aigateway/telemetry/`) ✅
- Task 6: Headers in protocol/openai ✅
- Task 7: Wire adapter + CORS + feature flag ✅
- Task 8: Usage enrichment (`route_metadata` JSONB) ✅ (see follow-up — `degraded` was not actually persisted until 2026-08-22)
- Task 9: Integration tests ✅ (completed 2026-08-22 — see below)

## Task 9 status (completed 2026-08-22)

The full test surface required by the plan now exists.

**HTTP header matrix** — `internal/openaicompat/headers_integration_test.go`:
- 12 success cases via table-driven `TestGatewayHeaders_SuccessMatrix`
  (2 endpoints × 2 modes × 3 outcomes). Named subtests:
  `{chat,responses}/{sync,streaming}/{normal,fallback,fallbackDegraded}`.
  Each asserts exact values for the five baseline headers, presence of
  `X-Gateway-Fallback` only on fallback and `X-Gateway-Degraded` only on
  degraded routes, and — for streaming — that the baseline headers are present
  at the moment of the first SSE write.
- 6 edge cases:
  1. `TestGatewayHeaders_AllDeploymentsFail_NoHeaders`
  2. `TestGatewayHeaders_AllFilteredOut_NoHeadersButTelemetry`
  3. `TestGatewayHeaders_StreamingNoFlusher_500AndRuntimeNotInvoked`
  4. `TestGatewayHeaders_NilOutcome_NoHeaders`
  5. `TestGatewayHeaders_FlagDisabled_NoHeaders`
  6. `TestGatewayHeaders_FlagEnabled_BaselinePresent`

**Runtime terminal-path telemetry** — `pkg/aigateway/runtime/runtime_test.go`
(mock recorder now uses atomic call counters, not booleans, to catch duplicate
emission): sync + streaming success, sync + streaming post-route policy denial,
sync + streaming non-retryable, sync + streaming context cancel, sync +
streaming all-deployments-failed, and **sync + streaming** all-filtered-out.
Every failure test asserts exactly one `RecordCompletion`, zero
`AnnotateRouting`, and `FinalStatus="error"`; the all-filtered-out tests assert
skip reasons.

**Stream-drain regression** —
`TestExecuteStream_RecordsCompletionAfterDrainOnEarlyReturn`: cancels the request
context, waits on a recorder channel (no sleeps), and asserts exactly one
`RecordCompletion` with latency and attempts populated (detached-context path).

**Cross-package wiring**:
- `cmd/server/cors_headers_test.go` — CORS exposes all seven `X-Gateway-*` names
  (extracted to package-level `gatewayExposedHeaders`) and covers every header
  `SetGatewayHeaders` can emit. Also verifies gateway metrics are wired to
  `prometheus.DefaultRegisterer` (extracted to `gatewayMetricsRegisterer`) and
  register the `aigateway_*` families.
- `pkg/aigateway/telemetry/*_test.go` — `AddAttemptEvents` emits classified
  skip/failure/success span events with reasons.
- `internal/platform/aigateway/telemetry_adapter_test.go` — a single degraded
  fallback `RecordCompletion` updates metrics (fallback label), the structured
  log (`degraded`/`fallback_used`), and per-attempt span events together.
- `pkg/aigateway/router/filter_test.go` — authorization filter preserves the
  `unauthorized` reason (health `unhealthy`/`degraded+excluded`/`cooldown` were
  already covered).
- `internal/usage/route_metadata_test.go` — `deployment_id`, `fallback_used`,
  `retry_count`, `degraded` reach the serialized `route_metadata` including
  explicit `false`/`0`, for both user and service-account (NULL `user_id`) rows.

### Production fix discovered during Task 9

Streaming fallback was broken: `tryStreamWithRetries` returned a `%v`-wrapped
error that hid the underlying `ProviderError`, so the decisions loop classified
it as non-retryable and never advanced to a fallback deployment (the sync path
returns the raw error and worked). Fixed to return the raw last error, mirroring
the sync path; covered by `TestExecuteStream_FallbackAdvancesOnRetryableError`.

## Post-review follow-ups (2026-08-22)

1. C1 (non-retryable sync path discarded telemetry) — **fixed** (both sync and
   streaming non-retryable paths now call `RecordCompletion`).
2. Streaming post-route policy-denial discarded its outcome via `_ =` instead of
   calling `RecordCompletion` — **fixed**, covered by
   `TestExecuteStream_PostRoutePolicyDenialRecordsTelemetry`.
3. **`degraded` was never persisted** in `route_metadata` despite Task 8 being
   marked done: `core.UsageEvent` had no `Degraded` field, the runtime never
   copied `RouteOutcome.Degraded`, and `UsageAdapter` never set
   `RouteMetadata.Degraded` — so it always wrote `false`. **Fixed**; the runtime
   hop is covered by `TestExecute_DegradedRouteRecordedInUsage` (the adapter hop
   is a direct field copy; unit-testing it needs a store-interface refactor,
   tracked separately).
