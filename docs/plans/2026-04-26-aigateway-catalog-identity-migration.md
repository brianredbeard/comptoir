# AI Gateway Catalog Identity Migration (Phase C — R8)

Created: 2026-04-26
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

## Summary

**Goal:** Make catalog identity real in the runtime request path. Replace raw `provider/model` string conventions with typed offering/family/alias semantics across resolution, routing, usage accounting, and API responses. Introduce persistent storage for model families and aliases. Wire the existing `catalog.Resolver` into the runtime `Execute` pipeline so that every request resolves to a concrete offering before budget, routing, and accounting decisions.

**Architecture:** The existing `pkg/aigateway/catalog` package (Phase 5 — VERIFIED) provides `LogicalModel`, `Offering`, `Alias` domain types and a standalone `Resolver`. This phase promotes the resolver from standalone to request-path, adds DB-backed persistence for families/aliases/offerings, introduces a `ResolvedModel` type in `pkg/aigateway/core`, and migrates `RouteRequest`, `UsageEvent`, router, and usage adapter to consume resolved identities instead of raw strings.

**Tech Stack:** Go, PostgreSQL, existing gateway runtime/router/catalog/policy packages.

**Requirement coverage:** AGW-R8 (full — catalog identity becomes the source of truth for all gateway resolution). AGW-R12 (partial — package boundaries tightened as catalog becomes a real dependency).

**Depends on:** Phase 7A authorization closure (Phase A/B from the closure plan). The `catalog.Resolver` was built in Phase 5 (`2026-04-26-aigateway-model-catalog.md`, VERIFIED). This phase assumes those types and the `CatalogAdapter` with `GetModel` support exist.

## Scope

### In Scope

- DB migration: `model_families` table, `model_aliases` table, `provider_models` gains `model_family_id` FK
- `ResolvedModel` type in `pkg/aigateway/core/types.go`
- DB-backed `catalog.Resolver` replacing in-memory map (adapter feeds resolver from DB)
- Wire resolver into `runtime.Execute` pipeline — resolve before routing
- `core.RouteRequest` gains resolved identity fields, router consumes them
- `core.UsageEvent` stores `provider_offering_id` and `model_family_id`
- `UsageAdapter` writes offering/family IDs (dual-write during migration)
- `DeploymentSource.ListCandidates` values sourced from resolved offering
- `/openai/v1/models` and `/openai/v1/models/{id}` reflect offering/family catalog
- Alias ambiguity rejection and workspace-scoped alias shadowing
- Remove legacy `SplitModelID` usage from routing/accounting hot path

### Out of Scope

- SpiceDB/ReBAC schema changes (Phase A/B)
- Health-aware routing, cooldown, retries (Phase D — R10)
- Routing metadata and observability headers (Phase E — R11)
- Provider-type heuristics or capability inference
- Frontend admin UI for managing aliases/families (separate plan)
- Full `provider_models` table rename to `provider_offerings` (DDL rename is high-risk; semantics evolve via new columns + code naming)
- `internal/platform/llm/registry.go` SplitModelID usage (legacy chat path — not on gateway request path)
- `internal/usage/store.go` SplitModelID usage (legacy pricing path — separate implementation with error return)

## Approach

**Chosen:** Standalone resolver loaded at startup, O(1) per request

**How it works:** The `CatalogAdapter` pre-loads alias/offering/family mappings from DB into the in-memory `Resolver` at startup (and on periodic refresh). Every request resolves through the in-memory maps — no DB query on the hot path. The runtime gets a `ModelResolver` interface injected via `WithResolver()`. When the resolver is nil (tests, legacy wiring), the pipeline falls through to `SplitModelID` for backward compat.

**Why:** O(1) resolution per request with no hot-path DB dependency, at the cost of eventual consistency on admin catalog changes (seconds, not real-time).

**Alternatives considered:**
- **DB-query-per-request:** Each `Resolve()` hits the DB directly. Rejected: adds latency to every request, couples resolution to DB availability, harder to unit test.
- **Inline resolution in Runtime:** Resolution logic lives directly in `Runtime.Execute()`. Rejected: violates package boundaries (runtime would need catalog domain knowledge), not reusable outside the pipeline, harder to unit test the resolution logic.

## Design Decisions

### D1: `ResolvedModel` as the gateway's canonical request identity

After alias resolution, the request carries a `ResolvedModel` with typed fields — not a raw string. Every downstream consumer (router, policy, usage, accounting) reads from this struct. The raw client input is preserved for protocol compatibility and audit logging but never used for routing or billing decisions.

### D2: Dual-write migration for usage rows

During migration, `UsageEvent` writes both legacy string fields (`ProviderName`, `ModelID`) and new ID fields (`ProviderOfferingID`, `ModelFamilyID`). This allows dashboards and reports to continue working against string fields while new queries transition to ID-based joins. A future cleanup phase removes the legacy fields.

### D3: Resolver stays in `pkg/aigateway/catalog`, adapter feeds it from DB

The `Resolver` struct from Phase 5 uses in-memory maps. Rather than replacing it with a DB-query-per-request resolver, the `CatalogAdapter` pre-loads alias/offering/family mappings into the `Resolver` at startup (and on refresh). This keeps resolution O(1) per request and testable without DB. **Workspace-scoped aliases** are pre-loaded separately from global aliases; when resolving with a workspace ID, the resolver checks workspace-scoped aliases first (shadowing globals). **Thread safety:** Refresh builds a new `Resolver` instance and swaps it atomically — concurrent readers see either the old or new resolver, never a partially-built one.

### D4: Ambiguity is an explicit error, not silent fallback

When an alias maps to multiple offerings, the gateway returns HTTP 422 with error code `MODEL_ALIAS_AMBIGUOUS` and a candidates list. Workspaces can resolve ambiguity by creating a workspace-scoped alias with the same name pointing to their preferred offering (workspace alias shadows global alias). No silent selection of the first match.

### D5: `provider_models` table keeps its name, gains `family_id` FK

