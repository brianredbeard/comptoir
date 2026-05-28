# AI Gateway Operational Router Implementation Plan

Created: 2026-04-26
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 4
Worktree: No
Type: Feature

## Summary

**Goal:** Upgrade `pkg/aigateway/router` from deterministic first-match selection to operational
routing with health tracking, cooldown, retry classification, fallback sequencing, and composable
candidate filtering. Produce a `RoutePlan` (primary + fallback chain + retry policy) instead of a
single `RouteDecision`. Update the runtime execution loop to execute against the plan with
retry/fallback on classified-retryable failures. Maintain determinism: identical health state and
policy inputs produce identical routing output.

**Architecture:** Decompose `Router.Route()` into composable subcomponents: `CandidateDiscovery`,
`CandidateFilter` chain, `RouteScorer`, and `RoutePlanner`. Add an in-memory `HealthTracker` in
`pkg/aigateway/router/health.go` for per-deployment health state. Extend `runtime.Router` to return
`*RoutePlan` instead of `*RouteDecision`. The runtime executes against the plan: attempt primary,
classify failure, retry or fallback, record final outcome.

**Tech Stack:** Go, existing `pkg/aigateway` kernel, `internal/platform/aigateway` adapters

**Requirement coverage:** AGW-R10 (full — health-aware, fallback-aware, cost-aware, deployment-aware
routing with configurable route preference rules).
Phase 8B (R11 — routing metadata/observability) builds on top of this.

**Prerequisites:** Phase 4 router (VERIFIED), Phase 5 catalog types (VERIFIED). Phase 7A
(authorization closure) and Phase 7B (catalog identity migration) are independent — this phase
works with the existing `DeploymentSource`/`AuthorizationFilter` interfaces. If 7B lands first,
`RouteRequest` may carry resolved offering ID instead of raw model string; the router accepts
either. The closure plan recommends completing 7A/7B before 8A to avoid embedding string-model
shortcuts. This plan is designed to be order-independent: the routing pipeline uses `RouteRequest`
which already supports both raw model strings and resolved identity (`req.Resolved`). No model
string parsing is added to the new subcomponents.

## Scope

### In Scope

- Router decomposition into composable subcomponents
- `CandidateFilter` interface and composable chain
- `HealthFilter` implementing `CandidateFilter`
- `HealthTracker` — in-memory, thread-safe per-deployment health state
- `DeploymentHealth` struct with status, failure counts, cooldown expiry
- Health state transitions: healthy → degraded → unhealthy → healthy (on cooldown expiry + success)
- `RouteScorer` interface and default priority scorer (replaces `candidates[0]`)
- `RoutePlanner` — produces `RoutePlan` with primary, fallback chain, retry policy
- `RoutePlan` struct in `pkg/aigateway/runtime`
- Cost-aware scoring: `PriorityScorer` uses `CostPerInputToken`/`CostPerOutputToken` from `core.Deployment` as a scoring dimension alongside health state
- `RoutePreference` type with configurable scoring strategy (HealthFirst, CheapestFirst, Balanced)
- Configurable route preference rules per workspace or endpoint via `RoutePreferenceResolver` interface
- `RetryPolicy` struct with max retries, backoff, retryable error classification
- Error classification: retryable (rate limit 429, timeout, 5xx) vs non-retryable (auth 401/403,
  bad request 400, model not found 404)
- `runtime.Router` interface change: `Route()` returns `*RoutePlan`
- Runtime execution loop: attempt → classify → retry/fallback → record
- Post-route policy applied to each fallback deployment — denial is FATAL (fail-closed, same as current behavior)
- Configurable cooldown duration (global default, per-provider-type override via `ProviderCooldowns`)
- `ProviderError` wrapping at executor adapter boundary (`internal/platform/aigateway/executor.go`) — surfaces HTTP status codes from provider errors for retry classification
- `RouteOutcome` struct capturing attempt metadata for Phase 8B consumption
- `main.go` wiring updates
- Backward-compatible: single-deployment routing with no health tracker produces a plan with no fallbacks AND `MaxRetries=0` (identical failure semantics to Phase 4)

### Out of Scope

- Persistent health state (in-memory only; restarts reset health to healthy)
- Active health probes / synthetic checks (reactive health from execution outcomes only)
- Routing metadata headers / response enrichment (Phase 8B — R11)
- Metrics/tracing integration (Phase 8B — R11)
- Weighted or randomized candidate selection (deterministic scoring only)
- Configuration UI for retry/cooldown settings (code-level config only)
- Provider-specific error normalization beyond HTTP status (use generic status + Go net error classification)
- Package boundary refactors (R12 — continuous)

## Approach

**Chosen:** Composable pipeline with filter chain, scorer, and planner subcomponents

**Why:** Follows the existing functional-options pattern in `router.go` and `runtime.go`. Each
subcomponent is independently testable. The `CandidateFilter` chain allows adding health filtering
without modifying the authorization filter or deployment source. The planner is a pure function of
scored candidates + configuration — no side effects, fully deterministic, easy to test.

**Alternatives considered:**

- **Monolithic router with embedded health** — rejected; health state management, scoring, and
  planning are three distinct concerns. Embedding them makes unit testing require full router
  assembly.
- **External health service** — rejected; adds deployment complexity for a feature that starts
  in-memory. Can evolve to external storage later without changing the router interface.
- **Retry at the runtime level only (no RoutePlan)** — rejected; runtime should not know about
  candidate selection or fallback ordering. The router owns selection; runtime owns execution
  against a plan.

## Context for Implementer

> Write for an implementer who has never seen the codebase.

### Patterns to follow

- **Functional options:** `router.go:34-48` — `WithDeploymentSource()`, `WithAuthorizationFilter()`,
  etc. New options follow the same pattern: `WithHealthTracker()`, `WithScorer()`, `WithFilters()`,
  `WithRetryPolicy()`.
- **Platform adapter pattern:** `internal/platform/aigateway/auth_filter.go` — adapters in
  `internal/` implement `pkg/` interfaces. The `HealthFilter` is NOT a platform adapter (it lives
  in `pkg/`), but any persistent health storage would be.
- **Table-driven tests:** `router_test.go` — mock interfaces as unexported structs in `_test.go`,
  use `t.Run()` subtests.
- **Sentinel errors:** `core/errors.go` — add new errors following the existing pattern.
- **Runtime interfaces:** `runtime/interfaces.go:20-25` — `Router` interface used by runtime.
  This interface changes from returning `*RouteDecision` to `*RoutePlan`.

### Conventions

- Package names: lowercase single word (`router`, `core`, `runtime`)
- Interfaces: small, focused. Filter/scorer/planner are single-method interfaces.
- Thread safety: `sync.RWMutex` for health tracker (read-heavy workload)
- Context: always first parameter
- Errors: sentinel errors in `core/errors.go`, wrapped with `fmt.Errorf("...: %w", err)`

### Key files

