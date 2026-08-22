# Phase 8B Code Review: AI Gateway Routing Metadata and Telemetry

**Reviewer:** Code Review Agent
**Date:** 2026-04-27
**Plan:** docs/plans/2026-04-26-aigateway-routing-metadata-and-telemetry.md
**Status:** INCOMPLETE - 1 critical blocker found

---

## Summary

Phase 8B implementation is **95% complete** but has **1 critical telemetry gap** that violates acceptance criteria. The architecture is sound, most implementation is correct, but non-retryable error path contains a stale TODO comment and discards telemetry.

**Strengths:**
- All 7 post-route paths identified in plan — 6 have correct telemetry
- Context-aware streaming goroutine implemented correctly with detached context for post-drain work
- Health state threading works (ScoredCandidate.HealthStatus → RouteDecision.Degraded)
- Filter trace fully implemented with specific reasons
- Headers, CORS, feature flag all correct
- Migration exists with correct number

**Critical Gap:**
- Non-retryable error path builds outcome but doesn't call RecordCompletion (violates AC#2)

**Test Coverage:**
- Cannot verify 18-scenario header matrix + 7 telemetry path tests without reading test file content
- Test files exist but grep didn't return enough detail

---

## CRITICAL (Must Fix)

### C1: Non-retryable error path missing RecordCompletion

**Location:** `pkg/aigateway/runtime/runtime.go:322-327`

**Evidence:**
```go
if class == ErrorClassNonRetryable {
    // Phase 8B: build RouteOutcome for non-retryable failure
    // Task 4 will add TelemetryRecorder.RecordCompletion call here
    _ = rt.buildFailureOutcome(plan, decision, allAttempts, routeStart, i)
    return nil, fmt.Errorf("execute: %w", core.ErrProviderUnavailable)
}
```

**Issue:** Stale TODO comment from Task 4 planning phase. Outcome is built but immediately discarded (`_=`). No telemetry call.

**Impact:** **Violates AC#2** — "Every request that reaches the routing phase and completes (success, any post-route failure...) emits a completion-time telemetry record via RecordCompletion." Non-retryable errors (e.g., 400 Bad Request, authentication failures) skip metrics, logs, and OTel events entirely.

**Fix:**
```go
if class == ErrorClassNonRetryable {
    // Phase 8B: build RouteOutcome and record telemetry for non-retryable failure
    outcome := rt.buildFailureOutcome(plan, decision, allAttempts, routeStart, i)
    if rt.telemetryRecorder != nil {
        rt.telemetryRecorder.RecordCompletion(ctx, outcome)
    }
    return nil, fmt.Errorf("execute: %w", core.ErrProviderUnavailable)
}
```

**Streaming equivalent:** Check `ExecuteStream` for same pattern around non-retryable errors. Search for `ErrorClassNonRetryable` in runtime.go and verify all paths call RecordCompletion.

**Verification:** After fix, run `go test ./pkg/aigateway/runtime/... -v -run TestExecute.*NonRetryable` and verify telemetry mock receives outcome with `FinalStatus: "error"` and `ErrorClass: "non_retryable"`.

---

## IMPORTANT (Should Fix)

### I1: Test coverage verification incomplete

**Location:** Test files exist but content not visible in review

**Evidence:** Found test files:
- `pkg/aigateway/protocol/openai/headers_test.go`
- `pkg/aigateway/telemetry/telemetry_test.go`
- `pkg/aigateway/runtime/runtime_test.go`
- `internal/openaicompat/integration_test.go`

But grep didn't return test case names or coverage details.

**Impact:** Cannot verify Task 9 acceptance:
- 18 header matrix scenarios (2 endpoints × 2 modes × 3 scenarios + 6 edge cases)
- 7 post-route telemetry paths (including all-filtered-out, policy denial, context cancel, non-retryable, all-failed)
- Goroutine drain test (telemetry completes after handler early return)
- CORS ExposedHeaders verification

**Fix:** Review test files for coverage. Run tests with coverage:
```bash
go test ./pkg/aigateway/... ./internal/openaicompat/... -coverprofile=coverage.out
go tool cover -func=coverage.out | grep -E "telemetry|headers|RouteOutcome"
```

**Acceptance gate:** All 18 header scenarios + 7 telemetry paths must have explicit test cases. Integration test must verify headers appear in HTTP response.

---

## SUGGESTIONS (Nice to Have)

### S1: Service-account log missing degraded field

**Location:** `internal/platform/aigateway/usage.go:~85`