Renaming the table to `provider_offerings` in DDL is high-risk (FK references, existing queries, migration rollback complexity). Instead, add `model_family_id` FK column to `provider_models` and treat the table as the offerings store in code. Go types and adapter code use "offering" naming. The table rename can be a later mechanical DDL migration with zero logic changes.

### D6: Passthrough resolution preserved for unregistered models

If an alias/model string has no match in the catalog, the resolver falls through to passthrough mode (current behavior). This preserves backward compatibility for providers with models not yet registered in the catalog. Passthrough requests get `nil` family/offering IDs in `ResolvedModel`, and usage rows record legacy string fields only.

## Context for Implementer

> Written for an implementer who has never seen the codebase.

### Key files

| File | Purpose |
|------|---------|
| `pkg/aigateway/core/types.go` | Domain types: `RouteRequest`, `UsageEvent`, `SplitModelID`. `ResolvedModel` goes here. |
| `pkg/aigateway/catalog/resolver.go` | Alias resolver: `Resolver.Resolve(input) ResolvedAlias`. Currently returns composite string, not typed identity. |
| `pkg/aigateway/catalog/types.go` | Catalog domain types: `LogicalModel`, `Offering`, `Alias` — all string IDs |
| `pkg/aigateway/router/router.go` | `Router.Route()`: calls `SplitModelID(req.Model)` → `ListCandidates(provider, modelID)` |
| `pkg/aigateway/runtime/runtime.go` | `Execute` and `ExecuteStream`: orchestrate policy→budget→route→execute→record |
| `pkg/aigateway/runtime/interfaces.go` | Runtime interfaces: `Router`, `BudgetChecker`, `UsageRecorder`, `Catalog`. `ModelResolver` goes here. |
| `internal/platform/aigateway/catalog.go` | `CatalogAdapter` — pool-based. Has `ListModels`, `GetModel`. Family/alias/offering queries go here. |
| `internal/platform/aigateway/usage.go` | `UsageAdapter` — wraps `usage.Store`. Dual-write goes here. |
| `internal/usage/store.go` | `usage.Store` — actual SQL INSERT for `token_usage`. `RecordWithActor` needs new columns. |
| `internal/openaicompat/handler.go` | OpenAI-compatible HTTP handlers for chat, models endpoints |
| `cmd/server/main.go` | Wiring: adapters → router → runtime → handler. Resolver wiring goes in the `gwRuntime.New()` block. |

### Patterns to follow

- **Functional options:** `runtime.New(WithRouter(r), WithBudgetChecker(b))` — see `runtime.go:24-58`
- **Adapter pattern:** Platform adapters wrap stores and implement runtime interfaces. See `UsageAdapter` in `usage.go`
- **Interface injection:** Runtime depends on interfaces, not concrete types. Resolver should follow this pattern with a `ModelResolver` interface
- **Error wrapping:** `fmt.Errorf("context: %w", err)` with sentinel errors in `core/types.go`
- **Table-driven tests:** All test files use `t.Run()` subtests — follow this pattern

### Conventions

- **IDs:** DB uses `uuid.UUID`. Catalog types use `string` internally. Adapter marshals UUID↔string at the boundary
- **Composite model IDs:** `"provider/model"` format (e.g., `"openai/gpt-4o"`). `SplitModelID` parses on first `/`
- **Package boundaries:** `pkg/` never imports `internal/`. `router` depends on `core` only, not `catalog`. `runtime` calls resolver via interface. Communication between packages is through `core` types on `RouteRequest`.

### Domain context

The gateway handles AI completion requests through an ordered pipeline: **preflight policy → validate pricing → check budget → route → post-route policy → execute → record usage**. Model identity currently enters as a raw `"provider/model"` string on `params.Model`. The router calls `SplitModelID` to extract provider and model, then queries `DeploymentSource.ListCandidates`. Usage recording stores the string fields directly.

This phase inserts a **resolve** step between preflight policy and budget check. After resolution, every downstream consumer reads typed fields from `ResolvedModel` instead of parsing strings.

### Gotchas

- **Gemini model IDs contain internal slashes:** `"models/gemini-2.5-flash"`. `SplitModelID` splits on first `/` only — `UpstreamModelID` preserves internal slashes
- **Two Execute methods:** Both `Execute` (L73) and `ExecuteStream` (L180) have the full pipeline. Both need resolver wiring
- **Usage recording in stream goroutine:** `ExecuteStream` records usage asynchronously after the stream completes (see `runtime.go:308-322`). The `UsageEvent` must carry resolved IDs into that goroutine
- **`provider_models.id` is the offering ID:** The existing table serves as the offerings store. No rename needed
- **`token_usage` table, not `usage_events`:** The usage columns go on `token_usage` (migration 000018)
- **Migration numbering:** Latest migration is `000046`. Next is `000047`.

## DB Migration Details

### Migration 000047: Catalog Identity Tables

**File:** `internal/platform/db/migrations/000047_catalog_identity.up.sql`

