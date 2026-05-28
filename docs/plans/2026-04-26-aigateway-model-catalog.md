# AI Gateway Model Catalog Implementation Plan

Created: 2026-04-26
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

## Summary

**Goal:** Create `pkg/aigateway/catalog` with logical model, offering, and alias domain types. Add alias resolution logic (testable, not yet wired to the router request path). Expand the runtime `Catalog` interface with `GetModel`. Add `GET /openai/v1/models/{id}` endpoint returning capability metadata (supports_tools, max_context_tokens) from existing DB columns. Keep `GET /openai/v1/models` response unchanged (thin, OpenAI-compatible). Evolve `CatalogAdapter` to own its DB queries directly (replace `chat.ModelLister` dependency).

**Architecture:** New `pkg/aigateway/catalog/` package defines domain types (LogicalModel, Offering, Alias) and a standalone `Resolver` for alias → composite model ID resolution. Core types gain `Capabilities` and `ModelDetail`. The runtime `Catalog` interface adds `GetModel`. `CatalogAdapter` in `internal/platform/aigateway/` takes `*pgxpool.Pool` directly and implements both `ListModels` and `GetModel`. A new `HandleGetModel` handler serves `GET /openai/v1/models/{id}`.

**Tech Stack:** Go, PostgreSQL (existing tables, no schema changes)

**Requirement coverage:** AGW-R8 (partial — catalog types and enriched metadata delivered; alias resolution to deployment wiring deferred). AGW-R10 (partial — catalog exposes deployment-aware model data; routing integration deferred). AGW-R13 (satisfied by forward trace).

## Scope

### In Scope

- `pkg/aigateway/catalog/` package: `LogicalModel`, `Offering`, `Alias` domain types
- `pkg/aigateway/catalog/` alias `Resolver` with in-memory map-based resolution (testable standalone)
- `core.Capabilities` struct: `SupportsTools`, `MaxContextTokens`
- `core.ModelDetail` struct: enriched model info with capabilities
- `core.ErrModelNotFound` sentinel error
- Expanded `runtime.Catalog` interface: add `GetModel(ctx, modelID) (*core.ModelDetail, error)`
- `runtime.GetModel` passthrough method
- `CatalogAdapter` refactored to take `*pgxpool.Pool` directly (drop `chat.ModelLister` dependency)
- `CatalogAdapter.GetModel` — per-model query returning `*core.ModelDetail` with capabilities
- `oaiproto.ModelDetailResponse` and `oaiproto.ModelCapabilities` protocol types
- `HandleGetModel` handler in `internal/openaicompat/handler.go`
- `GET /openai/v1/models/{id}` route registration
- `main.go` wiring update (`NewCatalogAdapter(pool)` instead of `NewCatalogAdapter(modelLister)`)

### Out of Scope

- New DB tables (`model_families`, `model_aliases`) — deferred to dedicated schema migration phase per namespacing strategy
- New DB columns (`supports_vision`, `supports_reasoning`) — no schema changes in this phase
- Wiring alias resolution into the router request path — aliases are defined but not consumed at runtime (AGW-R8 partial)
- Pricing metadata in API responses — pricing stays internal for budget enforcement only
- Provider-type heuristics for capabilities — only DB-stored facts exposed
- `GET /openai/v1/models` response changes — list response stays thin/standard
- Router changes — the router still requires strict `provider/model` format
- DeploymentSource integration with catalog — deferred until alias resolution is wired

## Approach

**Chosen:** New `pkg/aigateway/catalog` package with standalone domain types and resolver

**Why:** Follows the roadmap's planned package structure and establishes the domain boundary before schema changes arrive. The cost is a package that doesn't participate in the request path yet (alias resolver is unwired), but it provides the foundation that the schema migration and routing integration phases build on.

**Alternatives considered:**
- **Evolve CatalogAdapter inline** — keep everything in `internal/platform/aigateway/catalog.go`, skip `pkg/` package. Simpler for this phase but doesn't establish the catalog domain boundary. Rejected because the router phase already pushed routing into `pkg/`; keeping catalog in `internal/` would repeat the same short-term shortcut.
- **Full schema + wiring** — new tables, full alias resolution wired to router. Higher value but bigger blast radius and couples three concerns (schema migration, domain types, routing integration) into one plan. Rejected to keep scope manageable.