| File | Role | Change |
|------|------|--------|
| `pkg/aigateway/router/router.go` | Router implementation (107 lines) | Decompose `Route()` into pipeline; add options for new components |
| `pkg/aigateway/router/router_test.go` | Router tests (252 lines) | Expand with health, fallback, retry scenarios |
| `pkg/aigateway/router/health.go` | **NEW** — Health subsystem | `HealthTracker`, `DeploymentHealth`, `HealthFilter` |
| `pkg/aigateway/router/health_test.go` | **NEW** — Health tests | State transitions, concurrency, cooldown |
| `pkg/aigateway/router/scorer.go` | **NEW** — Route scoring | `RouteScorer` interface, `PriorityScorer` default |
| `pkg/aigateway/router/scorer_test.go` | **NEW** — Scorer tests | Deterministic ordering |
| `pkg/aigateway/router/planner.go` | **NEW** — Route planning | `RoutePlanner`, builds `RoutePlan` from scored candidates |
| `pkg/aigateway/router/planner_test.go` | **NEW** — Planner tests | Plan structure, fallback chain, retry policy |
| `pkg/aigateway/router/filter.go` | **NEW** — Filter chain | `CandidateFilter` interface, `FilterChain` composite |
| `pkg/aigateway/router/filter_test.go` | **NEW** — Filter tests | Chain composition, ordering |
| `pkg/aigateway/runtime/errors.go` | **NEW** — Error classification | `ProviderError`, `ClassifyError()` — in runtime to avoid circular imports |
| `pkg/aigateway/runtime/errors_test.go` | **NEW** — Error classification tests | HTTP status, net errors, context cancellation |
| `pkg/aigateway/runtime/interfaces.go` | Runtime interfaces (77 lines) | `Router` returns `*RoutePlan`; add `RoutePlan`, `RetryPolicy`, `ErrorClass`, `HealthReporter` types |
| `pkg/aigateway/core/types.go` | Core types (107 lines) | Add `RouteAttempt`, `RouteOutcome` domain types for 8B telemetry |
| `pkg/aigateway/runtime/runtime.go` | Runtime execution (338 lines) | Execute/ExecuteStream loop with retry/fallback |
| `pkg/aigateway/runtime/runtime_test.go` | Runtime tests | Retry/fallback execution scenarios |
| `pkg/aigateway/core/errors.go` | Sentinel errors (35 lines) | Add `ErrAllFallbacksFailed`, `ErrCooldownActive` |
| `cmd/server/main.go` | Wiring (~463 lines) | Pass `HealthTracker` and retry config to router |
| `internal/platform/aigateway/executor.go` | Provider executor | Wrap provider errors as `ProviderError` with HTTP status — the error metadata entry point |

### Gotchas

- `runtime.Router` interface is consumed in `runtime.go:116` (`rt.router.Route()`) and by the
  mock in `runtime_test.go`. Changing the return type from `*RouteDecision` to `*RoutePlan` is a
  breaking change — all consumers (runtime, tests, main.go) must update atomically.
- `Router` struct in `router.go` satisfies `runtime.Router` interface — verify it still does after
  the return type change.
- Streaming (`ExecuteStream`) retry is harder than non-streaming — if the first chunk has been sent,
  retrying means the client sees a broken stream. Retry/fallback for streaming MUST happen before
  the first chunk is forwarded. Once streaming begins, failure is terminal.
- `DeploymentSource.ListCandidates` returns candidates by provider name. For fallback across
  providers, the router may need to call `ListCandidates` multiple times or accept a broader
  candidate set. Phase 1 keeps fallback within the same provider's deployments.
- Health tracker state lives in-process memory. In multi-instance deployments, each instance
  maintains independent health state — this is acceptable for initial delivery and is more
  conservative (each instance observes its own error rates).

---

## Assumptions

- Fallback is within the same provider's deployments (same `ListCandidates` call) — supported by Scope "Out of Scope: cross-provider fallback" — Tasks 7, 8, 9 depend on this
- `Deployment.ID` (uuid.UUID) is sufficient as the health tracking key — supported by `core/types.go:13` — Tasks 3, 4, 5 depend on this
- For Phase 1 (same-provider fallback), executor is created ONCE and reused across all plan entries — supported by `RegistryExecutorFactory.CreateExecutor` returning equivalent executors for the same provider — Task 7 depends on this
- Post-route policy evaluation can be called multiple times per request (once per attempted deployment) — supported by `policy.Evaluator` being stateless per-call — Task 9 depends on this
- In-memory health state (reset on restart) is acceptable — supported by Scope "Out of Scope: Persistent health state" — Tasks 3, 10 depend on this
- `sync.RWMutex` is sufficient for health tracker concurrency — supported by single-process runtime — Task 3 depends on this
- `ErrorClass` type AND `ClassifyError` function both live in `runtime/` — avoids circular imports (router → runtime is the only direction) — Tasks 1, 6 depend on this
- Executors are stateless and safe to abandon without cleanup — supported by current `ProviderExecutor` being a thin wrapper — Tasks 7, 9 depend on this
- Post-route policy denial (`policy.ErrPolicyDenied`) is FATAL — kills the entire request, no fallback skip. Fail-closed security posture: deployment authorization is per-deployment (via `route.DeploymentID` in `policy_stages.go:361`), so different deployments from the same provider CAN have different auth. If routing selects a fallback that the principal isn't authorized for, that is a security concern — fail loudly rather than silently trying more deployments. — Task 9 depends on this
- `any-llm-go` provider errors carry HTTP status information that can be extracted for `ProviderError` wrapping — supported by provider SDK conventions (needs verification during Task 1.5) — Tasks 1, 9 depend on this
- Failed provider attempts before a successful fallback have negligible token consumption (providers typically reject before processing tokens on 429/5xx) — Task 9.9 depends on this. Rollout risk: streaming retries may consume tokens on partial streams.

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|------------|--------|------------|
| Interface change (`Router.Route` return type) breaks consumers | Medium | High | Change type in Task 6, update router in Task 8, runtime in Task 9, wiring in Task 10 — run full test suite after each task |
| Streaming retry sends duplicate/corrupt data to client | Medium | High | Enforce pre-chunk-only fallback in `ExecuteStream` (Task 9.6). Test: mid-stream failure is terminal, not retried |
| Health tracker thundering herd on recovery | Low | Medium | Cooldown + single recovery probe. Only one request probes after cooldown expiry; success resets to healthy |
| PriorityScorer stable sort assumption | Low | Low | Use `slices.SortStableFunc` with deterministic tie-breaking by deployment ID |
| Multi-instance health divergence | Low | Medium | Acceptable for initial delivery — each instance observes its own error rates. Document as known limitation |
| any-llm-go errors may not expose HTTP status | Medium | High | Task 1.5 verifies provider error structure at adapter boundary. If status is not extractable, fall back to Go net error classification (timeouts/connection errors → retryable, unknown → non-retryable). Document which providers surface status. |
| Default retry policy changes failure semantics | Medium | Medium | When no HealthTracker configured, use `NoRetryPolicy()` (MaxRetries=0) — identical to Phase 4 behavior. `DefaultRetryPolicy()` (1 retry) only when health tracking is active. |
| Failed streaming retries consume upstream tokens | Low | Medium | Record usage only for successful deployment in Phase 1. Document rollout risk: streaming retries may bill upstream even on failure. Future work can add per-attempt usage tracking if needed. |
| Raw-string shortcuts deepened before 7A/7B | Medium | Medium | This plan adds no new model string parsing. New subcomponents (filters, scorer, planner) receive parsed `core.Deployment` structs, not raw strings. However, `runtime.go` still does preflight policy and pricing off `params.Model` strings before routing — that shortcut predates this plan and is not worsened by it. Phase 7B should resolve it. |