```sql
-- Model families: canonical grouping identity (e.g., "GPT-4o" across providers)
CREATE TABLE model_families (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name        TEXT NOT NULL UNIQUE,       -- e.g., "gpt-4o", "claude-sonnet-4"
    vendor      TEXT NOT NULL,              -- e.g., "openai", "anthropic"
    display_name TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_model_families_vendor ON model_families (vendor);

-- Model aliases: user-facing names that resolve to offerings or families
CREATE TABLE model_aliases (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name            TEXT NOT NULL,                  -- e.g., "gpt-4o", "fast-model"
    offering_id     UUID REFERENCES provider_models(id) ON DELETE CASCADE,
    family_id       UUID REFERENCES model_families(id) ON DELETE CASCADE,
    workspace_id    UUID,                           -- NULL = global alias
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_alias_target CHECK (
        (offering_id IS NOT NULL AND family_id IS NULL) OR
        (offering_id IS NULL AND family_id IS NOT NULL)
    )
);

-- Unique constraint for workspace-scoped aliases
CREATE UNIQUE INDEX uq_alias_workspace_scoped ON model_aliases (name, workspace_id)
    WHERE workspace_id IS NOT NULL;

-- Unique constraint for global aliases (workspace_id IS NULL)
-- PostgreSQL allows multiple NULLs in a regular unique constraint, so we use a partial index
CREATE UNIQUE INDEX uq_alias_global ON model_aliases (name)
    WHERE workspace_id IS NULL;

CREATE INDEX idx_model_aliases_name ON model_aliases (name);
CREATE INDEX idx_model_aliases_workspace ON model_aliases (workspace_id) WHERE workspace_id IS NOT NULL;

-- Add family_id FK to provider_models (offering-level metadata)
ALTER TABLE provider_models
    ADD COLUMN model_family_id UUID REFERENCES model_families(id) ON DELETE SET NULL;

CREATE INDEX idx_provider_models_family ON provider_models (model_family_id) WHERE model_family_id IS NOT NULL;

-- Add offering/family ID columns to token_usage for dual-write
-- NOTE: provider_offering_id = provider_models.id (the specific model offering)
-- This is DISTINCT from existing provider_id = model_providers.id (the provider org)
ALTER TABLE token_usage
    ADD COLUMN provider_offering_id UUID REFERENCES provider_models(id) ON DELETE SET NULL,
    ADD COLUMN model_family_id      UUID REFERENCES model_families(id) ON DELETE SET NULL;

-- Indexes for ID-based analytics queries (partial — only non-null values)
CREATE INDEX idx_token_usage_offering ON token_usage (provider_offering_id) WHERE provider_offering_id IS NOT NULL;
CREATE INDEX idx_token_usage_family ON token_usage (model_family_id) WHERE model_family_id IS NOT NULL;
```

**Down migration:** `internal/platform/db/migrations/000047_catalog_identity.down.sql`

```sql
DROP INDEX IF EXISTS idx_token_usage_family;
DROP INDEX IF EXISTS idx_token_usage_offering;
ALTER TABLE token_usage DROP COLUMN IF EXISTS model_family_id;
ALTER TABLE token_usage DROP COLUMN IF EXISTS provider_offering_id;
ALTER TABLE provider_models DROP COLUMN IF EXISTS model_family_id;
DROP TABLE IF EXISTS model_aliases;
DROP TABLE IF EXISTS model_families;
```

## Feature Inventory

Every modified function/type is mapped to a task. No unmapped rows.

| File | Function/Type | Current | Change | Task |
|------|-------------|---------|--------|------|
| `pkg/aigateway/core/types.go` | (new) `ResolvedModel` | — | Create struct | 2 |
| `pkg/aigateway/core/types.go` | (new) `ErrAliasAmbiguous` | — | Create sentinel | 2 |
| `pkg/aigateway/core/types.go` | `RouteRequest` | `{Principal, WorkspaceID, Model, Gateway}` | Add `Resolved *ResolvedModel` + helpers | 3 |
| `pkg/aigateway/core/types.go` | `UsageEvent` | `{..., ProviderName, ModelID, ...}` | Add `ProviderOfferingID`, `ModelFamilyID` | 4 |
| `pkg/aigateway/core/types.go` | `SplitModelID` | Used in router hot path | Deprecate from hot path (keep func) | 14 |
| `pkg/aigateway/catalog/resolver.go` | `Resolver.Resolve` | `(input) ResolvedAlias` | → `(ctx, input, wsID) (*core.ResolvedModel, error)` | 7 |
| `pkg/aigateway/catalog/resolver.go` | `ResolvedAlias` struct | `{CompositeID, Resolved, OfferingID}` | Superseded by `core.ResolvedModel` | 7 |
| `pkg/aigateway/catalog/resolver.go` | `NewResolver` | `(aliases, offerings) *Resolver` | Add `LoadFromCatalog` method | 6 |
| `pkg/aigateway/router/router.go` | `Router.Route` | `SplitModelID(req.Model)` → `ListCandidates` | Read from `req.Resolved` | 9 |
| `pkg/aigateway/router/router.go` | `DeploymentSource.ListCandidates` | `(ctx, providerName, modelID string)` | Values sourced from ResolvedModel | 9 |
| `pkg/aigateway/runtime/runtime.go` | `Runtime.Execute` | policy→budget→route→execute→record | Add resolve step after policy | 8 |
| `pkg/aigateway/runtime/runtime.go` | `Runtime.ExecuteStream` | Same pipeline | Same changes | 8 |
| `pkg/aigateway/runtime/interfaces.go` | (new) `ModelResolver` interface | — | Create | 8 |
| `internal/platform/aigateway/catalog.go` | `CatalogAdapter` | `ListModels`, `GetModel` | Add family/alias/offering queries | 5 |
| `internal/platform/aigateway/catalog.go` | (new) `BuildResolver` | — | Create | 6 |
| `internal/platform/aigateway/catalog.go` | `CatalogAdapter.GetModel` | String-based lookup | Alias-aware lookup | 12 |
| `internal/platform/aigateway/usage.go` | `UsageAdapter.Record` | String fields only | Dual-write offering/family IDs | 10 |
| `internal/usage/store.go` | `RecordWithActor` | INSERT 15 columns to `token_usage` | Add `provider_offering_id`, `model_family_id` to INSERT + params | 10 |
| `internal/openaicompat/handler.go` | `HandleGetModel` | Direct model lookup | Alias resolution before lookup (includes SplitModelID removal) | 12 |
| `cmd/server/main.go` | Gateway wiring block | No resolver | Wire resolver → runtime | 11 |

## Assumptions