## Context for Implementer

> Write for an implementer who has never seen the codebase.

### Patterns to follow

- **Runtime option pattern:** `pkg/aigateway/runtime/runtime.go:23-58` — functional options `WithRouter()`, `WithCatalog()`, etc. The runtime already has `WithCatalog`.
- **Platform adapter pattern:** `internal/platform/aigateway/catalog.go` — adapters that bridge `pkg/` interfaces to `internal/` implementations.
- **DB query join pattern:** `internal/chat/model_lister_adapter.go:22-27` — the canonical `provider_models JOIN model_providers WHERE is_enabled` query. The enriched `CatalogAdapter` should follow this pattern with added columns.
- **Core types pattern:** `pkg/aigateway/core/types.go` — domain types with doc comments explaining field semantics and mapping to DB columns.
- **Handler pattern:** `internal/openaicompat/handler.go:176-201` — `HandleListModels` maps `core.ModelInfo` → `oaiproto.Model` and writes JSON. `HandleGetModel` follows the same shape.
- **Route registration:** `internal/openaicompat/routes.go` — chi router with scope middleware.

### Conventions

- Package names: lowercase single word (`catalog`, `core`)
- Interfaces: small, focused
- Errors: sentinel errors in `pkg/aigateway/core/errors.go`
- Context: always first parameter
- Tests: table-driven with `t.Run()`, mocks as unexported structs in `_test.go`
- JSON tags: snake_case, omitempty for optional fields

### Key files

| File | Role |
|------|------|
| `pkg/aigateway/core/types.go` | Domain types: Principal, ModelInfo, Deployment, RouteRequest |
| `pkg/aigateway/core/errors.go` | Sentinel errors: ErrRouteNotFound, ErrUnauthorized, etc. |
| `pkg/aigateway/runtime/interfaces.go` | Catalog, Router, Executor, BudgetChecker interfaces |
| `pkg/aigateway/runtime/runtime.go` | Runtime orchestration — has `ListModels` passthrough |
| `pkg/aigateway/protocol/openai/types.go` | Model, ModelListResponse, Error types |
| `internal/platform/aigateway/catalog.go` | Current CatalogAdapter wrapping chat.ModelLister |
| `internal/openaicompat/handler.go` | HandleListModels, HandleChatCompletions |
| `internal/openaicompat/routes.go` | Route registration (2 routes currently) |
| `internal/chat/model_lister_adapter.go` | DBModelLister — canonical DB query pattern |
| `cmd/server/main.go:403-448` | Gateway runtime wiring |

### Gotchas

- **`CatalogAdapter` currently wraps `chat.ModelLister`** (an interface in `internal/chat/handler.go:20`). This plan replaces that dependency with `*pgxpool.Pool` so the catalog adapter owns its queries. The `chat.ModelLister` and `DBModelLister` are NOT deleted — the chat handler still uses them for the model picker endpoint.
- **`provider_models.model_id` is the upstream model name** (e.g., `models/gemini-2.5-flash`), NOT composite `provider/model`. The composite format is constructed by callers — the catalog adapter must do the same when building `ModelInfo.ID`.
- **`core.SplitModelID`** splits on the FIRST `/` only. Gemini IDs have internal slashes (e.g., `gemini/models/gemini-2.5-flash` → provider=`gemini`, model=`models/gemini-2.5-flash`).
- **Model ID format in routes:** `GET /models/{id}` receives the composite `provider/model` format (e.g., `gemini/models/gemini-2.5-flash`). Chi's `{id}` only captures up to the next `/`, so the route must use `{id:*}` or `*` wildcard to capture the full path.
- **`max_context_tokens` can be NULL in DB** — handle NULL scan gracefully (use `sql.NullInt32` or `*int`).
- **`supports_tools` was added in migration 000028** — all rows have a value (DEFAULT false).

### Domain context

The namespacing strategy (`docs/plans/2026-04-25-model-namespacing-and-pricing-strategy.md`) defines three identity layers:

1. **Logical model** — what the model fundamentally is (e.g., `gpt-4o` across providers)
2. **Provider offering** — a specific provider's route to a model (e.g., `openai/gpt-4o`, `azure-openai/gpt-4o`)
3. **Client alias** — a compatibility name clients may send (e.g., bare `gpt-4o`)