## Goal Verification

### Truths

1. Given 3 deployments where one is unhealthy, `Route()` returns a `RoutePlan` with the 2 healthy deployments as primary + fallback, and the unhealthy one is absent
2. When the primary deployment returns HTTP 429, the runtime retries with backoff and succeeds on retry — no fallback triggered
3. When the primary deployment exhausts retries on 5xx errors, the runtime falls through to the fallback deployment and succeeds
4. With no `HealthTracker` configured, `Router.Route()` returns a `RoutePlan` whose `Primary` matches the existing Phase 4 `RouteDecision` (backward compatible)
5. A streaming request that fails before the first chunk falls through to a fallback; after the first chunk, failure is terminal
6. An unhealthy deployment is not retried until its cooldown expires; after cooldown, exactly one recovery probe is attempted
7. Post-route policy is evaluated for each fallback deployment before execution; policy denial on any deployment (including fallback) is fatal — request fails immediately

### Artifacts

- `pkg/aigateway/runtime/errors.go` — error classification logic (`ClassifyError`, `ProviderError`)
- `pkg/aigateway/router/filter.go` — `CandidateFilter` interface and `FilterChain`
- `pkg/aigateway/router/health.go` — `HealthTracker`, `DeploymentHealth`, `HealthFilter`
- `pkg/aigateway/router/scorer.go` — `RouteScorer` interface, `PriorityScorer`
- `pkg/aigateway/router/planner.go` — `RoutePlanner`, builds `RoutePlan` from scored candidates
- `pkg/aigateway/runtime/interfaces.go` — `RoutePlan`, `RetryPolicy`, `ErrorClass`, `HealthReporter` types
- `pkg/aigateway/core/types.go` — `RouteAttempt`, `RouteOutcome` domain types (consumed by Phase 8B telemetry)
- `pkg/aigateway/runtime/runtime.go` — retry/fallback execution loop with `RouteOutcome` tracking
- `internal/platform/aigateway/executor.go` — `ProviderError` wrapping at adapter boundary
- `cmd/server/main.go` — wiring of health tracker, filters, and retry policy

---

## Interface Definitions

### CandidateFilter (`pkg/aigateway/router/filter.go`)

```go
// CandidateFilter removes or deprioritizes candidates from a set.
type CandidateFilter interface {
    Filter(ctx context.Context, candidates []core.Deployment) ([]core.Deployment, error)
}

// FilterChain composes multiple CandidateFilters sequentially.
type FilterChain struct {
    filters []CandidateFilter
}

func NewFilterChain(filters ...CandidateFilter) *FilterChain
func (fc *FilterChain) Filter(ctx context.Context, candidates []core.Deployment) ([]core.Deployment, error)
```

### HealthTracker (`pkg/aigateway/router/health.go`)

```go
// DeploymentStatus represents a deployment's operational state.
type DeploymentStatus int

const (
    StatusHealthy   DeploymentStatus = iota
    StatusDegraded                          // errors observed but below threshold
    StatusUnhealthy                         // above failure threshold, in cooldown
)

// DeploymentHealth holds per-deployment health state.
type DeploymentHealth struct {
    Status               DeploymentStatus
    ConsecutiveFailures  int
    ConsecutiveSuccesses int       // for recovery hysteresis (RecoveryThreshold)
    LastFailureTime      time.Time
    CooldownExpiry       time.Time
    Probing              bool      // true when a recovery probe is in flight (TryRecoveryProbe)
}

// HealthConfig holds health tracker configuration.
type HealthConfig struct {
    DegradedThreshold  int           // consecutive failures to enter degraded (default: 2)
    UnhealthyThreshold int           // consecutive failures to enter unhealthy (default: 5)
    CooldownDuration   time.Duration // time in unhealthy before recovery attempt (default: 30s)
    RecoveryThreshold  int                       // consecutive successes to exit degraded (default: 2, prevents oscillation)
    ProviderCooldowns  map[string]time.Duration  // per-provider-type cooldown override (keyed by ProviderType, nil = use global)
}

// HealthTracker maintains in-memory health state for deployments.
type HealthTracker struct {
    mu     sync.RWMutex
    states map[uuid.UUID]*DeploymentHealth // keyed by deployment UUID (type-safe)
    config HealthConfig
}

func NewHealthTracker(config HealthConfig) *HealthTracker
func (ht *HealthTracker) RecordSuccess(deploymentID uuid.UUID)
func (ht *HealthTracker) RecordFailure(deploymentID uuid.UUID)
func (ht *HealthTracker) GetHealth(deploymentID uuid.UUID) DeploymentHealth
func (ht *HealthTracker) IsAvailable(deploymentID uuid.UUID) bool // healthy or degraded
func (ht *HealthTracker) TryRecoveryProbe(deploymentID uuid.UUID) bool // atomic: only first caller after cooldown gets true
func (ht *HealthTracker) IsCoolingDown(deploymentID uuid.UUID) bool

// HealthFilter implements CandidateFilter using HealthTracker state.
type HealthFilter struct {
    tracker          *HealthTracker
    includeDegraded  bool // if true, degraded deployments pass (deprioritized by scorer)
}

func NewHealthFilter(tracker *HealthTracker, includeDegraded bool) *HealthFilter
func (hf *HealthFilter) Filter(ctx context.Context, candidates []core.Deployment) ([]core.Deployment, error)
```

### RouteScorer (`pkg/aigateway/router/scorer.go`)

```go
// ScoredCandidate pairs a deployment with a numeric score (higher = preferred).
type ScoredCandidate struct {
    Deployment core.Deployment
    Score      float64
}

// RouteScorer assigns scores to candidates for selection ordering.
type RouteScorer interface {
    Score(ctx context.Context, candidates []core.Deployment) []ScoredCandidate
}

// HealthStateProvider provides health state for scoring decisions.
// Decouples scorer from HealthTracker implementation.
type HealthStateProvider interface {
    GetHealth(deploymentID uuid.UUID) DeploymentHealth
}

// PriorityScorer scores by: healthy > degraded, then by original order (stable).
// Deterministic: same inputs → same output ordering.
type PriorityScorer struct {
    health HealthStateProvider // nil = all candidates scored equally
}

func NewPriorityScorer(health HealthStateProvider, preference RoutePreference) *PriorityScorer
func (ps *PriorityScorer) Score(ctx context.Context, candidates []core.Deployment) []ScoredCandidate

// RoutePreference configures the scoring strategy.
type RoutePreference int

const (
    PreferHealthFirst   RoutePreference = iota // default: health > cost > input order
    PreferCheapestFirst                        // cost > health > input order
    PreferBalanced                             // weighted blend of health and cost
)

// RoutePreferenceResolver determines routing preference per request context.
type RoutePreferenceResolver interface {
    ResolvePreference(ctx context.Context, workspaceID *uuid.UUID, endpointID *uuid.UUID) RoutePreference
}
```