- Phase A/B (authorization closure) is complete — supported by ReBAC policy pipeline in `pkg/aigateway/policy/` and SpiceDB stages in `internal/platform/aigateway/`. Tasks 3, 8, 9 depend on this.
- `catalog.Resolver` and domain types from Phase 5 exist — supported by `pkg/aigateway/catalog/resolver.go` and `types.go`. Tasks 6, 7 depend on this.
- `CatalogAdapter` has `GetModel` support — supported by `internal/platform/aigateway/catalog.go`. Tasks 5, 12 depend on this.
- `provider_models.id` (UUID) serves as offering ID — supported by migration 000013. Tasks 1, 5, 10 depend on this.
- `token_usage` table exists with string-based `model_id` and `provider_id` — supported by migration 000018. Task 1 depends on this.
- Family/alias tables will be small enough for full in-memory load at startup — assumed for O(1) resolution. Tasks 6, 11 depend on this.
- Workspace count is manageable for pre-loading workspace-scoped aliases. If this assumption breaks at scale, Task 7/13 could use lazy-loading or caching strategies. Tasks 7, 13 depend on this.
- Policy stages (ModelUseStage, DeploymentUseStage) do not need offering/family IDs — they use `DeploymentID` from `RouteDecision` which already maps to `provider_models.id`. Task 8 depends on this.

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Migration touches live `provider_models` table | Low | Medium | Column addition only (nullable FK), no data migration. Down migration drops column cleanly. |
| Resolver cache staleness after admin changes | Medium | Low | Task 11 refresh mechanism rebuilds resolver periodically. Acceptable latency: seconds. |
| Dual-write increases usage write cost | Low | Low | Two additional nullable UUID columns per row. Marginal. Cleanup phase removes legacy fields later. |
| Backward compat for `provider/model` strings | Medium | High | Passthrough resolution (D6) preserves current behavior. TS-004 integration test verifies. |
| Blast radius across runtime/router/usage | Medium | Medium | Each task is independently testable. Changes are additive (new fields), not destructive. Nil resolver → full backward compat. |
| Resolver nil in test/legacy wiring | Low | Medium | Every consumer checks `req.Resolved != nil` before using resolved fields, falls back to `SplitModelID`. |
| FK on high-write `token_usage` table | Low | Medium | Nullable FK — INSERT validates against `provider_models` only when non-null. Passthrough writes NULL (no FK check). If locking is observed, convert to NOT VALID constraint. |
| Rollback after dual-write rows exist | Low | Low | Down migration drops new columns — offering/family IDs lost for those rows. Acceptable: legacy string fields remain intact and can be re-resolved from catalog. |

## Goal Verification

### Goal

Every gateway request resolves to a typed catalog identity (`ResolvedModel`) before any routing, budget, or accounting decision. Legacy string-based paths remain functional for unregistered models.

### Truths

1. A request specifying `gpt-4o`, `openai/gpt-4o`, or a custom alias resolves to a concrete offering before any budget, routing, or accounting decision. (TS-001, TS-002)
2. Usage rows for resolved requests contain non-null `provider_offering_id` and `model_family_id`. (TS-005)
3. Usage rows for passthrough requests contain null offering/family IDs and populated legacy string fields. (TS-004)
4. `/openai/v1/models` response is unchanged (backward compatible). (TS-006)
5. `/openai/v1/models/{id}` accepts aliases and resolves them. (TS-006)
6. Ambiguous alias (multiple offerings) returns HTTP 422 with `MODEL_ALIAS_AMBIGUOUS` and candidates list. (TS-003a, TS-003b)
7. Workspace-scoped aliases shadow global aliases within that workspace. (TS-002)
8. Router never calls `SplitModelID` directly — all identity from `ResolvedModel`. (Task 14 DoD)
9. Dual-write active: both legacy string fields and new ID fields populated. (TS-005)
10. Down migration cleanly removes new tables/columns without data loss. (Task 1 DoD)

### Artifacts

| Truth | Supporting Files |
|-------|-----------------|
| 1 | `pkg/aigateway/runtime/runtime.go` (resolve step), `pkg/aigateway/catalog/resolver.go` |
| 2-3 | `internal/platform/aigateway/usage.go` (dual-write), `pkg/aigateway/core/types.go` (UsageEvent) |
| 4-5 | `internal/openaicompat/handler.go` (models endpoints) |
| 6 | `pkg/aigateway/catalog/resolver.go` (ambiguity), `pkg/aigateway/core/types.go` (ErrAliasAmbiguous) |
| 7 | `pkg/aigateway/catalog/resolver.go` (workspace-scoped resolution) |
| 8 | `pkg/aigateway/router/router.go` (no SplitModelID) |
| 9 | `internal/platform/aigateway/usage.go` (dual-write) |
| 10 | `internal/platform/db/migrations/000047_catalog_identity.down.sql` |

## E2E Test Scenarios

> API-level integration tests. Verified via `go test` with test DB and HTTP test server.

### TS-001: Direct alias→offering resolution
**Priority:** Critical
**Preconditions:** DB seeded with family "gpt-4o", offering "openai/gpt-4o", alias "gpt-4o"→offering
**Mapped Tasks:** Task 7, Task 8, Task 9

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | POST `/openai/v1/chat/completions` with `"model": "gpt-4o"` | Request resolves to offering "openai/gpt-4o" |
| 2 | Inspect `RouteRequest.Resolved` at router | `OfferingID` non-nil, `IsPassthrough` false |
| 3 | Query `token_usage` for the request | `provider_offering_id` and `model_family_id` non-null |

### TS-002: Workspace alias shadowing resolves ambiguity
**Priority:** High
**Preconditions:** Global alias "gpt-4o"→family with 2 offerings. Workspace-scoped alias "gpt-4o"→azure offering.
**Mapped Tasks:** Task 6, Task 7, Task 13

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | POST `/openai/v1/chat/completions` with `"model": "gpt-4o"` within workspace | Resolves to azure-openai offering (workspace alias shadows global) |
| 2 | Inspect `ResolvedModel.OfferingID` | Matches azure-openai offering UUID |
| 3 | Same request without workspace context | HTTP 422 (global alias is ambiguous) |

### TS-003a: Ambiguity rejection (with workspace, no default)
**Priority:** High
**Preconditions:** Family "gpt-4o" with 2 offerings, request includes workspace_id, no workspace alias shadows global
**Mapped Tasks:** Task 7, Task 13

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | POST `/openai/v1/chat/completions` with `"model": "gpt-4o"` within workspace | HTTP 422 |
| 2 | Inspect response body | `error.code` = `MODEL_ALIAS_AMBIGUOUS`, candidates list present |

### TS-003b: Ambiguity rejection (no workspace context)
**Priority:** High
**Preconditions:** Family "gpt-4o" with 2 offerings, request has no workspace_id
**Mapped Tasks:** Task 7, Task 13

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | POST `/openai/v1/chat/completions` with `"model": "gpt-4o"`, no workspace | HTTP 422 |
| 2 | Inspect response body | `error.code` = `MODEL_ALIAS_AMBIGUOUS`, candidates list present |