In this phase, these concepts are defined as Go types in `pkg/aigateway/catalog/` and the resolver can map aliases to composite model IDs. But none of this is wired into the request path — the router still requires explicit `provider/model` format. The DB schema is unchanged; these concepts exist purely in code.

## Assumptions

- All existing callers of `NewCatalogAdapter(modelLister)` can be updated to `NewCatalogAdapter(pool)` — supported by `main.go:422-423` being the only call site. Task 5 depends on this.
- `provider_models.supports_tools` column exists in all environments — supported by migration 000028. Tasks 4, 5 depend on this.
- `provider_models.max_context_tokens` is nullable — supported by migration 000013 (no NOT NULL constraint). Task 4 depends on this.
- Chi router supports wildcard path capture for model IDs containing slashes — supported by chi docs (`{param:*}` or `/*` patterns). Task 5 depends on this.
- The `runtime.Catalog` interface is only implemented by `CatalogAdapter` and mock types in tests — supported by `Grep` finding no other implementations. Task 3 depends on this.

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Chi wildcard path capture doesn't work for model IDs with slashes | Low | Medium | Verify chi `{id:*}` behavior in Task 5 test. Fallback: URL-encode model IDs or use query param. |
| Changing `NewCatalogAdapter` signature breaks other callers | Very Low | Medium | Only one call site in `main.go:422`. Verified by Grep. |
| `max_context_tokens` NULL values cause scan errors | Medium | Low | Use `*int` or handle NULL explicitly in scan. Test with NULL values. |
| Catalog domain types drift from future schema design | Low | Low | Types follow the namespacing strategy doc. When schema migration arrives, types evolve to match. Acceptable — types are cheap to change. |

## Goal Verification

### Truths

1. `pkg/aigateway/catalog` package exists with `LogicalModel`, `Offering`, `Alias` types and a tested `Resolver`
2. `core.ModelDetail` carries capability metadata (`SupportsTools`, `MaxContextTokens`) from DB
3. `GET /openai/v1/models` response is unchanged (thin OpenAI-compatible format)
4. `GET /openai/v1/models/{id}` returns enriched model detail with capabilities for a valid model ID
5. `GET /openai/v1/models/{id}` returns 404 for nonexistent models
6. `CatalogAdapter` no longer depends on `chat.ModelLister` — owns its DB queries via `*pgxpool.Pool`
7. All existing tests pass with the expanded `Catalog` interface

### Artifacts

| Truth | Supporting Artifact |
|-------|-------------------|
| 1 | `pkg/aigateway/catalog/types.go`, `resolver.go`, `resolver_test.go` |
| 2 | `pkg/aigateway/core/types.go` (ModelDetail, Capabilities), `internal/platform/aigateway/catalog.go` (GetModel query) |
| 3 | Existing `HandleListModels` unchanged — verified by existing tests |
| 4 | `internal/openaicompat/handler.go` (HandleGetModel) + `handler_test.go` |
| 5 | `handler_test.go` (404 test case) |
| 6 | `internal/platform/aigateway/catalog.go` (pool-based), `cmd/server/main.go` wiring |
| 7 | `pkg/aigateway/runtime/runtime_test.go` |

## Progress Tracking

- [x] Task 1: Catalog domain types and alias resolver
- [x] Task 2: Core types expansion (Capabilities, ModelDetail, ErrModelNotFound)
- [x] Task 3: Expand Catalog interface and runtime
- [x] Task 4: Refactor CatalogAdapter to pool-based with GetModel
- [x] Task 5: Protocol types and GET /models/{id} handler
- [x] Task 6: Wire updated catalog in main.go and verify build

**Total Tasks:** 6 | **Completed:** 6 | **Remaining:** 0

## Implementation Tasks

### Task 1: Catalog Domain Types and Alias Resolver

**Objective:** Create `pkg/aigateway/catalog/` with logical model, offering, and alias types. Implement a standalone `Resolver` that maps aliases to composite model IDs.

**Dependencies:** None

**Files:**

- Create: `pkg/aigateway/catalog/types.go`
- Create: `pkg/aigateway/catalog/resolver.go`
- Create: `pkg/aigateway/catalog/resolver_test.go`

**Key Decisions / Notes:**