### RoutePlan (`pkg/aigateway/runtime/interfaces.go`)

```go
// RoutePlan represents a routing plan with primary, fallbacks, and retry policy.
type RoutePlan struct {
    Primary     RouteDecision   // first-choice deployment
    Fallbacks   []RouteDecision // ordered fallback chain (may be empty)
    RetryPolicy RetryPolicy     // retry configuration
}

// RetryPolicy configures retry behavior for a route plan.
type RetryPolicy struct {
    MaxRetries     int           // max retry attempts per deployment (0 = no retries)
    BackoffInitial time.Duration // initial backoff between retries
    BackoffMax     time.Duration // maximum backoff duration
}

// ErrorClass classifies provider errors for retry decisions.
type ErrorClass int

const (
    ErrorClassNonRetryable ErrorClass = iota // 400, 401, 403, 404 — do not retry
    ErrorClassRetryable                       // 429, 500, 502, 503, 504 — retry same deployment
    ErrorClassFallback                        // persistent retryable after max retries — try next
)
```

### Updated Router interface (`pkg/aigateway/runtime/interfaces.go`)

```go
// Router resolves a model to a route plan containing primary, fallbacks, and retry policy.
type Router interface {
    Route(ctx context.Context, req *core.RouteRequest) (*RoutePlan, error)
}
```

### Error classification (`pkg/aigateway/runtime/errors.go`)

```go
// ClassifyError determines whether a provider error is retryable.
func ClassifyError(err error) ErrorClass

// ProviderError wraps a provider execution error with HTTP status context.
type ProviderError struct {
    Err        error
    StatusCode int // upstream HTTP status (0 if unknown)
}
```

### RouteOutcome (`pkg/aigateway/core/types.go`)

```go
// RouteAttempt records a single execution attempt against a deployment.
// Uses primitive fields only — core cannot import runtime (import cycle).
// The runtime execution loop populates these from runtime types.
type RouteAttempt struct {
    DeploymentID string        // deployment UUID string
    ProviderName string        // provider name
    ModelID      string        // resolved model ID
    AttemptNum   int           // 1-based attempt number within this deployment
    ErrorClass   string        // "retryable", "non_retryable", "fallback", "" (success)
    ErrorMessage string        // error detail (empty on success)
    Duration     time.Duration // wall time for this attempt
    Skipped      bool          // true if skipped without attempting (health, authz)
    SkipReason   string        // reason for skip ("unhealthy", "unauthorized", "cooldown")
}

// RouteOutcome is the complete record of how a request was routed.
// Phase 8B consumes this for routing metadata headers and telemetry.
// Self-contained in core — no references to runtime.RoutePlan or runtime.RouteDecision.
// Fields match the 8B telemetry plan's contract exactly.
type RouteOutcome struct {
    PrimaryDeploymentID string        // intended first-choice deployment
    ActualDeploymentID  string        // deployment that actually served the request
    ProviderName        string        // provider that served the request
    ResolvedModel       string        // model ID as provider sees it
    FallbackUsed        bool          // true if actual != primary
    RetryCount          int           // number of retry attempts (0 = first attempt succeeded)
    Degraded            bool          // true if serving deployment is in degraded health state
    FinalStatus         string        // "success", "fallback", "error"
    TotalLatency        time.Duration // total routing + execution time
    Attempts            []RouteAttempt // ordered list of all attempts (including skips)
}
```

### HealthReporter (`pkg/aigateway/runtime/interfaces.go`)

```go
// HealthReporter reports execution outcomes for health tracking.
// Runtime reports outcomes; it never reads or reasons about health state directly.
type HealthReporter interface {
    ReportSuccess(deploymentID uuid.UUID)
    ReportFailure(deploymentID uuid.UUID, err error)
}
```

---

## Progress Tracking

- [x] Task 1: Error classification
- [x] Task 2: CandidateFilter interface and chain
- [x] Task 3: Health tracker
- [x] Task 4: HealthFilter
- [x] Task 5: RouteScorer
- [x] Task 6: RoutePlan types
- [x] Task 7: RoutePlanner
- [x] Task 8: Router decomposition
- [x] Task 9: Runtime execution with RoutePlan
- [x] Task 10: Wiring and integration
- [x] Task 11: Cost-aware scoring
- [x] Task 12: Route preference configuration

**Total Tasks:** 12 | **Completed:** 12 | **Remaining:** 0

## Implementation Tasks

**Recommended order:** 6 → 2 → 3 → 4 → 5 → 11 → 1 → 7 → 8 → 12 → 9 → 10

**Why this order:** Task 6 changes the `Router` interface return type (`*RoutePlan` instead of `*RouteDecision`), which breaks compilation until Task 8 updates `router.go`. To keep the codebase compiling between tasks, Task 6 includes a temporary compatibility shim in `router.go` (subtask 6.7). Tasks 2-5 create new files with no compilation dependency on the Router interface. Task 1 (now in `runtime/`) depends on Task 6's `ErrorClass`. Task 8 removes the shim and implements the full pipeline.

### Task 1: Error classification (`pkg/aigateway/runtime/errors.go`)

**Objective:** Define error classification in the runtime package (not router) to avoid circular imports. The runtime execution loop is the sole consumer of ClassifyError.

- [ ] 1.1 Define `ProviderError` struct wrapping an error with optional HTTP status code
- [ ] 1.2 Implement `ClassifyError(err error) ErrorClass` using `ErrorClass` from `interfaces.go` (same package — no cross-package import)
- [ ] 1.3 Classify common Go net errors: `net.Error` with `Timeout()` → retryable, `*net.OpError` → retryable, `context.DeadlineExceeded` → retryable, `context.Canceled` → non-retryable
- [ ] 1.4 Add sentinel errors to `core/errors.go`: `ErrAllFallbacksFailed`, `ErrCooldownActive`
- [ ] 1.5 Update `ProviderExecutor` in `internal/platform/aigateway/executor.go` to wrap provider errors as `ProviderError` with HTTP status extracted from the underlying `any-llm-go` error. This is the ONLY place status metadata enters the system. Without this, `ClassifyError` has no status data to classify.
- [ ] 1.6 Tests: classify 429 → retryable, 500/502/503/504 → retryable, 400/401/403/404 → non-retryable, unknown → non-retryable, timeout → retryable, context.Canceled → non-retryable
- [ ] 1.7 Tests: ProviderExecutor wraps errors with status code from any-llm-go provider errors

**Files:** `pkg/aigateway/runtime/errors.go` (new), `pkg/aigateway/runtime/errors_test.go` (new), `pkg/aigateway/core/errors.go` (modify), `internal/platform/aigateway/executor.go` (modify), `internal/platform/aigateway/executor_test.go` (new or modify)

**Depends on:** Task 6 (for `ErrorClass` type in same package)