### TS-004: Passthrough backward compatibility
**Priority:** Critical
**Preconditions:** No alias or offering for "customProvider/customModel" in catalog
**Mapped Tasks:** Task 7, Task 8, Task 9, Task 10

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | POST `/openai/v1/chat/completions` with `"model": "customProvider/customModel"` | Routes via SplitModelID fallback |
| 2 | Inspect `ResolvedModel.IsPassthrough` | `true` |
| 3 | Query `token_usage` for the request | `provider_offering_id` and `model_family_id` NULL; legacy strings populated |

### TS-005: Dual-write verification
**Priority:** Medium
**Preconditions:** Resolved request completed successfully (via TS-001)
**Mapped Tasks:** Task 10

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | Query `token_usage` for resolved request | Both UUID fields (`provider_offering_id`, `model_family_id`) AND legacy string fields (`model_id`, `provider_id`) populated |

### TS-006: Models API alias resolution
**Priority:** Medium
**Preconditions:** Alias "gpt-4o" registered, pointing to offering
**Mapped Tasks:** Task 12

| Step | Action | Expected Result |
|------|--------|-----------------|
| 1 | GET `/openai/v1/models` | Response unchanged from current behavior (backward compat) |
| 2 | GET `/openai/v1/models/gpt-4o` | Resolves alias, returns offering detail |

## Progress Tracking

- [x] Task 1: DB migration — catalog identity tables
- [x] Task 2: `ResolvedModel` core type
- [x] Task 3: Evolve `RouteRequest` to carry resolved identity
- [x] Task 4: Evolve `UsageEvent` to carry offering/family IDs
- [x] Task 5: DB-backed catalog store — families and aliases
- [x] Task 6: Wire resolver to load from DB via adapter
- [x] Task 7: Extend resolver to return `ResolvedModel`
- [x] Task 8: Wire resolver into runtime Execute pipeline
- [x] Task 9: Router consumes resolved identity
- [x] Task 10: Usage adapter writes offering/family IDs
- [x] Task 11: Platform adapter wiring
- [x] Task 12: API surface — models endpoints reflect catalog
- [x] Task 13: Ambiguity handling and workspace alias shadowing
- [x] Task 14: Remove `SplitModelID` from hot path
- [x] Task 15: Legacy pricing heuristic cleanup

**Total Tasks:** 15 | **Completed:** 15 | **Remaining:** 0

## Implementation Tasks

### Task 1: DB migration — catalog identity tables

**Objective:** Create `model_families` and `model_aliases` tables, add `model_family_id` FK to `provider_models`, add offering/family ID columns to `token_usage`.
**Dependencies:** None
**Mapped Scenarios:** None (infrastructure)

**Files:**

- Create: `internal/platform/db/migrations/000047_catalog_identity.up.sql`
- Create: `internal/platform/db/migrations/000047_catalog_identity.down.sql`

**Key Decisions / Notes:**

- Full DDL in "DB Migration Details" section above — reference that for exact SQL
- `model_families`: canonical grouping identity (e.g., "GPT-4o" across providers)
- `model_aliases`: mutual exclusion CHECK constraint — alias points to offering XOR family
- `provider_models.model_family_id`: nullable FK, no data migration needed
- `token_usage` gains `provider_offering_id` and `model_family_id`, both nullable for dual-write
- Uses `gen_random_uuid()` (not `uuid_generate_v4()`) — matches newer migration style
- Aliases must target exactly one of offering or family. Abstract/unresolved aliases are not supported — CHECK constraint enforces this.

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Migration applies cleanly on fresh DB
- [ ] Down migration drops all new tables/columns without affecting existing data
- [ ] `model_aliases` CHECK constraint rejects rows with both `offering_id` and `family_id` set
- [ ] `model_aliases` UNIQUE constraint prevents duplicate `(name, workspace_id)` pairs

**Verify:**

- Apply: `migrate -path internal/platform/db/migrations -database "$DB_URL" up`
- Rollback: `migrate -path internal/platform/db/migrations -database "$DB_URL" down 1`

---

### Task 2: `ResolvedModel` core type

**Objective:** Define the `ResolvedModel` struct and `ErrAliasAmbiguous` sentinel error in core types.
**Dependencies:** None
**Mapped Scenarios:** TS-001, TS-004

**Files:**

- Modify: `pkg/aigateway/core/types.go`
- Modify: `pkg/aigateway/core/types_test.go`

**Key Decisions / Notes:**

- Struct:
  ```go
  type ResolvedModel struct {
      RawInput          string     // original client model string
      OfferingID        *uuid.UUID // provider_models.id (nil for passthrough)
      FamilyID          *uuid.UUID // model_families.id (nil for passthrough)
      ProviderName      string     // resolved provider name
      UpstreamModelID   string     // resolved upstream model ID
      CompatibilityAlias string   // alias for protocol-compatible responses
      IsPassthrough     bool       // true when no catalog match found
  }
  ```
- `ErrAliasAmbiguous = errors.New("model alias is ambiguous")` — follows existing sentinel pattern (see `ErrBudgetExceeded`, `ErrNotConfigured`)
- Follows type patterns at `types.go:72` (UsageEvent) and `types.go:106` (RouteRequest)

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] `ResolvedModel` struct compiles with all fields
- [ ] `ErrAliasAmbiguous` sentinel defined
- [ ] Unit test: struct construction for resolved case (non-nil UUIDs, `IsPassthrough: false`)
- [ ] Unit test: struct construction for passthrough case (nil UUIDs, `IsPassthrough: true`)

**Verify:**

- `go test ./pkg/aigateway/core/... -v -run TestResolvedModel`

---

### Task 3: Evolve `RouteRequest` to carry resolved identity

**Objective:** Add `Resolved *ResolvedModel` field to `RouteRequest` with helper methods that prefer resolved fields over raw string parsing.
**Dependencies:** Task 2
**Mapped Scenarios:** TS-001

**Files:**