**Evidence:**
```go
slog.Info("service account usage (not persisted)",
    "principal_id", principal.ID,
    "provider", event.ProviderName,
    "model", event.ModelID,
    "input_tokens", event.InputTokens,
    "output_tokens", event.OutputTokens,
    "deployment_id", event.DeploymentID,
    "fallback_used", event.FallbackUsed,
    "retry_count", event.RetryCount,
    // MISSING: "degraded", event.Degraded,
)
```

**Issue:** `RouteMetadata` struct has `Degraded` field and migration comment documents it, but service-account log doesn't include it.

**Impact:** Minor inconsistency. Operators analyzing service-account usage logs won't see degraded status. User-principal JSONB records will have it.

**Fix:** Add `"degraded", event.Degraded` to the structured log for consistency with JSONB schema.

---

### S2: JSONB omitempty semantics vs migration comment

**Location:** `internal/usage/store.go RouteMetadata` + `000048_usage_route_metadata.up.sql`

**Evidence:**
```go
type RouteMetadata struct {
    DeploymentID string `json:"deployment_id,omitempty"`
    FallbackUsed bool   `json:"fallback_used,omitempty"`
    RetryCount   int    `json:"retry_count,omitempty"`
    Degraded     bool   `json:"degraded,omitempty"`  // <-- omits false
}
```

Migration comment:
```sql
COMMENT ON COLUMN usage.route_metadata IS 'Phase 8B routing metadata: {deployment_id, fallback_used, retry_count, degraded}. Nullable. Log-based observability until this column exists.';
```

**Issue:** `omitempty` on boolean fields means `degraded: false` is omitted from JSON. Analytics queries will see `null` (field absent) vs `false` (explicit). Same for `fallback_used: false`.

**Impact:** Minor. JSONB queries need `WHERE route_metadata->>'degraded' IS NULL OR route_metadata->>'degraded' = 'false'` instead of just `= 'false'`.

**Fix (choose one):**
1. **Remove omitempty from boolean fields** — explicit true/false in all records
2. **Update migration comment** — clarify booleans are absent when false

**Recommendation:** Option 1. Explicit booleans simplify analytics. Storage cost is negligible (1 byte per boolean).

---

## Plan Compliance

| Requirement | Status | Evidence |
|-------------|--------|----------|
| **Task 1:** Health state + filter trace threading | ✅ DONE | `ScoredCandidate.HealthStatus`, `TracingFilter` interface, `FilteredCandidate` with reasons |
| **Task 2:** RouteOutcome on all 7 post-route paths | ⚠️ 6/7 | All-filtered-out ✅, policy denial ✅, context cancel ✅, all-failed ✅, success ✅, streaming ✅, **non-retryable ❌** |
| **Task 3:** Streaming goroutine context-awareness | ✅ DONE | `select { case outChunks <- chunk: case <-ctx.Done(): }`, detached context for post-drain work, Flusher pre-check |
| **Task 4:** TelemetryRecorder integration | ⚠️ PARTIAL | Interface defined ✅, 6/7 call sites ✅, **non-retryable missing** ❌ |
| **Task 5:** Telemetry package | ✅ DONE | `pkg/aigateway/telemetry/` with metrics, tracing, logging |
| **Task 6:** Headers in protocol/openai | ✅ DONE | `SetGatewayHeaders` feature-flagged, called in both handlers |
| **Task 7:** TelemetryAdapter + main.go wiring | ✅ DONE | Adapter, CORS ExposedHeaders, feature flag env read |
| **Task 8:** Usage enrichment | ✅ DONE | `route_metadata` JSONB column, `RouteMetadata` struct, dual-write in UsageAdapter |
| **Task 9:** Integration tests | ❓ UNKNOWN | Test files exist but coverage not verified in this review |

---

## Acceptance Criteria Verification

| AC# | Criterion | Status | Notes |
|-----|-----------|--------|-------|
| 1 | 5+ versioned headers on success (when enabled) | ✅ PASS | `SetGatewayHeaders` sets 5 always + 2 conditional |
| 2 | **Every routing-phase request emits RecordCompletion** | ❌ **FAIL** | **Non-retryable path missing** |
| 3 | Operators can answer: deployment, fallback, degraded, skip reasons | ✅ PASS | Metrics, logs, OTel events all populated from RouteOutcome |
| 4 | No headers on error, Flusher pre-check | ✅ PASS | Headers only on success path; Flusher check in both handlers |
| 5 | User usage records carry route metadata, service logs include route fields | ⚠️ PARTIAL | JSONB ✅, service log missing `degraded` field (S1) |
| 6 | Headers versioned, feature-flagged, CORS-exposed | ✅ PASS | `X-Gateway-Version: 1`, `GATEWAY_HEADERS_ENABLED`, ExposedHeaders configured |
| 7 | Telemetry in pkg/aigateway/telemetry, headers in protocol/openai | ✅ PASS | Correct package locations per roadmap |
| 8 | Streaming goroutine context-aware, completes telemetry on early return | ✅ PASS | `select` with `ctx.Done()`, detached context for post-drain work |
| 9 | No regression | ⚠️ UNKNOWN | Requires full test run |