- Types follow the two-layer identity model from `docs/plans/2026-04-25-model-namespacing-and-pricing-strategy.md`
- Resolver is in-memory, map-based — data comes from code-level configuration, not DB
- Resolver is standalone — not wired to router or request path
- `Offering.CompositeID` = `fmt.Sprintf("%s/%s", ProviderName, UpstreamModelID)` — same format the router expects

**Definition of Done:**

- [ ] `LogicalModel`, `Offering`, `Alias` types defined with doc comments
- [ ] `Resolver` created from `[]Alias` and `[]Offering`, resolves alias → `ResolvedAlias`
- [ ] Resolution rules: exact alias match to offering → direct; alias match to logical model → first offering for that model; no match → passthrough (return input as composite ID)
- [ ] Tests cover: direct offering alias, logical model alias, no-match passthrough, empty resolver
- [ ] `go test ./pkg/aigateway/catalog/... -v` passes

**Verify:** `go test ./pkg/aigateway/catalog/... -v && go vet ./pkg/aigateway/catalog/...`

---

### Task 2: Core Types Expansion (Capabilities, ModelDetail, ErrModelNotFound)

**Objective:** Add `Capabilities`, `ModelDetail`, and `ErrModelNotFound` to the core package.

**Dependencies:** None (parallel with Task 1)

**Files:**

- Modify: `pkg/aigateway/core/types.go`
- Modify: `pkg/aigateway/core/errors.go`
- Modify: `pkg/aigateway/core/types_test.go`

**Key Decisions / Notes:**

- `Capabilities` has two fields from existing DB: `SupportsTools bool`, `MaxContextTokens int` (0 = unknown)
- `ModelDetail` is a richer version of `ModelInfo` — used by the detail endpoint, not the list
- `ModelInfo` stays unchanged — list endpoint keeps working as-is
- `ErrModelNotFound` is a sentinel like `ErrRouteNotFound`

**Definition of Done:**

- [ ] `Capabilities` struct with `SupportsTools` and `MaxContextTokens`
- [ ] `ModelDetail` struct with ID, Name, Provider, ProviderType, Capabilities, CreatedAt
- [ ] `ErrModelNotFound` in errors.go
- [ ] Tests verify struct fields are assignable and zero values are sensible
- [ ] `go test ./pkg/aigateway/core/... -v` passes

**Verify:** `go test ./pkg/aigateway/core/... -v && go vet ./pkg/aigateway/core/...`

---

### Task 3: Expand Catalog Interface and Runtime

**Objective:** Add `GetModel` to the `runtime.Catalog` interface. Add a `GetModel` passthrough method on `Runtime`. Update runtime tests.

**Dependencies:** Task 2

**Files:**

- Modify: `pkg/aigateway/runtime/interfaces.go`
- Modify: `pkg/aigateway/runtime/runtime.go`
- Modify: `pkg/aigateway/runtime/runtime_test.go`

**Key Decisions / Notes:**

- `Catalog` interface gains: `GetModel(ctx context.Context, modelID string) (*core.ModelDetail, error)`
- `Runtime.GetModel` returns `ErrNotConfigured` if no catalog, delegates otherwise
- All existing `mockCatalog` in tests must be updated to include `GetModel`
- Existing `ListModels` tests must still pass unchanged

**Definition of Done:**

- [ ] `Catalog` interface has `GetModel` method
- [ ] `Runtime.GetModel` delegates to catalog or returns `ErrNotConfigured`
- [ ] Test: `GetModel` with nil catalog returns `ErrNotConfigured`
- [ ] Test: `GetModel` delegates to mock catalog and returns result
- [ ] Test: `GetModel` propagates `ErrModelNotFound` from catalog
- [ ] All existing runtime tests pass
- [ ] `go test ./pkg/aigateway/runtime/... -v` passes

**Verify:** `go test ./pkg/aigateway/runtime/... -v -count=1`

---

### Task 4: Refactor CatalogAdapter to Pool-Based with GetModel

**Objective:** Replace `chat.ModelLister` dependency with `*pgxpool.Pool`. Implement `GetModel` with per-model query returning `*core.ModelDetail` with capabilities.

**Dependencies:** Task 2, Task 3

**Files:**

- Modify: `internal/platform/aigateway/catalog.go`
- Modify: `internal/platform/aigateway/adapters_test.go` (or create `catalog_test.go`)

**Key Decisions / Notes:**