- Modify: `pkg/aigateway/core/types.go`
- Modify: `pkg/aigateway/core/types_test.go`

**Key Decisions / Notes:**

- Keep existing `Model string` field (deprecated, used during migration)
- Add helpers: `RouteRequest.ProviderName()` and `RouteRequest.ModelID()` — if `Resolved != nil && !IsPassthrough`, return resolved fields; else fall back to `SplitModelID(Model)`
- Pattern: see existing `RouteRequest` at `types.go:106`

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] `RouteRequest.Resolved` field exists
- [ ] `ProviderName()` returns resolved provider when available, falls back to `SplitModelID`
- [ ] `ModelID()` returns resolved upstream model ID when available, falls back to `SplitModelID`
- [ ] Existing `RouteRequest` tests still pass unmodified

**Verify:**

- `go test ./pkg/aigateway/core/... -v -run TestRouteRequest`

---

### Task 4: Evolve `UsageEvent` to carry offering/family IDs

**Objective:** Add `ProviderOfferingID` and `ModelFamilyID` UUID pointer fields to `UsageEvent`.
**Dependencies:** None
**Mapped Scenarios:** TS-005

**Files:**

- Modify: `pkg/aigateway/core/types.go`
- Modify: `pkg/aigateway/core/types_test.go`

**Key Decisions / Notes:**

- Both fields are `*uuid.UUID` (nil for passthrough requests)
- Existing `ProviderName` and `ModelID` string fields remain (dual-write per D2)
- Follow existing field style in `UsageEvent` at `types.go:72`

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] `UsageEvent` compiles with both new UUID fields and legacy strings
- [ ] Unit test: struct with both ID and string fields populated simultaneously
- [ ] Existing `UsageEvent` tests still pass unmodified

**Verify:**

- `go test ./pkg/aigateway/core/... -v -run TestUsageEvent`

---

### Task 5: DB-backed catalog store — families and aliases

**Objective:** Extend `CatalogAdapter` with queries for families, aliases, and offerings with family joins.
**Dependencies:** Task 1
**Mapped Scenarios:** None (infrastructure for Task 6)

**Files:**

- Modify: `internal/platform/aigateway/catalog.go`
- Modify or create: `internal/platform/aigateway/catalog_test.go`

**Key Decisions / Notes:**

- Add `ListFamilies(ctx) ([]catalog.LogicalModel, error)` — query `model_families`
- Add `ListAliases(ctx) ([]catalog.Alias, error)` — query `model_aliases` (includes workspace_id for shadowing)
- Add `ListOfferings(ctx) ([]catalog.Offering, error)` — query `provider_models` with `model_family_id` join
- Adapter marshals DB `uuid.UUID` → catalog `string` IDs at boundary (existing pattern in `ListModels`)
- Follow existing `CatalogAdapter.ListModels` query pattern at `catalog.go:35`

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Each new method queries the correct table with proper joins
- [ ] Tests with pgxmock verify SQL patterns and result mapping
- [ ] `ListOfferings` result includes `model_family_id` mapping

**Verify:**

- `go test ./internal/platform/aigateway/... -v -run TestCatalogAdapter`

---

### Task 6: Wire resolver to load from DB via adapter

**Objective:** Add `LoadFromCatalog` method to Resolver and `BuildResolver` to CatalogAdapter so the resolver can be populated from DB data at startup.
**Dependencies:** Task 5
**Mapped Scenarios:** TS-001, TS-002

**Files:**

- Modify: `pkg/aigateway/catalog/resolver.go`
- Modify: `pkg/aigateway/catalog/resolver_test.go`
- Modify: `internal/platform/aigateway/catalog.go`

**Key Decisions / Notes:**

- `Resolver.LoadFromCatalog(families []LogicalModel, offerings []Offering, aliases []Alias)` — populates maps from adapter data
- `CatalogAdapter.BuildResolver(ctx) (*catalog.Resolver, error)` — calls List methods, constructs resolver
- Resolver struct gains `familiesByID map[string]LogicalModel` for family lookups
- Per D3: resolver stays in-memory, adapter feeds it from DB

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] `LoadFromCatalog` correctly populates internal maps from typed slices
- [ ] `BuildResolver` calls adapter list methods and returns configured resolver
- [ ] Unit tests: alias→offering, alias→family, family with multiple offerings

**Verify:**

- `go test ./pkg/aigateway/catalog/... -v -run TestResolver`
- `go test ./internal/platform/aigateway/... -v -run TestBuildResolver`

---

### Task 7: Extend resolver to return `ResolvedModel`

**Objective:** Change `Resolve` signature to return `*core.ResolvedModel` with full typed identity.
**Dependencies:** Task 2, Task 6
**Mapped Scenarios:** TS-001, TS-002, TS-003, TS-004

**Files:**

- Modify: `pkg/aigateway/catalog/resolver.go`
- Modify: `pkg/aigateway/catalog/resolver_test.go`

**Key Decisions / Notes:**

- Old: `Resolve(input string) ResolvedAlias`
- New: `Resolve(ctx context.Context, input string, workspaceID *uuid.UUID) (*core.ResolvedModel, error)`
- `workspaceID` needed for workspace alias shadowing (workspace-scoped aliases checked first)
- Returns `core.ErrAliasAmbiguous` when family has multiple offerings (workspace can resolve by creating workspace alias)
- Passthrough: `IsPassthrough: true`, provider/model from `SplitModelID`, nil UUIDs
- `ResolvedAlias` struct can remain but is no longer the return type of `Resolve`
- All existing resolver tests must be updated to new signature

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] `Resolve` returns `*core.ResolvedModel` with all fields populated correctly
- [ ] Passthrough returns `IsPassthrough: true` with nil offering/family IDs
- [ ] Ambiguous alias (multiple offerings, no default) returns `core.ErrAliasAmbiguous`
- [ ] All existing resolver tests updated to new signature and passing
- [ ] `go vet ./pkg/aigateway/...` passes (no import cycles between catalog→core)

**Verify:**

- `go test ./pkg/aigateway/catalog/... -v`
- `go vet ./pkg/aigateway/...`

---

### Task 8: Wire resolver into runtime Execute pipeline