---

## Architecture Review

### Strengths

1. **Clean separation of concerns:** Runtime owns telemetry calls, protocol layer only reads outcome for headers
2. **Two-recording-point design works:** AnnotateRouting at routing time, RecordCompletion at completion time
3. **Detached context pattern is correct:** Preserves OTel trace span while avoiding context cancellation failures on DB writes
4. **Filter trace provides actionable diagnostics:** Specific reasons ("unhealthy", "degraded+excluded", "cooldown", "unauthorized") instead of generic "filtered"
5. **Health state threading is elegant:** Scorer → ScoredCandidate → RouteDecision → RouteOutcome, no extra runtime queries

### Risks

1. **Non-retryable telemetry gap** — production blind spot for auth failures, malformed requests, etc.
2. **Test coverage unknown** — cannot confirm 18 header scenarios or 7 telemetry paths tested
3. **JSONB omitempty semantics** — analytics queries slightly more complex (minor)

---

## Security Review

No security issues found. Observability changes don't introduce attack surface:
- Headers are informational, not control flow
- Telemetry is write-only (no query interface)
- Migration is additive (nullable column)
- Feature flag defaults to OFF (safe rollout)

---

## Performance Review

No performance concerns:
- Telemetry happens after routing decision (not on hot path)
- Prometheus metrics are counter/histogram (cheap)
- OTel span attributes are batched
- Structured logging is conditional (feature flag + nil checks)
- JSONB column is nullable (no schema bloat)

---

## Recommendations

### BLOCKING (fix before merge)

1. **Fix C1:** Add RecordCompletion to non-retryable error path in `runtime.go:322-327` (both sync and streaming)
2. **Verify test coverage:** Run coverage report and confirm 18 header scenarios + 7 telemetry paths tested

### SUGGESTED (fix in follow-up)

3. **Add `degraded` to service-account log** (S1) — consistency with JSONB schema
4. **Remove omitempty from boolean fields** (S2) — simplify analytics queries

---

## Sign-Off

**Architecture:** ✅ APPROVED — two-recording-point design is sound, health threading works
**Implementation:** ⚠️ CONDITIONAL — fix C1 blocker, verify test coverage
**Security:** ✅ APPROVED — no new attack surface
**Performance:** ✅ APPROVED — no hot-path impact

**Final Status:** **NOT READY FOR MERGE** — fix non-retryable telemetry gap (C1) and verify test coverage before marking VERIFIED.

---

## Files Reviewed

```
pkg/aigateway/core/types.go
pkg/aigateway/runtime/interfaces.go
pkg/aigateway/runtime/runtime.go
pkg/aigateway/runtime/errors.go
pkg/aigateway/router/router.go
pkg/aigateway/router/health.go
pkg/aigateway/router/filter.go
pkg/aigateway/router/planner.go
pkg/aigateway/router/scorer.go
pkg/aigateway/telemetry/telemetry.go
pkg/aigateway/protocol/openai/headers.go
internal/openaicompat/handler.go
internal/openaicompat/responses.go
internal/platform/aigateway/telemetry_adapter.go
internal/platform/aigateway/usage.go
internal/usage/store.go
internal/platform/db/migrations/000048_usage_route_metadata.{up,down}.sql
cmd/server/main.go
```

**Test files present but not reviewed in detail:**
```
pkg/aigateway/protocol/openai/headers_test.go
pkg/aigateway/telemetry/telemetry_test.go
pkg/aigateway/runtime/runtime_test.go
internal/platform/aigateway/adapters_test.go
internal/platform/aigateway/telemetry_adapter_test.go
internal/openaicompat/handler_test.go
internal/openaicompat/integration_test.go
```

---

## Addendum — 2026-08-22 re-audit

The original review above is partly stale and one of its "PASS" verdicts was
wrong. Corrections against the current tree:

### Findings that are now stale
- **C1 (non-retryable telemetry gap) — RESOLVED.** Both the sync
  (`runtime.go:332`) and streaming (`runtime.go:707`) non-retryable paths now
  call `RecordCompletion`. The blocker no longer applies.