- `NewCatalogAdapter(pool *pgxpool.Pool)` replaces `NewCatalogAdapter(lister chat.ModelLister)`
- `ListModels` uses same query as `chat.DBModelLister.ListEnabledModels` — just owned by the adapter now
- `GetModel` query:
  ```sql
  SELECT pm.model_id, pm.display_name, pm.supports_tools, pm.max_context_tokens,
         pm.created_at, mp.name, mp.type
  FROM provider_models pm
  JOIN model_providers mp ON pm.provider_id = mp.id
  WHERE pm.model_id = $1 AND mp.name = $2
    AND pm.is_enabled = true AND mp.is_enabled = true
  ```
- `GetModel` accepts composite `provider/model` ID, uses `core.SplitModelID` to parse
- Returns `core.ErrModelNotFound` for no rows
- `max_context_tokens` is nullable — scan into `*int`, convert to `int` (0 if NULL)
- `chat.ModelLister` and `chat.DBModelLister` are NOT deleted — chat handler still uses them

**Definition of Done:**

- [ ] `CatalogAdapter` takes `*pgxpool.Pool`, not `chat.ModelLister`
- [ ] `ListModels` returns same results as before (behavior-preserving)
- [ ] `GetModel` returns `*core.ModelDetail` with capabilities for valid model
- [ ] `GetModel` returns `core.ErrModelNotFound` for nonexistent model
- [ ] `GetModel` returns `core.ErrModelNotFound` for unqualified model ID (no `/`)
- [ ] `max_context_tokens` NULL handled gracefully (0 in Capabilities)
- [ ] Tests with mock DB pool (pgxmock or test helpers)
- [ ] `go test ./internal/platform/aigateway/... -v -run "Catalog"` passes

**Verify:** `go test ./internal/platform/aigateway/... -v -run "Catalog"`

---

### Task 5: Protocol Types and GET /models/{id} Handler

**Objective:** Add `ModelDetailResponse` protocol type. Add `HandleGetModel` handler. Register `GET /openai/v1/models/{id}` route.

**Dependencies:** Task 3, Task 4

**Files:**

- Modify: `pkg/aigateway/protocol/openai/types.go`
- Modify: `internal/openaicompat/handler.go`
- Modify: `internal/openaicompat/routes.go`
- Create or modify: `internal/openaicompat/handler_test.go`

**Key Decisions / Notes:**

- Protocol types:
  ```go
  type ModelCapabilities struct {
      SupportsTools    bool `json:"supports_tools"`
      MaxContextTokens int  `json:"max_context_tokens,omitempty"`
  }

  type ModelDetailResponse struct {
      ID           string            `json:"id"`
      Object       string            `json:"object"`
      Created      int64             `json:"created"`
      OwnedBy      string            `json:"owned_by"`
      Capabilities ModelCapabilities  `json:"capabilities"`
  }
  ```
- `HandleGetModel` extracts model ID from chi URL params. Because model IDs contain `/` (e.g., `gemini/models/gemini-2.5-flash`), use chi wildcard: `r.Get("/models/*", h.HandleGetModel)` and extract with `chi.URLParam(r, "*")`
- Maps `core.ErrModelNotFound` → HTTP 404 with OpenAI error format
- `auth.RequireScope("chat:read")` middleware — same as `GET /models`
- Route order matters: `GET /models` (exact) before `GET /models/*` (wildcard)

**Definition of Done:**

- [ ] `ModelCapabilities` and `ModelDetailResponse` types defined
- [ ] `HandleGetModel` returns 200 with `ModelDetailResponse` for valid model
- [ ] `HandleGetModel` returns 404 (OpenAI error format) for nonexistent model
- [ ] `HandleGetModel` returns 400 for empty model ID
- [ ] Route registered with `chat:read` scope
- [ ] Model IDs with slashes (e.g., `gemini/models/gemini-2.5-flash`) resolve correctly
- [ ] Tests cover: happy path, not found, empty ID, slash-containing ID
- [ ] `go test ./internal/openaicompat/... -v` passes

**Verify:** `go test ./internal/openaicompat/... ./pkg/aigateway/protocol/openai/... -v -count=1`

---

### Task 6: Wire Updated Catalog in main.go and Verify Build

**Objective:** Update `main.go` to pass `*pgxpool.Pool` to `NewCatalogAdapter`. Verify full build and test suite.

**Dependencies:** Task 4, Task 5

