# AI Gateway Model Router Implementation Plan

Created: 2026-04-26
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 3
Worktree: No
Type: Feature

## Summary

**Goal:** Introduce logical model → deployment routing in `pkg/aigateway/router` with a simple deterministic router. Define `Deployment` and `RouteRequest` types in `pkg/aigateway/core`. Expand the `Router` interface to accept a route request carrying `Principal`, `WorkspaceID`, and model. Filter candidates by enabled state from DB. Support optional ReBAC authorization filtering (`model_deployment#use`) with fail-open default — the infrastructure is built in this phase but enforcement is not mandatory until `model_deployment` tuples are seeded and StrictMode is enabled. Remove the unsafe "first enabled provider" fallback from `GetProviderForModel`. Update runtime and wiring to use the new router.

**Architecture:** A composable `Router` in `pkg/aigateway/router/` takes injected `DeploymentSource`, `AuthorizationFilter`, and `ExecutorFactory` interfaces. Platform adapters in `internal/platform/aigateway/` implement these against the existing `provider_models`/`model_providers` tables and `rebac.Checker`. The existing `ProviderRouter` adapter is replaced. `RouteDecision` gains a `DeploymentID` field for traceability.

**Tech Stack:** Go, SpiceDB (ReBAC), PostgreSQL (existing tables), any-llm-go providers

**Requirement coverage:** This is the initial partial delivery of AGW-R10 ("health-aware, fallback-aware, deployment-aware routing"). Full AGW-R10 (retry, fallback orchestration, health probes, cooldown) is deferred to Phase 7. AGW-R13 is satisfied by the forward trace at the end of this document.

## Scope

### In Scope

- `Deployment` and `RouteRequest` domain types in `pkg/aigateway/core`
- `SplitModelID` shared utility in `pkg/aigateway/core`
- Expanded `Router` interface: `Route(ctx, *core.RouteRequest) → *RouteDecision`
- `DeploymentSource`, `AuthorizationFilter`, `ExecutorFactory` interfaces in `pkg/aigateway/router/`
- Deterministic `Router` implementation in `pkg/aigateway/router/`
- DB-backed `DeploymentSource` adapter (queries `provider_models` JOIN `model_providers`, uses `provider_models.id` as deployment ID mapped to SpiceDB `model_deployment` resource)
- ReBAC-backed `AuthorizationFilter` adapter (checks `model_deployment#use` per candidate, fail-open by default)
- `ExecutorFactory` adapter wrapping `ProviderRegistry.GetProvider()`
- Strict `GetProviderForModel` — returns error for unqualified model IDs (no provider prefix)
- Programmatic `model_deployment` tuple bootstrap from live DB on startup
- Runtime updated to build `RouteRequest` and pass to router
- `main.go` wiring updated
- Existing `ProviderRouter` replaced

### Out of Scope