**Key Decisions:**
- ClassifyError lives in `runtime/` (not `router/`) because the runtime execution loop is its only consumer. Placing it in `router/` would create a circular import (router → runtime for types, runtime → router for ClassifyError).
- ProviderError is also in `runtime/` — it wraps errors from Executor calls which are runtime-level.

**Verify:** `go test ./pkg/aigateway/runtime/ -run TestClassify -v && go vet ./pkg/aigateway/runtime/`

### Task 2: CandidateFilter interface and chain (`pkg/aigateway/router/filter.go`)
- [ ] 2.1 Define `CandidateFilter` interface with `Filter(ctx, []core.Deployment) ([]core.Deployment, error)`
- [ ] 2.2 Implement `FilterChain` composite — runs filters sequentially, short-circuits on empty result
- [ ] 2.3 Implement `AuthorizationCandidateFilter` wrapping existing `AuthorizationFilter` with `Principal` bound at construction time. Created per-request in `Router.Route()` with `req.Principal` before running the filter chain. This keeps the generic `CandidateFilter.Filter(ctx, candidates)` signature simple — no Principal parameter needed.
- [ ] 2.4 Tests: empty chain passes through, single filter, chained filters, empty-result short-circuit, authorization adapter with bound principal

**Files:** `pkg/aigateway/router/filter.go` (new), `pkg/aigateway/router/filter_test.go` (new)

**Depends on:** None

**Verify:** `go test ./pkg/aigateway/router/ -run TestFilter -v && go vet ./pkg/aigateway/router/`

### Task 3: Health tracker (`pkg/aigateway/router/health.go`)
- [ ] 3.1 Define `DeploymentStatus` enum: `StatusHealthy`, `StatusDegraded`, `StatusUnhealthy`
- [ ] 3.2 Define `DeploymentHealth` struct: status, consecutive failures, last failure time, cooldown expiry
- [ ] 3.3 Define `HealthConfig`: degraded threshold (default 2), unhealthy threshold (default 5), cooldown duration (default 30s)
- [ ] 3.4 Implement `HealthTracker` with `sync.RWMutex` protection, keyed by `uuid.UUID` (type-safe — eliminates string formatting bugs)
- [ ] 3.5 `RecordSuccess(deploymentID uuid.UUID)` — if healthy: no-op. If degraded: increment ConsecutiveSuccesses, transition to healthy only when >= RecoveryThreshold (prevents oscillation). If probing (unhealthy + recovery probe): increment ConsecutiveSuccesses, transition to healthy when >= RecoveryThreshold, clear Probing flag. Clear ConsecutiveFailures on any success.
- [ ] 3.6 `RecordFailure(deploymentID uuid.UUID)` — increment failures, transition degraded → unhealthy based on thresholds, set cooldown expiry
- [ ] 3.7 `GetHealth(deploymentID uuid.UUID)` — return current state (default: healthy for unknown)
- [ ] 3.8 `IsAvailable(deploymentID uuid.UUID)` — healthy or degraded; unhealthy with expired cooldown returns true (recovery probe)
- [ ] 3.9 `TryRecoveryProbe(deploymentID uuid.UUID) bool` — atomically transition from cooldown-expired to probing state; only first caller gets `true` (prevents thundering herd on recovery)
- [ ] 3.10 Add `RecoveryThreshold int` to `HealthConfig` (default: 2) — require N consecutive successes to transition from degraded back to healthy (prevents rapid oscillation)
- [ ] 3.11 Tests: state transitions (healthy→degraded→unhealthy→healthy), cooldown expiry, concurrent access, unknown deployment defaults healthy, TryRecoveryProbe exclusivity under concurrency, recovery threshold hysteresis

**Files:** `pkg/aigateway/router/health.go` (new), `pkg/aigateway/router/health_test.go` (new)

**Depends on:** None

**Verify:** `go test ./pkg/aigateway/router/ -run TestHealth -v -race && go vet ./pkg/aigateway/router/`

### Task 4: HealthFilter (`pkg/aigateway/router/health.go`)
- [ ] 4.1 Implement `HealthFilter` as `CandidateFilter` using `HealthTracker.IsAvailable()` for healthy/degraded checks
- [ ] 4.2 For unhealthy deployments with expired cooldown: call `TryRecoveryProbe(deploymentID)` — only include the candidate if probe token is acquired (prevents thundering herd). If probe token denied, exclude the candidate.
- [ ] 4.3 Configurable `includeDegraded` flag — when false, only healthy pass; when true, degraded also pass
- [ ] 4.4 Tests: healthy pass, degraded pass/fail based on config, unhealthy excluded, cooldown-expired with probe token pass, cooldown-expired with probe denied exclude, all-unhealthy returns empty, concurrent filter calls with single probe winner

**Files:** `pkg/aigateway/router/health.go` (append), `pkg/aigateway/router/health_test.go` (append)

**Depends on:** Task 3

**Verify:** `go test ./pkg/aigateway/router/ -run TestHealthFilter -v && go vet ./pkg/aigateway/router/`

### Task 5: RouteScorer (`pkg/aigateway/router/scorer.go`)
- [ ] 5.1 Define `ScoredCandidate` struct: `Deployment` + `Score` float64
- [ ] 5.2 Define `RouteScorer` interface: `Score(ctx, []core.Deployment) []ScoredCandidate`
- [ ] 5.3 Define `HealthStateProvider` interface: `GetHealth(deploymentID uuid.UUID) DeploymentHealth` — `HealthTracker` implements it. Tests use simple mocks.
- [ ] 5.4 Implement `PriorityScorer` taking `HealthStateProvider` (not `*HealthTracker`): healthy score 100, degraded score 50, stable sort by input order within same score
- [ ] 5.5 Nil `HealthStateProvider` → all candidates score 100 (no differentiation, preserves deterministic first-match)
- [ ] 5.6 Tests: all healthy → original order, mixed health → healthy first, nil provider → original order, determinism across repeated calls

**Files:** `pkg/aigateway/router/scorer.go` (new), `pkg/aigateway/router/scorer_test.go` (new)

**Depends on:** Task 3 (for health state lookup)

**Verify:** `go test ./pkg/aigateway/router/ -run TestScorer -v && go vet ./pkg/aigateway/router/`