**Objective:** Add `ModelResolver` interface, `WithResolver` option, and resolve step to both `Execute` and `ExecuteStream`.
**Dependencies:** Task 3, Task 7
**Mapped Scenarios:** TS-001, TS-004

**Files:**

- Modify: `pkg/aigateway/runtime/interfaces.go`
- Modify: `pkg/aigateway/runtime/runtime.go`
- Modify: `pkg/aigateway/runtime/runtime_test.go`

**Key Decisions / Notes:**

- Add to `interfaces.go`:
  ```go
  type ModelResolver interface {
      Resolve(ctx context.Context, input string, workspaceID *uuid.UUID) (*core.ResolvedModel, error)
  }
  ```
- Add `WithResolver(r ModelResolver)` option and `resolver ModelResolver` field on Runtime
- In both `Execute` and `ExecuteStream`, after preflight policy and before budget:
  1. If `rt.resolver != nil`: call `resolver.Resolve(ctx, params.Model, workspaceID)`
  2. Set `routeReq.Resolved = resolvedModel`
  3. **Replace `params.Model` with resolved composite ID** for downstream calls: `resolvedParams.Model = resolvedModel.ProviderName + "/" + resolvedModel.UpstreamModelID` — this is critical because `ValidatePricing(params.Model)` will fail if passed an alias like "gpt-4o" instead of the composite "openai/gpt-4o"
  4. If `ErrAliasAmbiguous` → return typed error
- If resolver is nil: fall through (backward compat for tests/legacy wiring)
- **`ExecuteStream` goroutine:** usage event must carry resolved IDs — capture resolved model before the goroutine spawns

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] `ModelResolver` interface defined in `interfaces.go`
- [ ] `WithResolver` option works and injects into Runtime struct
- [ ] Both `Execute` and `ExecuteStream` call resolver when available
- [ ] `ErrAliasAmbiguous` propagated correctly
- [ ] Nil resolver → pipeline works identically to current behavior
- [ ] Usage events in both `Execute` and `ExecuteStream` carry resolved IDs

**Verify:**

- `go test ./pkg/aigateway/runtime/... -v`

---

### Task 9: Router consumes resolved identity

**Objective:** Update `Router.Route()` to read from `req.Resolved` instead of calling `SplitModelID` directly.
**Dependencies:** Task 3
**Mapped Scenarios:** TS-001, TS-004

**Files:**

- Modify: `pkg/aigateway/router/router.go`
- Modify: `pkg/aigateway/router/router_test.go`

**Key Decisions / Notes:**

- In `Route()` (L55): if `req.Resolved != nil && !req.Resolved.IsPassthrough`, use `Resolved.ProviderName` and `Resolved.UpstreamModelID`
- If `req.Resolved` is nil (legacy path): fall back to `SplitModelID(req.Model)` — exactly as today
- `DeploymentSource.ListCandidates` signature stays `(ctx, providerName, modelID string)` — values are sourced from resolved model, interface unchanged
- `RouteDecision.DeploymentID` continues from the selected deployment, not the resolved model

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Router uses `req.Resolved` fields when available
- [ ] Router falls back to `SplitModelID` when `req.Resolved` is nil
- [ ] Existing router tests still pass unmodified
- [ ] New test: resolved identity flows through to `ListCandidates` call

**Verify:**

- `go test ./pkg/aigateway/router/... -v`

---

### Task 10: Usage adapter writes offering/family IDs

**Objective:** Update `UsageAdapter.Record` to write offering and family UUIDs from `UsageEvent` to `token_usage`.
**Dependencies:** Task 1, Task 4
**Mapped Scenarios:** TS-005

**Files:**

- Modify: `internal/platform/aigateway/usage.go`
- Modify: `internal/platform/aigateway/usage_test.go`
- Modify: `internal/usage/store.go` (`RecordWithActor` INSERT SQL needs 2 new columns)

**Key Decisions / Notes:**

- Dual-write: continue writing legacy fields AND new `provider_offering_id`/`model_family_id` UUIDs
- **Column distinction:** existing `token_usage.provider_id` = `model_providers.id` (provider org). New `provider_offering_id` = `provider_models.id` (specific model offering). Different FK targets.
- Passthrough requests: UUID fields are nil → write SQL NULL
- `RecordWithActor` INSERT must grow from ~15 to ~17 columns — add `provider_offering_id` and `model_family_id` params
- Pattern: follow existing `UsageAdapter.Record` in `usage.go`

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Usage row contains both legacy strings and new UUIDs when resolved
- [ ] Usage row contains only legacy strings (nil UUIDs → NULL) for passthrough
- [ ] Existing usage tests still pass unmodified

**Verify:**

- `go test ./internal/platform/aigateway/... -v -run TestUsageAdapter`
- `go test ./internal/usage/... -v`

---

### Task 11: Platform adapter wiring

**Objective:** Wire `BuildResolver` at startup and inject resolver into runtime. Add periodic refresh.
**Dependencies:** Task 6, Task 8
**Mapped Scenarios:** TS-001

**Files:**

- Modify: `cmd/server/main.go`
- Modify: `internal/platform/aigateway/catalog.go` (ensure `BuildResolver` complete from Task 6)

**Key Decisions / Notes:**

- Call `CatalogAdapter.BuildResolver(ctx)` during startup, after DB pool is ready
- Pass resolver to runtime via `gwRuntime.WithResolver(resolver)` in the `gwRuntime.New()` block
- Wiring location: `cmd/server/main.go` near L420-450 where `gwRuntime.New()` is called
- Refresh: use `time.Ticker` to rebuild resolver periodically (e.g., every 60s). Run in a goroutine, cancel on shutdown
- **Thread safety:** Build new `Resolver` in background goroutine, then atomic-swap the pointer. Use `atomic.Pointer[*catalog.Resolver]` or `sync.RWMutex` around the resolver field. Runtime reads through a method that loads atomically. Concurrent readers see either old or new resolver, never a partial build.
- Acceptable refresh latency: seconds, not real-time

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Resolver wired into runtime at startup
- [ ] Periodic refresh mechanism rebuilds resolver on timer
- [ ] Resolver swap is thread-safe (no data race under `go test -race`)
- [ ] `go build ./cmd/server/...` succeeds