- New `model_deployments` table (reuse existing `provider_models`; new table deferred to Phase 5 catalog)
- Health probes / cooldown tracking (Phase 7 — AGW-R10 full)
- Retry / fallback orchestration (Phase 7 — AGW-R11)
- Model catalog aliases / offerings (Phase 5 — AGW-R8)
- Budget-per-deployment filtering (Phase 8 — budget is user-scoped)
- Migrating `internal/chat/message_handler.go` or `internal/agents/executor.go` to use the gateway runtime (they still call `GetProviderForModel` directly — but now it's strict)
- Mandatory deployment-level auth enforcement (deferred until `model_deployment` tuples are populated in all environments)

## Approach

**Chosen:** Composable router with injected strategy interfaces

**Why:** Follows the existing codebase pattern (runtime uses `WithRouter`, `WithPolicy`, etc.), keeps `pkg/` free of platform dependencies, and makes each concern independently testable. The cost is more interfaces, but each has exactly one implementation and a clear boundary.

**Alternatives considered:**
- **Monolithic router with embedded DB/ReBAC** — simpler initially but untestable without real DB/SpiceDB, violates the `pkg/` vs `internal/` boundary, rejected.
- **Single CandidateProvider interface** — pushes all complexity into one adapter, losing the ability to test routing logic independently of data access and authorization, rejected.

## Context for Implementer

> Write for an implementer who has never seen the codebase.

### Patterns to follow

- **Runtime option pattern:** `runtime.go:23-58` — functional options `WithRouter()`, `WithPolicy()`, etc. The new router in `pkg/aigateway/router/` should use the same pattern.
- **Platform adapter pattern:** `internal/platform/aigateway/router.go` — adapters that bridge `pkg/` interfaces to `internal/` implementations. New adapters go here.
- **DB query join pattern:** `internal/chat/model_lister_adapter.go:20-35` — the canonical `provider_models JOIN model_providers WHERE is_enabled` query. The `DeploymentSource` adapter should follow this pattern.
- **Policy stage pattern:** `internal/platform/aigateway/policy_stages.go` — ReBAC checks using `mapSubject()` helper and `rebac.Checker`. The `AuthorizationFilter` adapter should follow this pattern.

### Conventions

- Package names: lowercase single word (`router`, `core`)
- Interfaces: small, focused, named with -er suffix where natural (`DeploymentSource` not `DeploymentProvider` to avoid collision with the "provider" domain concept)
- Errors: sentinel errors in `pkg/aigateway/core/errors.go` (e.g., `ErrRouteNotFound` already exists)
- Context: always first parameter
- Tests: table-driven with `t.Run()`, mocks as unexported structs in `_test.go`

### Key files

| File | Role |
|------|------|
| `pkg/aigateway/core/types.go` | Domain types: Principal, BudgetResult, UsageEvent, ModelInfo |
| `pkg/aigateway/core/errors.go` | Sentinel errors: ErrRouteNotFound, ErrUnauthorized, etc. |
| `pkg/aigateway/runtime/interfaces.go` | Router, Executor, RouteDecision, BudgetChecker interfaces |
| `pkg/aigateway/runtime/runtime.go` | Runtime orchestration: policy → budget → **route** → execute |
| `internal/platform/aigateway/router.go` | Current `ProviderRouter` adapter (to be replaced) |
| `internal/platform/aigateway/policy_stages.go` | ReBAC policy stages (workspace_invoke, model_use, provider_use) |
| `internal/platform/llm/registry.go` | `ProviderRegistry` with unsafe `GetProviderForModel` fallback |
| `internal/chat/model_lister_adapter.go` | DB join pattern for enabled models |
| `deploy/dev/spicedb/schema.zed:80-88` | `model_deployment` resource definition with `use` permission |
| `cmd/server/main.go:392-433` | Gateway runtime wiring |

### Gotchas

- **`provider_models.model_id` is the upstream model name** (e.g., `models/gemini-2.5-flash`), NOT the composite `provider/model` format. The composite format is constructed by callers (e.g., `model_lister_adapter.go:43` does `fmt.Sprintf("%s/%s", providerName, modelID)`).
- **`splitModelID` in `registry.go:125`** splits on the FIRST `/` only — Gemini model IDs contain internal slashes (e.g., `gemini/models/gemini-2.5-flash` splits to provider=`gemini`, model=`models/gemini-2.5-flash`).
- **`rebac.Checker` is in `internal/rebac/`** — the `AuthorizationFilter` in `pkg/aigateway/router/` must define its own checker interface (same pattern as policy stages which take `rebac.Checker` via constructor, not import).
- **SpiceDB `model_deployment` resource ID format** — use `provider_models.id` (UUID) as the resource ID to match the SpiceDB schema. The schema at `schema.zed:80` defines `definition model_deployment` with `use` permission.
- **Existing policy stages are kept.** The preflight `model_use` check (logical model access) and post-route `provider_use` check remain. The router's `model_deployment#use` filtering adds deployment-level authorization. Overlap is harmless defense-in-depth.
- **Budget filtering is NOT per-deployment.** The runtime's `BudgetChecker` is user-scoped (total spend limit). The router does not do budget-per-candidate filtering — that's Phase 8.
- **`resolveModel` input-shape ambiguity:** `internal/agents/executor.go:153` treats any string containing `/` as a qualified model ID. If `InstallOverrides.ModelFamily` is stored as `models/gemini-2.5-flash` (Gemini upstream format without provider prefix), `SplitModelID` would parse provider=`models` which is not a valid provider name. This is pre-existing behavior — it fails today with `GetProvider("models")` returning "provider not found". The strict change in Task 7 does not make it worse but surfaces it more clearly. Accepted as pre-existing debt; fixing `resolveModel` itself is out of scope for this plan.

### Domain context

A "deployment" is a specific model served by a specific provider. In the current schema, each row in `provider_models` is a deployment: provider X can serve upstream model Y. The `provider_models.id` UUID is the stable deployment identifier that maps to the `model_deployment` resource type in SpiceDB.

When a client requests `gemini/models/gemini-2.5-flash`, the router should:
1. Parse out the provider prefix (`gemini`) and model (`models/gemini-2.5-flash`)
2. Query `provider_models JOIN model_providers` for enabled candidates matching that model on that provider
3. If `AuthorizationFilter` is configured, filter candidates by `model_deployment#use` authorization
4. Select the first remaining candidate (deterministic — ordered by provider name)
5. Create an `Executor` via `ProviderRegistry.GetProvider(providerName)`

When a client requests a bare model (no provider prefix), the router returns an error — the unsafe fallback is removed.

## Assumptions

- Chat handler callers of `GetProviderForModel` pass qualified `provider/model` IDs — supported by `message_handler.go:1244` (comment confirms format) and `model_lister_adapter.go:43` (constructs format). Task 7 depends on this.
- Agent executor callers of `GetProviderForModel` pass qualified `provider/model` IDs in practice — supported by `agents/executor.go:153,166,184` (`resolveModel` always returns or constructs `provider/model`). **Caveat:** `executor.go:153` accepts any string containing `/` as qualified, so a `models/gemini-2.5-flash` value in `InstallOverrides.ModelFamily` would pass the Contains check but `SplitModelID` would yield provider=`models`. This is a pre-existing failure mode (see Gotchas). Task 7 depends on this assumption holding for all real data.
- SpiceDB `model_deployment` resource IDs will use `provider_models.id` UUIDs — supported by `schema.zed:80-88`. Tasks 5, 6 depend on this.
- `rebac.Checker` interface is stable — supported by `internal/rebac/client.go:35-41`. Task 6 depends on this.
- The runtime's execution flow (preflight → budget → route → post-route → execute) is correct and does not need reordering — supported by `runtime.go:72`. Tasks 2, 8 depend on this.
- `provider_models` + `model_providers` tables have sufficient columns for the initial `Deployment` projection — supported by migrations `000004` and `000013`. Task 4 depends on this.

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Making `GetProviderForModel` strict breaks a caller that passes unqualified IDs | Low | High | Verified all three callers: chat handler uses `conv.ModelID` (set by model picker as `provider/model`), agents executor's `resolveModel` constructs `provider/model`. Pre-existing `models/...` edge case in agent overrides is not made worse (see Gotchas). Add explicit error message naming the expected format. |
| `model_deployment#use` tuples not yet seeded — all candidates filtered out | Medium | High | AuthorizationFilter defaults to fail-open (`StrictMode: false`). When checker returns error or is nil, candidates pass through. This means deployment-level auth is not enforced until tuples are seeded and StrictMode is enabled. Post-route `provider_use` stage (Phase 3) is a backstop for provider-level auth. |
| Router query performance on large deployment sets | Low | Low | Query already filtered by `is_enabled` and `provider_models.model_id = $1`. Existing index `idx_provider_models_enabled` covers this. Candidate sets are small (typically 1-5 per model). |
| Interface change to `Router.Route()` breaks tests in multiple packages | Certain | Low | All test mocks are in `_test.go` files. Only 1 production implementation (`ProviderRouter`) and 1 consumer (`runtime.go`). Updated in Tasks 2 and 8. |

## Goal Verification

### Truths

1. `pkg/aigateway/router.Router` routes a model request through candidate filtering and returns a `RouteDecision` with a valid `DeploymentID`
2. When `AuthorizationFilter` is configured with seeded `model_deployment` tuples, unauthorized deployments are excluded from candidate selection before routing — not just rejected after the fact by post-route policy
3. When `AuthorizationFilter` is nil or in fail-open mode (default), routing proceeds on enabled candidates without deployment-level auth — post-route `provider_use` stage is the auth backstop
4. `GetProviderForModel` returns an error for unqualified model IDs (no provider prefix) — the "first enabled provider" fallback is gone
5. The gateway runtime (`/openai/v1/chat/completions`) uses the new router and produces correct completions
6. All existing runtime tests pass with the expanded `Router` interface
7. The agents executor and chat message handler continue to work with the strict `GetProviderForModel`

### Artifacts

| Truth | Supporting Artifact |
|-------|-------------------|
| 1 | `pkg/aigateway/router/router.go` + `router_test.go` |
| 2 | `internal/platform/aigateway/auth_filter.go` + `auth_filter_test.go`, `internal/platform/aigateway/deployment_bootstrap.go` |
| 3 | Router tests with nil AuthorizationFilter, auth_filter tests with `StrictMode: false` |
| 4 | `internal/platform/llm/registry.go` (strict path) + `registry_test.go` |
| 5 | `cmd/server/main.go` wiring + build succeeds |
| 6 | `pkg/aigateway/runtime/runtime_test.go` |
| 7 | `go test ./internal/platform/llm/...` passes (existing callers unaffected) |

## Progress Tracking

- [x] Task 1: Define Deployment, RouteRequest, SplitModelID in core
- [x] Task 2: Expand Router interface and fix runtime error wrapping
- [x] Task 3: Create deterministic router in pkg/aigateway/router
- [x] Task 4: Create DB-backed DeploymentSource and ExecutorFactory adapters
- [x] Task 5: Bootstrap model_deployment tuples from live DB
- [x] Task 6: Create ReBAC AuthorizationFilter adapter
- [x] Task 7: Make GetProviderForModel strict and verify callers
- [x] Task 8: Wire new router in main.go and replace ProviderRouter

**Total Tasks:** 8 | **Completed:** 8 | **Remaining:** 0

## Implementation Tasks

### Task 1: Define Deployment, RouteRequest, SplitModelID in pkg/aigateway/core

**Objective:** Add `Deployment`, `RouteRequest`, and `SplitModelID` to the core domain types.

**Dependencies:** None

**Files:**

- Modify: `pkg/aigateway/core/types.go`
- Modify: `pkg/aigateway/core/types_test.go`

**TDD Steps:**

1. **RED — SplitModelID tests:**
   ```go
   func TestSplitModelID(t *testing.T) {
       tests := []struct{ input, provider, model string }{
           {"gemini/models/gemini-2.5-flash", "gemini", "models/gemini-2.5-flash"},
           {"openai/gpt-4o", "openai", "gpt-4o"},
           {"gpt-4", "", "gpt-4"},
           {"", "", ""},
           {"a/b/c/d", "a", "b/c/d"},
       }
       // ... table-driven t.Run
   }
   ```
   Run: `go test ./pkg/aigateway/core/... -run TestSplitModelID` → fails (function doesn't exist).

2. **GREEN — Implement SplitModelID:**
   ```go
   func SplitModelID(modelID string) (provider, model string) {
       if i := strings.IndexByte(modelID, '/'); i >= 0 {
           return modelID[:i], modelID[i+1:]
       }
       return "", modelID
   }
   ```
   Run: `go test ./pkg/aigateway/core/... -run TestSplitModelID` → passes.

3. **RED — Deployment and RouteRequest tests:**
   ```go
   func TestDeployment_Fields(t *testing.T) { /* verify all fields assignable, zero values sensible */ }
   func TestRouteRequest_Fields(t *testing.T) { /* verify Principal, WorkspaceID, Model */ }
   ```
   Run: `go test ./pkg/aigateway/core/...` → fails (types don't exist).

4. **GREEN — Define structs:**
   ```go
   type Deployment struct {
       ID                uuid.UUID
       ProviderName      string
       ProviderType      string
       ModelID           string   // upstream model name, NOT composite provider/model
       DisplayName       string
       Enabled           bool
       CostPerInputToken  float64
       CostPerOutputToken float64
       SupportsTools     bool
   }

   type RouteRequest struct {
       Principal   Principal
       WorkspaceID *uuid.UUID
       Model       string // composite provider/model from client
   }
   ```
   Run: `go test ./pkg/aigateway/core/... -v` → all pass.

**Verify:** `go test ./pkg/aigateway/core/... -v && go vet ./pkg/aigateway/core/...`

---

### Task 2: Expand Router Interface and Fix Runtime Error Wrapping

**Objective:** Change `Router.Route()` signature to accept `*core.RouteRequest`. Add `DeploymentID` to `RouteDecision`. Fix `runtime.go` error wrapping that discards actual router errors.

**Dependencies:** Task 1

**Files:**

- Modify: `pkg/aigateway/runtime/interfaces.go`
- Modify: `pkg/aigateway/runtime/runtime.go`
- Modify: `pkg/aigateway/runtime/runtime_test.go`

**TDD Steps:**

1. **RED — RouteRequest flow-through test:**
   Write `TestExecute_RouteRequestFieldsFlowThrough` — mock router captures the `*core.RouteRequest`, assert `Principal`, `WorkspaceID`, `Model` match the inputs to `Execute`.
   Run: `go test ./pkg/aigateway/runtime/... -run RouteRequestFields` → fails (Route still takes `string`).

2. **GREEN — Change interface and runtime:**
   - `interfaces.go`: `Route(ctx context.Context, req *core.RouteRequest) (*RouteDecision, error)`
   - `RouteDecision`: add `DeploymentID string`
   - `runtime.go:111`: build `&core.RouteRequest{Principal: principal, WorkspaceID: workspaceID, Model: params.Model}`, pass to `rt.router.Route(ctx, req)`
   - `runtime.go:113`: change `fmt.Errorf("route: %w", core.ErrRouteNotFound)` → `fmt.Errorf("route: %w", err)` (preserve actual error)
   - Same changes at `runtime.go:207-210` (streaming path)
   - Update `mockRouter` in `runtime_test.go`: `Route(ctx, req *core.RouteRequest)`, optionally capture `req`
   Run: all existing tests compile.

3. **RED — Error preservation test:**
   Write `TestExecute_RouterErrorPreserved` — mock router returns `fmt.Errorf("no candidates for model X: %w", core.ErrRouteNotFound)`. Assert `errors.Is(err, core.ErrRouteNotFound)` AND `strings.Contains(err.Error(), "no candidates for model X")`.
   Run: → passes (confirms error is preserved, not replaced).

4. **GREEN — All tests pass:**
   Run: `go test ./pkg/aigateway/runtime/... -v` → all ~25 tests pass with updated mock signatures.

**Verify:** `go test ./pkg/aigateway/runtime/... -v -count=1`

---

### Task 3: Create Deterministic Router in pkg/aigateway/router

**Objective:** Define `DeploymentSource`, `AuthorizationFilter`, `ExecutorFactory` interfaces. Implement a `Router` that composes them: parse model → list candidates → filter auth → select first → create executor.

**Dependencies:** Task 1, Task 2

**Files:**

- Create: `pkg/aigateway/router/router.go`
- Create: `pkg/aigateway/router/router_test.go`

**TDD Steps:**

1. **RED — Interfaces and nil-source test:**
   Define interfaces:
   ```go
   type DeploymentSource interface {
       ListCandidates(ctx context.Context, providerName, modelID string) ([]core.Deployment, error)
   }
   type AuthorizationFilter interface {
       FilterAuthorized(ctx context.Context, principal core.Principal, deployments []core.Deployment) ([]core.Deployment, error)
   }
   type ExecutorFactory interface {
       CreateExecutor(ctx context.Context, providerName string) (runtime.Executor, error)
   }
   ```
   Write `TestRoute_NilDeploymentSource` → expects `core.ErrNotConfigured`.
   Run: → fails (Router struct doesn't exist).

2. **GREEN — Router skeleton:**
   ```go
   type Router struct {
       source  DeploymentSource
       authz   AuthorizationFilter
       factory ExecutorFactory
   }
   func New(opts ...Option) *Router { ... }
   func (r *Router) Route(ctx context.Context, req *core.RouteRequest) (*gwRuntime.RouteDecision, error) {
       if r.source == nil { return nil, fmt.Errorf("no deployment source: %w", core.ErrNotConfigured) }
       // ...
   }
   ```
   Run: `TestRoute_NilDeploymentSource` → passes.

3. **RED — Unqualified model test:**
   Write `TestRoute_UnqualifiedModel` — request model `"gpt-4"` (no `/`), expects `core.ErrRouteNotFound`.
   Run: → fails (not yet checked).

4. **GREEN — Add SplitModelID check:**
   ```go
   provider, modelID := core.SplitModelID(req.Model)
   if provider == "" {
       return nil, fmt.Errorf("unqualified model %q — expected provider/model: %w", req.Model, core.ErrRouteNotFound)
   }
   ```
   Run: → passes.

5. **RED — Happy path test:**
   Write `TestRoute_HappyPath` — mock source returns 1 deployment, mock factory returns executor, assert `RouteDecision.DeploymentID`, `ProviderName`, `ResolvedModel` correct.
   Run: → fails (routing logic not implemented).

6. **GREEN — Full routing logic:**
   ```go
   candidates, err := r.source.ListCandidates(ctx, provider, modelID)
   // error/empty check
   if r.authz != nil {
       candidates, err = r.authz.FilterAuthorized(ctx, req.Principal, candidates)
       // error/empty check
   }
   selected := candidates[0]
   executor, err := r.factory.CreateExecutor(ctx, selected.ProviderName)
   return &gwRuntime.RouteDecision{
       Executor:      executor,
       ResolvedModel: selected.ModelID,
       ProviderName:  selected.ProviderName,
       DeploymentID:  selected.ID.String(),
   }, nil
   ```
   Run: → passes.

7. **RED/GREEN — Additional tests:**
   - `TestRoute_NoCandidates` — source returns empty → `ErrRouteNotFound`
   - `TestRoute_AllFilteredByAuth` — source returns 2, filter returns empty → `ErrRouteNotFound`
   - `TestRoute_NilAuthFilter` — source returns 2, no filter → picks first
   - `TestRoute_GeminiModelID` — model `"gemini/models/gemini-2.5-flash"` → correct parse and route
   Run each: → passes.

**Verify:** `go test ./pkg/aigateway/router/... -v && go vet ./pkg/aigateway/router/...`

---

### Task 4: Create DB-Backed DeploymentSource and ExecutorFactory Adapters

**Objective:** Implement `DeploymentSource` against `provider_models` JOIN `model_providers` and `ExecutorFactory` against `ProviderRegistry.GetProvider()`.

**Dependencies:** Task 1, Task 3

**Files:**

- Create: `internal/platform/aigateway/deployment_source.go`
- Create: `internal/platform/aigateway/deployment_source_test.go`
- Create: `internal/platform/aigateway/executor_factory.go`
- Create: `internal/platform/aigateway/executor_factory_test.go`

**TDD Steps:**

1. **RED — DeploymentSource interface test:**
   Write `TestDBDeploymentSource_ListCandidates` with mock DB pool (use `pgxpool` mock or test helper). Query should match:
   ```sql
   SELECT pm.id, pm.model_id, pm.display_name, pm.is_enabled,
          pm.cost_per_input_token, pm.cost_per_output_token, pm.supports_tools,
          mp.name, mp.type
   FROM provider_models pm
   JOIN model_providers mp ON pm.provider_id = mp.id
   WHERE pm.model_id = $1 AND mp.name = $2
     AND pm.is_enabled = true AND mp.is_enabled = true
   ORDER BY mp.name, pm.model_id
   ```
   Run: → fails (struct doesn't exist).

2. **GREEN — Implement DBDeploymentSource:**
   ```go
   type DBDeploymentSource struct { pool *pgxpool.Pool }
   func NewDBDeploymentSource(pool *pgxpool.Pool) *DBDeploymentSource { ... }
   func (s *DBDeploymentSource) ListCandidates(ctx context.Context, providerName, modelID string) ([]core.Deployment, error) { ... }
   ```
   Run: → passes.

3. **RED — Gemini model ID test:**
   Write `TestDBDeploymentSource_GeminiModelID` — passes provider=`gemini`, modelID=`models/gemini-2.5-flash`, asserts query uses these values correctly.
   Run: → passes (exercises the query with internal-slash model IDs).

4. **RED — ExecutorFactory test:**
   Write `TestRegistryExecutorFactory_CreateExecutor` with mock `ProviderGetter` interface (`GetProvider(ctx, name) (providers.Provider, error)`). Assert returned executor delegates Completion/CompletionStream.
   Run: → fails (struct doesn't exist).

5. **GREEN — Implement RegistryExecutorFactory:**
   ```go
   type ProviderGetter interface {
       GetProvider(ctx context.Context, name string) (providers.Provider, error)
   }
   type RegistryExecutorFactory struct { getter ProviderGetter }
   func NewRegistryExecutorFactory(getter ProviderGetter) *RegistryExecutorFactory { ... }
   func (f *RegistryExecutorFactory) CreateExecutor(ctx context.Context, providerName string) (runtime.Executor, error) {
       provider, err := f.getter.GetProvider(ctx, providerName)
       if err != nil { return nil, err }
       return &ProviderExecutor{provider: provider}, nil
   }
   ```
   Run: → passes.

**Verify:** `go test ./internal/platform/aigateway/... -v -run "DeploymentSource|ExecutorFactory"`

---

### Task 5: Bootstrap model_deployment Tuples from Live DB

**Objective:** Add a programmatic bootstrap function that reads `provider_models` rows from PostgreSQL and writes corresponding `model_deployment` tuples to SpiceDB. Call it on startup so deployment-level authorization is testable end-to-end in dev without static seed files.

**Dependencies:** None (can be done in parallel with Tasks 1-4)

**Files:**

- Create: `internal/platform/aigateway/deployment_bootstrap.go`
- Create: `internal/platform/aigateway/deployment_bootstrap_test.go`
- Modify: `cmd/server/main.go` (call bootstrap after SpiceDB and DB are ready)

**Key Decisions / Notes:**

- **Programmatic, not static YAML.** `model_deployment` resource IDs are `provider_models.id` (DB-generated UUIDs). A static `relationships.yaml` with invented UUIDs would drift from the DB. The bootstrap function queries real `provider_models` rows and writes tuples using their actual IDs.
- **Bootstrap function signature:** `EnsureDeploymentTuples(ctx context.Context, checker rebac.Checker, pool *pgxpool.Pool) error`
- **Query:** Same join as `DeploymentSource` — `SELECT pm.id, mp.name FROM provider_models pm JOIN model_providers mp ON pm.provider_id = mp.id WHERE pm.is_enabled = true AND mp.is_enabled = true`
- **Tuple writes:** For each deployment, write:
  - `model_deployment:<pm.id>#provider@provider:<mp.name>` (link deployment to provider)
  - `model_deployment:<pm.id>#user_access@user:*` (grant all users access in dev — production would use specific grants)
- **Idempotent:** SpiceDB `WriteRelationships` with `TOUCH` operation is safe to call repeatedly. Same pattern as `main.go:196`.
- **Startup integration:** Call after `rt.AuthzChecker` and `rt.DB.Pool` are available, guarded by `if rt.AuthzChecker != nil && rt.DB.Pool != nil`. Log the count of tuples written.
- **`deploy/dev/scripts/dev-up.sh`** currently loads only `schema.zed`. After this task, programmatic bootstrap handles relationships — no script change needed.

**TDD Steps:**

1. **RED — Bootstrap function test:**
   Write `TestEnsureDeploymentTuples` with mock checker and mock DB pool. Mock pool returns 2 `provider_models` rows. Assert `checker.WriteRelationships` called with correct tuples (resource type `model_deployment`, resource ID from `pm.id`, relations `provider` and `user_access`).
   Run: → fails (function doesn't exist).

2. **GREEN — Implement EnsureDeploymentTuples:**
   ```go
   func EnsureDeploymentTuples(ctx context.Context, checker rebac.Checker, pool *pgxpool.Pool) error {
       rows, err := pool.Query(ctx, `
           SELECT pm.id, mp.name FROM provider_models pm
           JOIN model_providers mp ON pm.provider_id = mp.id
           WHERE pm.is_enabled = true AND mp.is_enabled = true
       `)
       // ... iterate rows, build RelationshipUpdate slice, call checker.WriteRelationships
   }
   ```
   Run: → passes.

3. **RED/GREEN — Empty table test:**
   Write `TestEnsureDeploymentTuples_NoRows` — empty DB returns no error, no writes.
   Run: → passes.

4. **Wire into main.go:**
   Add after SpiceDB health check block:
   ```go
   if rt.AuthzChecker != nil && rt.DB.Pool != nil {
       if err := aigateway.EnsureDeploymentTuples(ctx, rt.AuthzChecker, rt.DB.Pool); err != nil {
           slog.Warn("failed to bootstrap model_deployment tuples", "error", err)
       }
   }
   ```
   Run: `go build ./cmd/server/...` → succeeds.

**Definition of Done:**

- [ ] `EnsureDeploymentTuples` queries real `provider_models` rows and writes `model_deployment` tuples to SpiceDB
- [ ] Tuples use `provider_models.id` as resource ID (not invented UUIDs)
- [ ] Idempotent — safe to call on every startup
- [ ] Called in `main.go` after SpiceDB and DB are available
- [ ] Unit tests with mock checker and mock DB pool
- [ ] `go test ./internal/platform/aigateway/... -v -run "DeploymentTuples"` passes

**Verify:** `go test ./internal/platform/aigateway/... -v -run "DeploymentTuples" && go build ./cmd/server/...`

---

### Task 6: Create ReBAC AuthorizationFilter Adapter

**Objective:** Implement `AuthorizationFilter` that checks `model_deployment#use` via `rebac.Checker` for each candidate deployment. Fail-open by default; configurable StrictMode for production.

**Dependencies:** Task 1, Task 3, Task 5 (for E2E validation)

**Files:**

- Create: `internal/platform/aigateway/auth_filter.go`
- Create: `internal/platform/aigateway/auth_filter_test.go`

**TDD Steps:**

1. **RED — All authorized test:**
   Write `TestReBACSAuthFilter_AllAuthorized` — mock checker returns `true` for all candidates, assert all pass through.
   Run: → fails (struct doesn't exist).

2. **GREEN — Implement ReBACSAuthFilter:**
   ```go
   type ReBACSAuthFilter struct {
       checker    rebac.Checker
       strictMode bool
   }
   func NewReBACSAuthFilter(checker rebac.Checker, strict bool) *ReBACSAuthFilter { ... }
   func (f *ReBACSAuthFilter) FilterAuthorized(ctx context.Context, principal core.Principal, deployments []core.Deployment) ([]core.Deployment, error) {
       subjectType, subjectID := mapSubject(principal)
       var authorized []core.Deployment
       for _, d := range deployments {
           allowed, err := f.checker.Check(ctx, rebac.CheckRequest{
               ResourceType: "model_deployment",
               ResourceID:   d.ID.String(),
               Permission:   "use",
               SubjectType:  subjectType,
               SubjectID:    subjectID,
           })
           if err != nil {
               if f.strictMode {
                   return nil, fmt.Errorf("model_deployment %s auth check: %w", d.ID, err)
               }
               slog.Warn("model_deployment auth check failed, including candidate (fail-open)",
                   "deployment_id", d.ID, "error", err)
               authorized = append(authorized, d)
               continue
           }
           if allowed {
               authorized = append(authorized, d)
           }
       }
       return authorized, nil
   }
   ```
   Run: → passes.

3. **RED/GREEN — Additional tests:**
   - `TestReBACSAuthFilter_NoneAuthorized` — checker returns `false` for all → empty slice
   - `TestReBACSAuthFilter_Mixed` — checker returns `true` for 1 of 3 → 1 result
   - `TestReBACSAuthFilter_CheckerError_FailOpen` — `strictMode: false`, checker returns error → candidate included, log warning
   - `TestReBACSAuthFilter_CheckerError_StrictMode` — `strictMode: true`, checker returns error → returns error
   Run each: → passes.

**Verify:** `go test ./internal/platform/aigateway/... -v -run "AuthFilter"`

---

### Task 7: Make GetProviderForModel Strict and Verify Callers

**Objective:** Remove the unsafe "first enabled provider" fallback from `GetProviderForModel`. Return a clear error for unqualified model IDs. Replace local `splitModelID` with shared `core.SplitModelID`.

**Dependencies:** Task 1 (for `core.SplitModelID`)

**Files:**

- Modify: `internal/platform/llm/registry.go`
- Modify: `internal/platform/llm/registry_test.go`

**TDD Steps:**

1. **RED — Unqualified model returns error:**
   Write or update `TestGetProviderForModel_UnqualifiedModel` — pass `"gpt-4"` (no `/`), assert error contains `ErrUnqualifiedModel` and mentions expected format.
   Run: → fails (current code falls back to first enabled).

2. **GREEN — Remove fallback, add error:**
   ```go
   var ErrUnqualifiedModel = errors.New("unqualified model ID")

   func (r *ProviderRegistry) GetProviderForModel(ctx context.Context, modelID string) (providers.Provider, string, string, error) {
       // ...
       providerName, model := core.SplitModelID(modelID)
       if providerName == "" {
           return nil, "", "", fmt.Errorf("unqualified model ID %q — expected \"provider/model\": %w", modelID, ErrUnqualifiedModel)
       }
       // ... existing GetProvider logic
   }
   ```
   Remove the old `splitModelID` local function. Import `core`.
   Run: → passes.

3. **RED/GREEN — Qualified model still works:**
   Verify existing `TestGetProviderForModel_QualifiedModel` (or similar) passes — `"openai/gpt-4o"` → provider=`openai`, model=`gpt-4o`.
   Run: → passes.

4. **Caller verification (read-only):**
   - `internal/chat/message_handler.go:436` — passes `conv.ModelID` set by model picker (`provider/model`). No change needed.
   - `internal/chat/message_handler.go:1075` — passes `targetModel` from `conv.ModelID` or `req.ModelID`. No change needed.
   - `internal/agents/executor.go:68` — passes `resolveModel()` output which constructs `provider/model`. No change needed. **Accepted debt:** `executor.go:153` treats any `ModelFamily` containing `/` as qualified — a `models/gemini-2.5-flash` value would mismatch. This fails today (no provider "models") and is not made worse by the strict change.

**Verify:** `go test ./internal/platform/llm/... -v -count=1`

---

### Task 8: Wire New Router in main.go and Replace ProviderRouter

**Objective:** Replace `ProviderRouter` with the new composable router. Wire all adapters. Remove dead code.

**Dependencies:** Task 2, Task 3, Task 4, Task 5, Task 6, Task 7

**Files:**

- Modify: `cmd/server/main.go`
- Modify: `internal/platform/aigateway/router.go` → rename to `executor.go`
- Modify: `internal/platform/aigateway/adapters_test.go` (remove `mockProviderGetter` if present)

**TDD Steps:**

1. **Remove ProviderRouter and ProviderGetter:**
   - Delete `ProviderRouter`, `NewProviderRouter`, `ProviderGetter` from `router.go`
   - Keep `ProviderExecutor` (used by `RegistryExecutorFactory`)
   - Rename `router.go` → `executor.go`
   - Remove `mockProviderGetter` from `adapters_test.go` if present
   Run: `go build ./internal/platform/aigateway/...` → succeeds.

2. **Update main.go wiring:**
   Replace:
   ```go
   gwRouter = aigateway.NewProviderRouter(providerRegistry)
   ```
   With:
   ```go
   deploymentSource := aigateway.NewDBDeploymentSource(rt.DB.Pool)
   executorFactory := aigateway.NewRegistryExecutorFactory(providerRegistry)
   var authFilter gwRouter_pkg.AuthorizationFilter
   if rt.AuthzChecker != nil {
       authFilter = aigateway.NewReBACSAuthFilter(rt.AuthzChecker, false) // fail-open for Phase 4
   }
   gwRouter = gwRouter_pkg.New(
       gwRouter_pkg.WithDeploymentSource(deploymentSource),
       gwRouter_pkg.WithAuthorizationFilter(authFilter),
       gwRouter_pkg.WithExecutorFactory(executorFactory),
   )
   ```
   Import: `gwRouter_pkg "github.com/redhat/chatplatform/pkg/aigateway/router"`
   Run: `go build ./cmd/server/...` → succeeds.

3. **Verify full test suite:**
   Run: `go test ./pkg/aigateway/... ./internal/platform/aigateway/... ./internal/platform/llm/... -v -count=1` → all pass.

4. **Verify build and vet:**
   Run: `go build ./cmd/server/... && go vet ./...` → clean.

**Verify:**

- `go build ./cmd/server/...`
- `go test ./pkg/aigateway/... ./internal/platform/aigateway/... ./internal/platform/llm/... -v -count=1`
- `go vet ./...`

---

## Design Decisions

- **RouteRequest carries identity:** `RouteRequest` deliberately includes `Principal` and `WorkspaceID` even though only `AuthorizationFilter` uses them within the router. This avoids a future breaking interface change when workspace-scoped deployment/provider permissions are added.
- **Fail-open is the default, not enforced auth:** Phase 4 builds the auth filtering infrastructure but does not enforce it by default. `StrictMode: false` means SpiceDB check errors result in candidates passing through. This is intentional — `model_deployment` tuples may not be seeded in all environments. The post-route `provider_use` policy stage (Phase 3) provides provider-level authorization as a backstop. Production enforcement requires: (1) seed `model_deployment` tuples, (2) set `StrictMode: true`.
- **Deterministic selection order:** The router picks the first authorized candidate ordered by provider name. This is predictable; Phase 7 should consider randomized or round-robin selection.
- **`resolveModel` ambiguity is accepted debt:** The agent executor's `resolveModel` function at `executor.go:153` treats any string containing `/` as a qualified model ID. A `models/gemini-2.5-flash` value in `InstallOverrides.ModelFamily` would be treated as provider=`models`, which fails. This is pre-existing behavior that the strict change does not worsen. Fixing `resolveModel` itself is out of scope for this routing plan.

## Open Questions

None — all design decisions resolved during planning.

## Forward Trace Summary

| ID | Requirement | Status After This Phase | Destination |
|----|-------------|------------------------|-------------|
| AGW-R10 | Health-aware, fallback-aware, deployment-aware routing | **Partially implemented** — deployment-aware routing with deterministic selection. Auth filtering infrastructure built, not enforced by default. Health = is_enabled only. No fallback/retry. | Phase 7 (health probes, cooldown, retry, fallback orchestration) |
| AGW-R11 | Operational routing metadata (retries, fallbacks, routed-provider headers) | Not started — `RouteDecision` has `DeploymentID` but no retry/fallback metadata | Phase 7 |
| AGW-R13 | Phased plans do not silently drop details | Satisfied — this forward trace documents all deferred scope | Cross-phase |
| AGW-R7 | Keep any-llm-go as execution substrate | Preserved — `ExecutorFactory` wraps `ProviderRegistry.GetProvider()` which creates any-llm-go providers | Cross-phase |
| AGW-R12 | Package boundaries optimized for AI-assisted development | Preserved — new `pkg/aigateway/router/` follows established patterns, <400 lines per file | Cross-phase |

## Deferred Ideas

- **LookupResources for batch authorization** — instead of checking `model_deployment#use` per candidate, use `rebac.LookupResources` to get all authorized deployments in one call. Better for large candidate sets but premature optimization for Phase 4 (typically 1-5 candidates per model).
- **Priority/weight-based selection** — the deterministic router picks the first authorized candidate. Later phases could add priority fields to deployments for weighted selection.
- **Budget-per-deployment filtering** — when budget becomes deployment-scoped (Phase 8), the router can filter candidates by per-deployment cost thresholds.
- **Fix `resolveModel` input validation** — add provider-name validation to reject model IDs where the parsed provider prefix doesn't match a known provider type. Belongs in agent executor cleanup, not routing.