- **S1 (service-account log missing `degraded`) — OBSOLETE.** The
  service-account-only log path it describes no longer exists; SA usage is
  persisted to the DB (Phase 8 Task 3), so there is no separate log to enrich.
- **S2 (JSONB `omitempty` on booleans) — RESOLVED.** `omitempty` was removed
  from the numeric/boolean route-metadata fields in `internal/usage/store.go`
  (`fallback_used`, `retry_count`, `degraded` now serialize explicitly).

### Finding the original review got wrong (AC#5 was NOT met)
- **`degraded` was never persisted.** The review marked Task 8 done and asserted
  (lines 122, 170) that user JSONB records carry `degraded`. They did not:
  `core.UsageEvent` had no `Degraded` field, `Runtime.recordUsage` never copied
  `RouteOutcome.Degraded`, and `UsageAdapter.Record` never set
  `RouteMetadata.Degraded` — so the column always stored `false`. **Fixed
  2026-08-22** (field added + both hops wired; runtime hop covered by
  `TestExecute_DegradedRouteRecordedInUsage`).

### Additional defect found and fixed
- **Streaming post-route policy denial discarded its outcome** (`_ =` instead of
  `RecordCompletion`), the streaming twin of C1. **Fixed 2026-08-22**, covered by
  `TestExecuteStream_PostRoutePolicyDenialRecordsTelemetry`.

### Task 9 (integration tests) — now COMPLETE (2026-08-22)
When this addendum was first written the 18-case HTTP header matrix did not
exist (only header unit tests in `headers_test.go`) and several failure-path
telemetry assertions were missing. That work has since landed:

- **18 HTTP scenarios** in `internal/openaicompat/headers_integration_test.go`:
  12 success cases (`TestGatewayHeaders_SuccessMatrix/{chat,responses}/{sync,
  streaming}/{normal,fallback,fallbackDegraded}`) + 6 edge cases
  (`AllDeploymentsFail`, `AllFilteredOut` + telemetry, `StreamingNoFlusher`,
  `NilOutcome`, `FlagDisabled`, `FlagEnabled`).
- **Every terminal routing path** has explicit telemetry assertions in
  `pkg/aigateway/runtime/runtime_test.go` (counters, not booleans): success,
  post-route denial, non-retryable, context cancel, all-failed (sync + stream),
  and all-filtered-out. Plus a sleep-free stream-drain regression test.
- **Cross-package wiring**: CORS seven-header coverage (`cmd/server`), attempt
  span events (`telemetry`), telemetry-adapter all-sinks, authorization filter
  `unauthorized` reason (`router`), and `route_metadata` serialization for user
  and service-account rows (`internal/usage`).

See `docs/plans/IMPLEMENTATION_PROGRESS_8B.md` "Task 9 status (completed
2026-08-22)" for the exact test names.

### Additional production bugs found and fixed (2026-08-22)
- **Streaming fallback never advanced.** `tryStreamWithRetries` returned a
  `%v`-wrapped error that erased the underlying `ProviderError` from the chain,
  so the streaming decisions loop classified a retryable failure as
  non-retryable and returned instead of trying the fallback deployment (the sync
  path returns the raw error and worked correctly). Fixed to return the raw last
  error; covered by `TestExecuteStream_FallbackAdvancesOnRetryableError`.
- **Streaming all-filtered-out discarded telemetry.** `ExecuteStream`'s
  all-filtered-out branch built a `RouteOutcome` and discarded it via `_ =`
  instead of calling `RecordCompletion` (a third instance of the same
  discard-the-outcome pattern as C1 and the post-route-denial gap; the sync
  `Execute` branch recorded correctly). Fixed; covered by
  `TestExecuteStream_AllFilteredOut_RecordsTelemetry`. There are now no remaining
  `_ = ...RouteOutcome` / `_ = ...buildFailureOutcome` discards in `pkg/aigateway`.

### AC#5 reconciliation (service-account wording)
The original AC#5 verdict referenced enriching a "service-account usage log".
That log path no longer exists: service-account usage is persisted to
`token_usage` with `user_id = NULL` (Phase 8 Task 3), and its `route_metadata`
(including `degraded`) is now covered by
`internal/usage/route_metadata_test.go:TestRecordWithActor_PersistsRouteMetadata_ServiceAccountNullUser`.
AC#5 should be read as "service-account usage rows carry route metadata", which
now holds for both user and service-account principals.