### Task 6: RoutePlan types (`pkg/aigateway/runtime/interfaces.go`)
- [ ] 6.1 Add `RoutePlan` struct: `Primary RouteDecision`, `Fallbacks []RouteDecision`, `RetryPolicy`
- [ ] 6.2 Add `RetryPolicy` struct: `MaxRetries`, `BackoffInitial`, `BackoffMax`
- [ ] 6.3 Add `ErrorClass` type and constants in `runtime` package
- [ ] 6.3b Add `RouteAttempt` and `RouteOutcome` structs in `pkg/aigateway/core/types.go` (NOT runtime) — aligns with Phase 8B plan which defines `core.RouteOutcome` as the telemetry domain type
- [ ] 6.4 Change `Router` interface: `Route()` returns `(*RoutePlan, error)` instead of `(*RouteDecision, error)`
- [ ] 6.5 Update `RouteDecision` doc comment — it is now one entry in a plan, not the sole output. Add doc comment to `Executor` interface: "Executors must be safe to abandon without cleanup (stateless). No Close() method — if this changes, add one."
- [ ] 6.6 Add `DefaultRetryPolicy()` function returning safe defaults (1 retry, 100ms initial, 2s max) and `NoRetryPolicy()` returning MaxRetries=0. When no HealthTracker is configured, router uses `NoRetryPolicy()` to preserve Phase 4 failure semantics exactly.
- [ ] 6.7 Temporary compatibility shim in `router.go`: update `Route()` to wrap current `RouteDecision` in a `RoutePlan` with empty fallbacks and `DefaultRetryPolicy()`. This keeps the codebase compiling while Tasks 2-5 and 7 are implemented. Task 8 removes this shim.
- [ ] 6.8 Temporary compatibility shim in `runtime.go`: update `Execute()` and `ExecuteStream()` to accept `*RoutePlan` from `Route()`, unwrap `plan.Primary` as the `decision`, and use the existing single-attempt execution logic. Task 9 replaces this with the full retry/fallback loop.
- [ ] 6.9 Update all existing `runtime_test.go` mocks to return `*RoutePlan` instead of `*RouteDecision`

**Files:** `pkg/aigateway/runtime/interfaces.go` (modify), `pkg/aigateway/router/router.go` (modify — temporary shim), `pkg/aigateway/runtime/runtime.go` (modify — temporary shim), `pkg/aigateway/runtime/runtime_test.go` (modify)

**Depends on:** None (type definitions, but changes Router contract)

**Key Decisions:**
- `RetryPolicy` specifies exponential backoff with full jitter: `rand in [0, min(BackoffMax, BackoffInitial * 2^attempt)]`. Backoff waits use `select` on timer and `ctx.Done()` for context cancellation.
- `BackoffMultiplier` is not exposed — hardcoded to 2x (standard exponential). Can be added later if needed.

**Verify:** `go vet ./pkg/aigateway/runtime/`

### Task 7: RoutePlanner (`pkg/aigateway/router/planner.go`)
- [ ] 7.1 Define `RoutePlanner` — takes scored candidates, `ExecutorFactory`, and `RetryPolicy` config
- [ ] 7.2 `Plan(ctx, scoredCandidates, retryPolicy) (*runtime.RoutePlan, error)` — builds plan
- [ ] 7.3 Primary = highest-scored candidate; fallbacks = remaining in score order
- [ ] 7.4 For Phase 1 (same-provider fallback): create executor ONCE via `ExecutorFactory` and reuse across all `RouteDecision` entries in the plan. All fallback candidates share the same provider, so `CreateExecutor(ctx, providerName)` returns an equivalent executor. Add comment noting cross-provider fallback (future) would need per-candidate creation.
- [ ] 7.5 If executor creation fails → wrap and return `ErrProviderUnavailable` (preserves current behavior — router.go:100-107 wraps factory failures, NOT as `ErrRouteNotFound` which would hide real outages)
- [ ] 7.6 Tests: single candidate → plan with no fallbacks, multiple → ordered fallbacks, factory failure → error, executor reuse across candidates

**Files:** `pkg/aigateway/router/planner.go` (new), `pkg/aigateway/router/planner_test.go` (new)

**Depends on:** Tasks 5, 6

**Verify:** `go test ./pkg/aigateway/router/ -run TestPlanner -v && go vet ./pkg/aigateway/router/`

### Task 8: Router decomposition (`pkg/aigateway/router/router.go`)
- [ ] 8.1 Add new `Option` functions: `WithFilters(...CandidateFilter)`, `WithScorer(RouteScorer)`, `WithRetryPolicy(RetryPolicy)`, `WithHealthTracker(*HealthTracker)`
- [ ] 8.2 Refactor `Router` struct to hold: `source DeploymentSource`, `filters *FilterChain`, `scorer RouteScorer`, `factory ExecutorFactory`, `retryPolicy runtime.RetryPolicy`, `healthTracker *HealthTracker`
- [ ] 8.3 Refactor `Route()`: parse model → ListCandidates → FilterChain.Filter() → Scorer.Score() → RoutePlanner.Plan() → return `*RoutePlan`
- [ ] 8.4 If `WithAuthorizationFilter` is used, wrap it as `AuthorizationCandidateFilter` and prepend to filter chain (backward compatibility)
- [ ] 8.5 Default scorer = `PriorityScorer` with nil tracker (preserves first-match behavior when no health tracker configured)
- [ ] 8.6 Default retry policy: if `WithHealthTracker` was called → `DefaultRetryPolicy()` (1 retry). If no health tracker → `NoRetryPolicy()` (0 retries, preserves Phase 4 failure semantics exactly).
- [ ] 8.7 Remove temporary compatibility shim from Task 6.7, implement full pipeline
- [ ] 8.8 Update existing tests — `Route()` now returns `*RoutePlan`; verify `plan.Primary` matches previous `RouteDecision` assertions
- [ ] 8.9 New tests: health filter excludes unhealthy, scorer reorders, plan has fallbacks
- [ ] 8.10 Concurrent Route() test: goroutines calling Route() simultaneously while other goroutines call RecordFailure/RecordSuccess on the health tracker — run with `-race` flag

**Files:** `pkg/aigateway/router/router.go` (modify), `pkg/aigateway/router/router_test.go` (modify)

**Depends on:** Tasks 2, 4, 5, 6, 7

**Verify:** `go test ./pkg/aigateway/router/ -v && go vet ./pkg/aigateway/router/`

### Task 9: Runtime execution with RoutePlan (`pkg/aigateway/runtime/runtime.go`)
- [ ] 9.1 Update `Execute()` — receive `*RoutePlan` from `Route()`
- [ ] 9.2 Implement attempt loop: try primary → on retryable failure, retry up to `MaxRetries` with backoff → on exhaustion or fallback-class error, try next fallback → repeat
- [ ] 9.3 Post-route policy: evaluate for each deployment attempted (primary and each fallback). ALL policy errors are FATAL — return immediately, no retry, no fallback skip. Policy denial (`policy.ErrPolicyDenied`) kills the entire request, same as current behavior. Fail-closed: if a fallback deployment is unauthorized, the request fails rather than silently trying more deployments.
- [ ] 9.4 On success: record health success via `HealthReporter` interface (optional callback from router). Build `RouteOutcome` with all attempts and return alongside the result for 8B consumption.
- [ ] 9.5 On failure: record health failure; if all attempts exhausted, return `ErrAllFallbacksFailed` wrapping the last error. Attach `RouteOutcome` to error context for debugging.
- [ ] 9.6 Update `ExecuteStream()` with stream buffering: create provider stream, wait for either (first chunk OR error) before committing. If error before first chunk → retry/fallback allowed. After first chunk forwarded → failure is terminal. Document that this increases TTFB by one-chunk-duration for the retry check window.
- [ ] 9.7 Add `HealthReporter` interface to runtime: `ReportSuccess(deploymentID uuid.UUID)`, `ReportFailure(deploymentID uuid.UUID, err error)` — wired to `HealthTracker`
- [ ] 9.8 Add `WithHealthReporter(HealthReporter)` option
- [ ] 9.9 Usage recording for fallback: record usage ONLY for the deployment that successfully served the request. Failed attempts are not recorded (pragmatic — failed attempts typically return errors before significant token consumption). Document this decision.
- [ ] 9.10 Add `slog.Debug` calls in execution loop for: attempt start (deployment ID, attempt number), error classification result, retry decision, fallback selection — operational logging, not metrics (Phase 8B)
- [ ] 9.11 Update all existing runtime tests for `*RoutePlan` return type
- [ ] 9.12 New tests: successful retry after transient failure, fallback after primary exhaustion, streaming pre-chunk fallback, streaming mid-chunk terminal failure, post-route policy denial is fatal (returns `policy.ErrPolicyDenied`, no fallback attempted), all-fail returns ErrAllFallbacksFailed, context cancellation during backoff wait, RouteOutcome captures all attempts with correct metadata
- [ ] 9.13 Test: ProviderError with status flows through execution loop to ClassifyError correctly (end-to-end error classification from adapter through runtime)