**Verify:**

- `go build ./cmd/server/...`
- `go vet ./cmd/server/...`

---

### Task 12: API surface — models endpoints reflect catalog

**Objective:** Update models API endpoints to support alias resolution on `GET /openai/v1/models/{id}`.
**Dependencies:** Task 7, Task 11
**Mapped Scenarios:** TS-006

**Files:**

- Modify: `internal/openaicompat/handler.go`
- Modify: `internal/openaicompat/handler_test.go`

**Key Decisions / Notes:**

- `HandleListModels` (GET `/openai/v1/models`): no change — backward compatible
- `HandleGetModel` (GET `/openai/v1/models/{id}`): accept aliases as `{id}` parameter. Resolution order: (1) try alias resolution via resolver, (2) if passthrough, try `GetModel` with composite ID, (3) if no match, try `GetModel` with raw wildcard value as-is
- Response `model` field uses `CompatibilityAlias` from `ResolvedModel` for protocol compat
- Handler gets resolver access through runtime — add `ResolveModel(ctx, input, wsID)` method to Runtime that delegates to the injected `ModelResolver`. This keeps the handler depending only on runtime, not catalog.

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] `GET /openai/v1/models` response unchanged
- [ ] `GET /openai/v1/models/gpt-4o` resolves alias and returns offering detail
- [ ] Unregistered model ID returns 404 (existing behavior)

**Verify:**

- `go test ./internal/openaicompat/... -v -run TestHandleModel`

---

### Task 13: Ambiguity handling and workspace alias shadowing

**Objective:** Implement workspace-scoped alias shadowing and structured ambiguity error responses.
**Dependencies:** Task 2, Task 5, Task 7
**Mapped Scenarios:** TS-002, TS-003

**Files:**

- Modify: `pkg/aigateway/catalog/resolver.go`
- Modify: `pkg/aigateway/catalog/resolver_test.go`
- Modify: `internal/openaicompat/handler.go` (error mapping)

**Key Decisions / Notes:**

- When alias→family finds multiple offerings: return `ErrAliasAmbiguous` with candidate list
- Workspace ambiguity resolution: create workspace-scoped alias with same name pointing to preferred offering (shadows global)
- Per D4: ambiguity is explicit, never silent
- Handler translates `core.ErrAliasAmbiguous` → HTTP 422 with `MODEL_ALIAS_AMBIGUOUS` error code and candidate offering list in response body
- Global aliases can be overridden by workspace-scoped aliases (workspace alias takes precedence)

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Family alias with multiple offerings returns `core.ErrAliasAmbiguous` with candidates
- [ ] Workspace-scoped alias shadows global alias correctly
- [ ] Global alias overridden by workspace-scoped alias
- [ ] HTTP 422 response includes candidate offering list

**Verify:**

- `go test ./pkg/aigateway/catalog/... -v -run TestAmbig`
- `go test ./internal/openaicompat/... -v -run TestAmbig`

---

### Task 14: Remove `SplitModelID` from hot path

**Objective:** Ensure all routing and accounting reads from `ResolvedModel` fields — no direct `SplitModelID` calls in the request hot path.
**Dependencies:** Task 8, Task 9, Task 10
**Mapped Scenarios:** TS-001

**Files:**

- Modify: `pkg/aigateway/router/router.go` (verify)
- Modify: `pkg/aigateway/runtime/runtime.go` (verify)
- Modify: `pkg/aigateway/core/types.go` (add deprecation comment to `SplitModelID`)

**Key Decisions / Notes:**

- `SplitModelID` function stays (used in `RouteRequest` helpers for fallback) but no direct calls in `Router.Route()` or `Runtime.Execute`/`ExecuteStream`
- `grep -rn 'SplitModelID' pkg/aigateway/router/router.go pkg/aigateway/runtime/runtime.go` should show zero matches (only helper usage in `types.go`)
- Remove any remaining `strings.SplitN(model, "/", 2)` patterns in request path

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] No direct `SplitModelID` calls in `router.Route()`
- [ ] No direct `SplitModelID` calls in `runtime.Execute()` or `runtime.ExecuteStream()`
- [ ] Full pipeline test: alias → resolve → route → usage, `SplitModelID` not in chain

**Verify:**

- `go test ./pkg/aigateway/... -v`
- `grep -rn 'SplitModelID' pkg/aigateway/router/router.go pkg/aigateway/runtime/runtime.go` → no matches

---

### Task 15: Legacy pricing heuristic cleanup

**Objective:** Migrate pricing validation from string-based model lookup to offering-ID-based lookup where available.
**Dependencies:** Task 10
**Mapped Scenarios:** None (internal optimization)

**Files:**

- Modify: `internal/platform/aigateway/usage.go`
- May modify: `internal/usage/store.go`

**Key Decisions / Notes:**

- `ValidatePricing` currently takes `model string` — cost info lives on `provider_models` (`cost_per_input_token`, `cost_per_output_token`)
- When offering ID is available from resolved model, look up pricing by `provider_models.id` directly — avoid string parsing
- Passthrough requests: fall back to string-based lookup (legacy compat)
- This is an optimization — pricing correctness should already be maintained by Tasks 8-10

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Pricing lookup uses offering UUID when available
- [ ] Passthrough falls back to string-based lookup
- [ ] Existing pricing tests still pass

**Verify:**

- `go test ./internal/platform/aigateway/... -v -run TestPricing`
- `go test ./internal/usage/... -v`

---

## Deferred Ideas

- Full `provider_models` → `provider_offerings` table rename (DDL migration after code naming stabilizes)
- Frontend admin UI for managing families, aliases, offerings
- Remove legacy string fields from `UsageEvent` after dashboard queries migrate to ID-based joins
- Cache invalidation via PostgreSQL `LISTEN`/`NOTIFY` instead of periodic refresh timer
- Multi-provider capability-based routing (resolve to best offering by capabilities)
- Resolver observability: resolution latency histogram, resolved/passthrough/ambiguous counters, resolver entry count gauge, refresh timing logs