**Files:**

- Modify: `cmd/server/main.go`

**Key Decisions / Notes:**

- Replace `aigateway.NewCatalogAdapter(modelLister)` with `aigateway.NewCatalogAdapter(rt.DB.Pool.Pool)`
- Remove the `if modelLister != nil` guard — use `if rt.DB.Pool != nil` (already checked at outer scope)
- The `modelLister` variable is still created and used by the chat handler — do NOT delete it

**Definition of Done:**

- [ ] `main.go` passes pool to `NewCatalogAdapter`
- [ ] `go build ./cmd/server/...` succeeds
- [ ] `go vet ./...` clean
- [ ] `go test ./pkg/aigateway/... ./internal/platform/aigateway/... ./internal/openaicompat/... -v -count=1` — all pass
- [ ] No import cycle introduced

**Verify:**

- `go build ./cmd/server/...`
- `go test ./pkg/aigateway/... ./internal/platform/aigateway/... ./internal/openaicompat/... -count=1`
- `go vet ./...`

---

## Design Decisions

- **Pool-based CatalogAdapter over ModelLister wrapper:** The catalog adapter needs richer queries (capabilities, per-model lookup) that the `chat.ModelLister` interface doesn't support. Taking `*pgxpool.Pool` directly is simpler than expanding an interface owned by another package. The chat handler's `ModelLister` usage is unaffected.
- **List stays thin, detail gets rich:** `GET /models` keeps standard OpenAI format (id, object, created, owned_by). Capability metadata appears only in `GET /models/{id}`. This preserves SDK compatibility for list responses while giving clients a detail endpoint for richer data.
- **DB-backed facts only, no heuristics:** Capabilities come from `supports_tools` and `max_context_tokens` columns. No provider-type inference. If a column is NULL, the field is 0/false. When richer capability data is needed, add explicit DB columns.
- **Alias resolver is standalone, not wired:** The resolver demonstrates the namespacing strategy's resolution rules and is fully tested, but doesn't participate in request routing. Wiring requires changes to the router's model parsing, which belongs in a separate phase.
- **No pricing in API:** Cost-per-token data stays internal for budget enforcement. Exposing pricing requires product decisions about visibility, formatting, and update semantics.
- **Chi wildcard for slash-containing model IDs:** `GET /models/*` captures the full path including internal slashes (e.g., `gemini/models/gemini-2.5-flash`). This is simpler and more robust than URL-encoding model IDs.

## Forward Trace Summary

| ID | Requirement | Status After This Phase | Destination |
|----|-------------|------------------------|-------------|
| AGW-R8 | Build richer model catalog with aliases, offerings, capability metadata | **Partially implemented** — catalog domain types defined, alias resolver built (standalone), enriched `/models/{id}` endpoint with capabilities. Alias resolution not wired to router. No new DB tables. | Next: wire alias resolution into router pre-processing; add `model_families`/`model_aliases` DB tables; add `supports_vision`/`supports_reasoning` columns |
| AGW-R10 | Health-aware, fallback-aware, deployment-aware routing — catalog support | **Partially implemented** — catalog exposes deployment-aware model data via `ModelDetail`. Routing integration deferred. | Phase 7 (operational hardening) |
| AGW-R13 | Phased plans do not silently drop details | Satisfied — this forward trace documents all deferred scope | Cross-phase |
| AGW-R7 | Keep any-llm-go as execution substrate | Preserved — no changes to execution path | Cross-phase |
| AGW-R12 | Package boundaries optimized for AI-assisted development | Preserved — new `pkg/aigateway/catalog/` follows established patterns, narrow package responsibility | Cross-phase |

## Deferred Ideas

- **Model families DB table** — when alias resolution is wired, `model_families` and `model_aliases` tables provide persistent, admin-managed catalog data instead of code-level configuration
- **`supports_vision`, `supports_reasoning` columns** — add to `provider_models` when the admin UI supports setting them
- **Alias resolution in router** — catalog `Resolver` becomes a pre-processing step before `core.SplitModelID` in the router, allowing bare model names like `gpt-4o`
- **Pricing in API** — expose cost-per-token in `ModelDetailResponse` when product decisions are made about visibility and formatting
- **Catalog-based deployment listing** — catalog service wraps `DeploymentSource` to provide model-aware deployment views, enabling "which providers serve this model?" queries