**Files:** `pkg/aigateway/runtime/runtime.go` (modify), `pkg/aigateway/runtime/interfaces.go` (modify — add `HealthReporter`), `pkg/aigateway/runtime/runtime_test.go` (modify)

**Depends on:** Tasks 1, 6, 8

**Verify:** `go test ./pkg/aigateway/runtime/ -v -race && go vet ./pkg/aigateway/runtime/`

### Task 10: Wiring and integration (`cmd/server/main.go`)
- [ ] 10.1 Create `HealthTracker` with config in main.go: default thresholds + per-provider-type cooldown overrides from `ProviderCooldowns` map (e.g., shorter cooldown for rate-limited providers)
- [ ] 10.2 Create `HealthFilter` wrapping the tracker (include degraded = true)
- [ ] 10.3 Wire `HealthFilter` into router via `WithFilters(healthFilter)`
- [ ] 10.4 Wire `HealthTracker` as `HealthReporter` into runtime via `WithHealthReporter()`
- [ ] 10.5 Wire default `RetryPolicy` via `WithRetryPolicy(DefaultRetryPolicy())`
- [ ] 10.6 Wire `StaticPreferenceResolver` with default `PreferHealthFirst` via `WithPreferenceResolver()`
- [ ] 10.7 Verify existing `AuthorizationFilter` still works via backward-compatible wrapping
- [ ] 10.8 Integration test: start runtime with health tracker, simulate provider failure → verify fallback activates

**Files:** `cmd/server/main.go` (modify)

**Depends on:** Tasks 8, 9, 12

**Verify:** `go build ./cmd/server/ && go test ./pkg/aigateway/... -v -race && go vet ./...`

### Task 11: Cost-aware scoring (`pkg/aigateway/router/scorer.go`)

**Objective:** Extend `PriorityScorer` to incorporate deployment cost (`CostPerInputToken` + `CostPerOutputToken` from `core.Deployment`) as a scoring dimension alongside health state.

- [ ] 11.1 Add cost factor to `PriorityScorer.Score()`: within the same health tier (e.g., all healthy), sort by lower total cost per token. Cost = `CostPerInputToken + CostPerOutputToken` as a combined metric.
- [ ] 11.2 When `RoutePreference` is `CheapestFirst`: cost weight dominates — cheapest healthy deployment is primary regardless of input order.
- [ ] 11.3 When `RoutePreference` is `HealthFirst` (default): health dominates — within same health tier, cheaper deployments rank higher.
- [ ] 11.4 When `RoutePreference` is `Balanced`: weighted combination of health score and cost score.
- [ ] 11.5 Deployments with zero cost (unpriced) sort after priced deployments within the same tier — prevents unpriced deployments from always winning.
- [ ] 11.6 Tests: all same cost → original order, mixed cost → cheaper first within same health, CheapestFirst preference overrides health ordering, zero-cost deployments sort last, determinism across repeated calls

**Files:** `pkg/aigateway/router/scorer.go` (modify), `pkg/aigateway/router/scorer_test.go` (modify)

**Depends on:** Task 5

**Verify:** `go test ./pkg/aigateway/router/ -run TestScorer -v && go vet ./pkg/aigateway/router/`

### Task 12: Route preference configuration (`pkg/aigateway/router/preference.go`)

**Objective:** Define `RoutePreference` type and `RoutePreferenceResolver` interface for configurable per-workspace or per-endpoint routing strategy.

- [ ] 12.1 Define `RoutePreference` type with constants: `PreferHealthFirst` (default), `PreferCheapestFirst`, `PreferBalanced`
- [ ] 12.2 Define `RoutePreferenceResolver` interface: `ResolvePreference(ctx, workspaceID *uuid.UUID, endpointID *uuid.UUID) RoutePreference` — returns the preference for the given workspace/endpoint context
- [ ] 12.3 Implement `StaticPreferenceResolver` — always returns a single configured preference (for initial delivery; database-backed resolver can be added in platform layer later)
- [ ] 12.4 Add `WithPreferenceResolver(RoutePreferenceResolver)` option to Router
- [ ] 12.5 Router.Route() calls `resolver.ResolvePreference(ctx, req.WorkspaceID, req.Gateway.EndpointID)` and passes the result to `PriorityScorer`
- [ ] 12.6 Default (nil resolver) = `PreferHealthFirst` (same behavior as without this feature)
- [ ] 12.7 Tests: static resolver returns configured preference, nil resolver defaults to HealthFirst, preference flows through to scorer and affects ordering

**Files:** `pkg/aigateway/router/preference.go` (new), `pkg/aigateway/router/preference_test.go` (new), `pkg/aigateway/router/router.go` (modify), `pkg/aigateway/router/scorer.go` (modify)

**Depends on:** Tasks 5, 8, 11

**Verify:** `go test ./pkg/aigateway/router/ -run TestPreference -v && go vet ./pkg/aigateway/router/`

---

## Health State Transitions

```
                    ┌─────────┐
         success    │ HEALTHY │ ← recovery (cooldown expired + success)
        ┌──────────►│         │
        │           └────┬────┘
        │                │ failure (threshold: 2 consecutive)
        │           ┌────▼────┐
        │           │DEGRADED │
        │           │         │
        │           └────┬────┘
        │                │ failure (threshold: 5 consecutive)
        │           ┌────▼─────┐
        │           │UNHEALTHY │
        │           │(cooldown)│
        │           └────┬─────┘
        │                │ cooldown expires → IsAvailable() returns true
        │                │ next request becomes recovery probe
        └────────────────┘
             success → reset to HEALTHY
             failure → reset cooldown timer, stay UNHEALTHY
```

---

## Execution Flow

### Current (Phase 4)

```
policy → budget → Route() → single RouteDecision → execute → record usage
```

### Target (Phase 8A)

```
policy → budget → Route() → RoutePlan {primary, fallbacks[], retryPolicy}
  → attempt primary
    → success → record usage + report health success
    → retryable failure → retry with backoff (up to maxRetries)
      → retries exhausted → try fallback[0]
        → post-route policy for fallback deployment
        → attempt fallback[0]
          → success → record usage + report health success
          → failure → try fallback[1] ... fallback[N]
            → all exhausted → ErrAllFallbacksFailed
  → non-retryable failure → fail immediately (no retry, no fallback)

Health reporter feeds back into HealthTracker for future routing decisions.
```

### Streaming Constraint

```
Route() → RoutePlan → attempt primary
  → provider returns stream
    → BEFORE first chunk forwarded: retry/fallback allowed
    → AFTER first chunk forwarded: failure is terminal (broken stream)
```

---

## Acceptance Criteria

1. **Degraded deployment skipped:** A deployment with 5+ consecutive failures is marked unhealthy
   and excluded from routing when a healthy alternative exists.
2. **Fallback works:** When the primary deployment fails with a retryable error and retries are
   exhausted, the request succeeds against a fallback deployment.
3. **Cooldown prevents hot-loop:** An unhealthy deployment is not retried until its cooldown expires.
   After expiry, exactly one recovery probe is allowed.
4. **Deterministic routing:** Given identical health state and candidate sets, `Route()` produces
   identical `RoutePlan` output. No randomization.
5. **Authorization on fallbacks:** Each fallback deployment passes post-route policy evaluation
   before execution. Policy denial on any deployment is fatal (fail-closed, no silent skip).
6. **Backward compatibility:** A system with no health tracker and single-deployment routing produces
   identical behavior to Phase 4 (plan with primary only, no fallbacks, `MaxRetries=0`).
7. **Streaming safety:** Retry/fallback occurs only before the first chunk is sent to the client.
   Mid-stream failures are terminal.
8. **Error classification accuracy:** 429, 5xx → retryable. 400, 401, 403, 404 → non-retryable.
   Unknown errors → non-retryable (safe default).

---

## Testing Plan

### Unit tests (all new files)

| Component | Key scenarios |
|-----------|--------------|
| `ClassifyError` | HTTP status → error class mapping; unknown → non-retryable |
| `FilterChain` | Empty chain passthrough, sequential filtering, short-circuit on empty |
| `HealthTracker` | Transition sequence, cooldown expiry, concurrent read/write, unknown ID defaults |
| `HealthFilter` | Healthy pass, unhealthy exclude, degraded configurable, cooldown-expired recovery |
| `PriorityScorer` | Health-based ordering, stable sort, nil tracker passthrough |
| `RoutePlanner` | Single → no fallbacks, multi → ordered, factory failure → ErrProviderUnavailable |
| `Router.Route()` | Full pipeline: discover → filter → score → plan; backward compat with no health |

### Runtime integration tests

| Scenario | Expected behavior |
|----------|-------------------|
| Primary succeeds | Plan executed, usage recorded, health success reported |
| Primary fails (retryable), retry succeeds | Retry with backoff, success on retry |
| Primary exhausts retries, fallback succeeds | Fallback executed, correct deployment in usage record |
| All deployments fail | `ErrAllFallbacksFailed` returned with last error |
| Non-retryable error | Immediate failure, no retry, no fallback |
| Streaming: pre-chunk fallback | Fallback before first chunk, client sees clean stream |
| Streaming: mid-stream failure | Terminal error, no fallback attempt |
| Post-route policy denies fallback | Request fails immediately (fatal, fail-closed) |
| No health tracker configured | Behaves like Phase 4 (primary only, no health filtering) |

### Degraded-provider scenarios (integration)

| Scenario | Expected behavior |
|----------|-------------------|
| Provider returns 429 repeatedly | Deployment goes degraded → unhealthy, requests route to fallback |
| Provider recovers after cooldown | Recovery probe succeeds, deployment returns to healthy |
| Recovery probe fails | Cooldown resets, deployment stays unhealthy |
| All providers unhealthy | `ErrRouteNotFound` — no available candidates after health filtering |
| Single provider, unhealthy | Cooldown-expired recovery probe allowed (health filter passes expired cooldown) |

### Concurrency tests

- Concurrent `RecordSuccess`/`RecordFailure` on same deployment — no data race
- Concurrent `Route()` calls with health mutations — consistent reads under RWMutex

---

## Package Boundary Notes (R12)

This phase adds four new files to `pkg/aigateway/router/` and two to `pkg/aigateway/runtime/`:

```
pkg/aigateway/router/
├── filter.go      # CandidateFilter interface + chain
├── health.go      # HealthTracker + HealthFilter
├── planner.go     # RoutePlanner
├── preference.go  # RoutePreference, RoutePreferenceResolver, StaticPreferenceResolver
├── router.go      # Router (modified — orchestrates pipeline)
├── router_test.go # (modified)
└── scorer.go      # RouteScorer + PriorityScorer (with cost-aware scoring)

pkg/aigateway/runtime/
├── errors.go      # ProviderError, ClassifyError (in runtime to avoid circular imports)
├── errors_test.go # error classification tests
├── interfaces.go  # (modified — RoutePlan, RetryPolicy, ErrorClass, HealthReporter)
├── runtime.go     # (modified — retry/fallback execution loop)
└── runtime_test.go # (modified)
```

This is within the "focused files" recommendation from the closure plan's R12 section. Each file
has a single concern. If the router package exceeds ~800 lines total after this phase, consider
splitting health into `pkg/aigateway/router/health/` as a subpackage — but only if proven
necessary.

The `HealthReporter` interface in `runtime/interfaces.go` is the boundary between runtime execution
and router health state. Runtime reports outcomes; it never reads or reasons about health state
directly. This separation prevents runtime from becoming a "health orchestrator."

One change to `internal/platform/aigateway/executor.go`: wrap provider errors as `ProviderError`
with HTTP status. This is the error metadata entry point — without it, `ClassifyError` has no
status data. Health tracking itself is entirely in-memory in `pkg/`. If persistent health storage
is needed later, it would be a platform adapter implementing a `HealthStore` interface injected
into `HealthTracker`.

---

## Forward Trace

| Downstream consumer | Impact |
|---------------------|--------|
| `internal/openaicompat/handler.go` | No change — calls `runtime.Execute()`/`ExecuteStream()` which handles retry/fallback internally |
| `internal/openaicompat/responses_handler.go` | No change — same runtime interface |
| Phase 8B (R11 routing metadata) | `RoutePlan` and `RouteDecision` are the data sources for routing headers. `ExecuteResult` will be extended with `RouteOutcome` metadata. |
| Phase 7A (authorization closure) | `CandidateFilter` chain absorbs new policy stages. `AuthorizationCandidateFilter` wraps the existing `AuthorizationFilter` — no changes needed when 7A evolves the underlying auth. |
| Phase 7B (catalog identity) | If `RouteRequest.Model` becomes a resolved offering reference, the router's `SplitModelID` call adapts accordingly. The pipeline structure is model-representation-agnostic. |
| R12 boundary cleanup | If `HealthTracker` needs persistence → `internal/platform/aigateway/healthadapter/` implements a `HealthStore` interface. Router package stays clean. |
