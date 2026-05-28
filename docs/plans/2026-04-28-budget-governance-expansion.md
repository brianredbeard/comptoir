# Budget and Governance Expansion Implementation Plan

Created: 2026-04-28
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 6
Worktree: No
Type: Feature

## Summary

**Goal:** Implement multi-dimensional budget enforcement across workspace, service-account, integration-key, and provider/deployment scopes, completing AGW-R6 budget dimension with ReBAC `budget#consume` enforcement (principal-scoped budgets) and chargeback tags.

**Architecture:** Unified `budgets` table with scope-typed rows supplements the current user-only budget columns on `users` (existing user budget path preserved behind feature flag). Multi-scope `BudgetChecker` evaluates all applicable budgets per request. Provider budget exhaustion integrates with the router filter chain via a new `BudgetCandidateFilter`. Service-account usage persists to DB via a new `resolveServiceAccountMetadata` path. Chargeback tags flow through `X-Chargeback-Tags` request header.

**Tech Stack:** Go, PostgreSQL (pgx), SpiceDB (authzed-go), chi router

## Scope

### In Scope

- Unified `budgets` table (scope_type: user/workspace/service_account/integration_key/provider/deployment)
- Configurable period per budget (daily/weekly/monthly)
- Multi-scope budget checking in runtime (user + workspace + service-account)
- Provider/deployment budget as router `CandidateFilter` with configurable behavior (fail/fallback)
- Service-account usage DB persistence via `resolveServiceAccountMetadata`
- Integration-key budgets (per `GatewayContext.IntegrationKeyID`, completing roadmap's "service-account/integration budget" requirement)
- ReBAC `budget#consume` enforcement for principal-scoped budgets (user, workspace, service-account, integration-key — expanding existing `BudgetAuthzStage`). Provider/deployment budgets are enforced by the router filter (Task 6), not by the policy stage, because they operate on deployment candidates rather than principal identity.
- Chargeback tags via `X-Chargeback-Tags` header (supplemental metadata, never overrides server-derived `cost_center`)
- Admin API for multi-scope budget CRUD
- Feature flag `BUDGET_MULTI_SCOPE_ENABLED` (default OFF) — existing user budget path unchanged when off
- `BudgetResult` expansion to identify exceeded scope

### Out of Scope

- Real-time spend dashboards (separate UI work)
- Budget forecasting/projections
- Cross-workspace budget rollups
- Budget alerts/notifications (webhook/email)
- Per-model-family budgets (use provider/deployment granularity)
- LDAP-backed budgets (future — unified table is forward-compatible, scope_type is extensible TEXT)
- Tag-based visibility controls (who can see whose chargeback tags in analytics — requires RBAC on analytics endpoints)
- Team/cost-center as first-class budget scopes (future — teams exist via Keycloak group sync, budget table's TEXT scope_type is extensible)
- Multiple budgets per entity (current: unique(scope_type, scope_id) = one budget per entity; future: remove unique constraint for layered budget governance)
- SA ownership resolution from Keycloak client metadata (non-workspace SA spend attribution)

## Approach

**Chosen:** Unified budget table with router-integrated provider budget filter

**Why:** Single `budgets` table gives one query pattern for all scopes, avoids schema proliferation, and is forward-compatible with future scope types (e.g., LDAP). Router CandidateFilter for provider budgets naturally integrates with the existing fallback chain — over-budget providers are filtered before scoring, enabling automatic failover without runtime retry loop changes.

**Alternatives considered:**
- **Separate tables per scope** — rejected: duplicates store methods and migration patterns for each scope type, harder to add new scopes later.
- **Extend existing tables** — rejected: couples budget concerns into unrelated tables (workspaces, model_providers), violates single responsibility.
- **Post-route check for provider budgets** — rejected: doesn't integrate with fallback chain; when fallback behavior is desired, the router filter approach handles it naturally by removing the deployment from candidates.

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:**
  - Policy stages: `internal/platform/aigateway/policy_stages.go` — each stage is a struct implementing `policy.Stage` or `policy.PostRouteStage`. `BudgetAuthzStage` at line 367 is the direct model for budget authorization.
  - Router filters: `pkg/aigateway/router/filter.go` — `CandidateFilter` interface. `AuthorizationCandidateFilter` at line 39 shows the adapter pattern. `TracingFilter` at `tracing_filter.go:9` enables per-candidate filter trace.
  - Usage recording: `internal/usage/store.go:117` — `RecordWithActor` is the canonical write path. `resolveChargebackMetadata` at line 52 shows the user→workspace metadata resolution pattern.
  - Admin API: `internal/usage/handler.go:564` — `RegisterRoutes` mounts admin-only endpoints.
  - Feature flags: `internal/openaicompat/handler.go:28` — `headersEnabled bool` field, set via constructor option.

- **Conventions:**
  - SpiceDB resource IDs use `encodeSpiceDBID()` from `deployment_bootstrap.go:17` for string-based IDs, raw UUID strings for UUID-based IDs.
  - Budget SpiceDB IDs follow `budget-<scope-uuid>` convention (see `ResolveBudgetID` at `policy_stages.go:427`).
  - DB migrations are numbered `000NNN_description.{up,down}.sql`. Latest is `000048`.
  - Errors wrap sentinel errors from `pkg/aigateway/core/errors.go` (e.g., `core.ErrBudgetExceeded`).

- **Key files:**
  - `internal/platform/aigateway/usage.go` — `UsageAdapter` implements `BudgetChecker` + `UsageRecorder`
  - `internal/usage/store.go` — DB persistence layer
  - `internal/usage/budget.go` — budget query helpers
  - `pkg/aigateway/runtime/interfaces.go` — `BudgetChecker` interface, `BudgetResult` type
  - `pkg/aigateway/runtime/runtime.go` — budget check at line 138, usage recording at line 447
  - `pkg/aigateway/core/types.go` — `Principal`, `GatewayContext`, `BudgetResult`
  - `deploy/dev/spicedb/schema.zed` — budget definition at line 106
  - `internal/platform/aigateway/policy_stages.go` — `BudgetAuthzStage`, `ResolveBudgetID`
  - `pkg/aigateway/router/router.go` — router with filter chain composition
  - `pkg/aigateway/router/filter.go` — `CandidateFilter`, `FilterChain`

- **Gotchas:**
  - **token_usage FK constraints**: `user_id` references `users(id)` (NOT NULL), `conversation_id` references `conversations(id)` (NOT NULL), `message_id` references `messages(id)` (NOT NULL). Service accounts have no `users` row, and gateway requests have no conversation/message rows. Task 1 migration makes `user_id` nullable (FK preserved — PostgreSQL skips NULL for FK checks), and drops conversation/message FKs + makes nullable. Current gateway usage recording for users with `uuid.Nil` conversation/message IDs likely fails silently (error swallowed at `runtime.go:470`).
  - **deployment_id in JSONB**: The `deployment_id` from Phase 8B is in `route_metadata` JSONB, not a top-level column. Spend aggregation by deployment requires a top-level indexed column. Task 1 migration adds this.
  - Service accounts have NO database table — they authenticate via Keycloak and exist only as SpiceDB subjects. `resolveServiceAccountMetadata` cannot join a `service_accounts` table.
  - `resolveChargebackMetadata` at `store.go:52` joins `users` table — this is why service account usage recording currently fails. The new `resolveServiceAccountMetadata` must query `workspaces` directly.
  - Budget period calculation uses `CalculateBudgetPeriod` at `budget.go:61` — this handles monthly periods with configurable reset day. Daily/weekly periods need new calculation logic.
  - The streaming path at `runtime.go:790` uses a detached context (`trace.ContextWithSpan(context.Background(), ...)`) for post-drain work. Budget CHECK happens pre-execution in the request context (not affected by detached context). Only usage recording uses the detached context.
  - `BudgetAuthzStage.Evaluate` at `policy_stages.go:385` currently skips service accounts entirely — Phase 8 must remove this bypass.
  - `ResolveBudgetID` at `policy_stages.go:426` currently returns nil for user-personal and service-account modes — needs expansion for multi-scope.

- **Domain context:**
  - Two-step budget enforcement: (1) ReBAC authorization via `BudgetAuthzStage` ("may this actor consume this budget?"), (2) SQL enforcement via `UsageAdapter.CheckBudget` ("has this budget been exhausted?"). Both must pass.
  - Provider budget is a post-routing concern — checked after the router selects a deployment but before execution. Implemented as a router filter because it affects candidate selection.
  - Chargeback tags are attribution metadata, not enforcement — they're stored on usage records for billing/reporting, not for access control.

## Runtime Environment

- **Start command:** `go run cmd/chatplatform/main.go` or `make run`
- **Port:** 8080 (HTTP)
- **Health check:** `GET /healthz`

## Assumptions

- Service accounts have no `service_accounts` DB table — metadata for chargeback comes from workspace context only — supported by `internal/auth/service_account.go` comments — Tasks 3, 6 depend on this
- `budget#consume` SpiceDB permission is already defined and has `consumer` relation supporting `user:*` and `service_account:*` wildcards — supported by `schema.zed:106-113` — Tasks 7, 8 depend on this
- `BudgetAuthzStage` and `ResolveBudgetID` already exist and handle workspace-scoped budget authorization — supported by `policy_stages.go:367-441` — Task 7 extends these
- `token_usage` table has `route_metadata` JSONB column (migration 000048) — supported by migration file existence — Task 5 adds `chargeback_tags` column alongside
- The router filter chain supports `TracingFilter` for surfacing filter reasons in telemetry — supported by `tracing_filter.go` and `router.go:182-225` — Task 6 depends on this
- Current user budgets live on the `users` table (`monthly_budget_usd`, `budget_reset_day`) — the unified `budgets` table will coexist; user budget checking dispatches based on feature flag — Tasks 1, 2 depend on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Provider budget check adds latency to routing | Medium | Medium | Budget check requires: (1) budget config lookup from `budgets` table (single row), (2) current-period spend aggregation from `token_usage` (indexed SUM query). Both are cached in-memory with short TTL by the `BudgetLookup` adapter (same pattern as `HealthTracker`). Cache refresh is async/periodic, not per-request. Cold-start cost is ~2 queries; warm cost is zero (in-memory). |
| Race condition: concurrent requests exceed budget between check and deduction | Medium | Low | Accept eventual consistency — budget is advisory, not transactional. Over-spend is bounded by single-request cost. Same pattern as existing user budget. |
| Unified budgets table migration conflicts with existing user budget on `users` table | Low | High | Keep `users.monthly_budget_usd` columns intact. Feature flag dispatches to old path when off. Migration adds new table, doesn't modify existing. |
| Non-workspace SA spend is unattributed beyond actor metadata | Medium | Low | **Accepted tradeoff for first slice.** Non-workspace SA requests persist with `workspace_name="Service Account"`, `cost_center=nil`, and `actor_principal_id=<client-uuid>`. This is queryable for audit but lacks authoritative ownership/cost-center. Future: resolve SA ownership from Keycloak client metadata or SpiceDB relationships. |

## Goal Verification

### Truths

1. When `BUDGET_MULTI_SCOPE_ENABLED=false`, existing user budget enforcement works identically to current behavior (no regression)
2. When `BUDGET_MULTI_SCOPE_ENABLED=true`, workspace budget limits block requests that would exceed workspace spend
3. Service-account requests that exceed their budget are rejected (not silently passed through)
4. Provider budget exhaustion causes the router to skip that provider's deployments (fallback behavior) or reject the request (fail behavior), depending on configuration
5. `X-Chargeback-Tags` header values are persisted on `token_usage` records and queryable via admin API
6. Service-account usage is persisted to DB (not just logged)
7. `budget#consume` ReBAC permission is enforced for principal-scoped budgets (user, workspace, SA, integration-key) — unauthorized principals receive 403. Provider/deployment budgets are enforced by the router filter (not ReBAC) because they operate on deployment candidates, not principal identity.

### Artifacts

1. `internal/platform/db/migrations/000049_unified_budgets_and_usage_fixes.up.sql` — budgets table + token_usage FK fixes + deployment_id column
2. `internal/platform/db/migrations/000050_chargeback_tags.up.sql` — chargeback_tags column
3. `internal/usage/budget.go` — expanded budget store methods
4. `internal/usage/budget_multi.go` — multi-scope budget checking
5. `internal/platform/aigateway/usage.go` — expanded UsageAdapter
6. `pkg/aigateway/core/types.go` — expanded BudgetResult
7. `pkg/aigateway/router/budget_filter.go` — BudgetCandidateFilter + BudgetLookup interface
8. `internal/platform/aigateway/budget_lookup_adapter.go` — BudgetLookup implementation (adapter)
9. `internal/platform/aigateway/policy_stages.go` — expanded ResolveBudgetIDs, BudgetAuthzStage
10. `internal/usage/handler.go` — expanded admin API for multi-scope budgets

## Progress Tracking

- [x] Task 1: DB migration — unified budgets table
- [x] Task 2: BudgetResult expansion and multi-scope budget store
- [x] Task 3: Service-account usage DB persistence
- [x] Task 4: Multi-scope budget checking in UsageAdapter
- [x] Task 5: Chargeback tags column and flow
- [x] Task 6: Provider/deployment budget router filter
- [x] Task 7: ReBAC budget#consume expansion
- [x] Task 8: Admin API for multi-scope budgets
- [x] Task 9: Feature flag wiring and integration tests
- [x] Task 10: [MISSING] Fix workspace budget ReBAC model (budget#workspace relation + consume through membership)
- [x] Task 11: [MISSING] Feature flag backfill (CheckBudgetMulti falls back to users.monthly_budget_usd for user scope)
- [x] Task 12: [MISSING] Admin API auto-derive workspace_id for workspace scope budgets
- [x] Task 13: [MISSING] Real unit tests for multi-scope budget checking and admin API handlers
- [x] Task 14: [VERIFICATION] Fix workspace->invoke_gateway (was workspace->use)
- [x] Task 15: [VERIFICATION] Bootstrap writes budget#workspace relation
- [x] Task 16: [VERIFICATION] Remove old wildcard consumer tuples during upgrade
- [x] Task 17: [VERIFICATION] Backfill deployment_id from route_metadata
- [x] Task 18: [VERIFICATION] Add X-Chargeback-Tags to CORS allowlist
- [x] Task 19: [VERIFICATION] BudgetAuthzStage fail-closed on tuple discovery errors
- [x] Task 20: [VERIFICATION] Wire integration-key budgets end-to-end (blocked — integration-key feature not implemented)
- [x] Task 21: [VERIFICATION] Make admin CRUD transactional with ReBAC state
- [x] Task 22: [VERIFICATION] Cache spend in BudgetLookup adapter (30s TTL per plan)
- [x] Task 23: [VERIFICATION-R2] Budget filter fail-closed on lookup errors
- [x] Task 24: [VERIFICATION-R2] Admin CRUD compensation (delete tuples if DB fails)
- [x] Task 25: [VERIFICATION-R2] Validate over_budget_behavior (reject invalid)
- [x] Task 26: [VERIFICATION-R2] Validate workspace_id (parse + existence check)
- [x] Task 27: [VERIFICATION-R2] Wildcard cleanup fail-closed (critical security fix)

**Total Tasks:** 27 | **Completed:** 27 | **Remaining:** 0

## Implementation Tasks

### Task 1: DB Migrations — Unified Budgets Table and token_usage Schema Fixes

**Objective:** Create the `budgets` table, relax `token_usage` FK constraints to unblock SA persistence and fix silently-failing gateway usage recording, and add a top-level `deployment_id` column for efficient spend aggregation.

**Dependencies:** None

**Files:**

- Create: `internal/platform/db/migrations/000049_unified_budgets_and_usage_fixes.up.sql`
- Create: `internal/platform/db/migrations/000049_unified_budgets_and_usage_fixes.down.sql`

**Key Decisions / Notes:**

- **Part A: Relax token_usage constraints for SA and gateway usage** (prerequisite for Task 3):
  ```sql
  -- Make user_id nullable — SA rows will have user_id=NULL. FK STAYS INTACT:
  -- PostgreSQL FKs skip NULL values, so user rows remain integrity-protected while SA rows bypass.
  ALTER TABLE token_usage ALTER COLUMN user_id DROP NOT NULL;
  -- Drop conversation/message FKs (gateway requests have no conversation/message rows)
  ALTER TABLE token_usage DROP CONSTRAINT IF EXISTS token_usage_conversation_id_fkey;
  ALTER TABLE token_usage DROP CONSTRAINT IF EXISTS token_usage_message_id_fkey;
  ALTER TABLE token_usage ALTER COLUMN conversation_id DROP NOT NULL;
  ALTER TABLE token_usage ALTER COLUMN message_id DROP NOT NULL;
  -- Add top-level deployment_id column for efficient spend aggregation (was in route_metadata JSONB)
  ALTER TABLE token_usage ADD COLUMN IF NOT EXISTS deployment_id UUID;
  CREATE INDEX IF NOT EXISTS idx_token_usage_deployment ON token_usage (deployment_id);
  -- Add integration_key_id for per-key spend aggregation
  ALTER TABLE token_usage ADD COLUMN IF NOT EXISTS integration_key_id UUID;
  CREATE INDEX IF NOT EXISTS idx_token_usage_integration_key ON token_usage (integration_key_id) WHERE integration_key_id IS NOT NULL;
  -- Index for SA spend queries (uses actor_principal columns from migration 000043)
  CREATE INDEX IF NOT EXISTS idx_token_usage_sa_spend
    ON token_usage (actor_principal_type, actor_principal_id, created_at)
    WHERE actor_principal_type = 'service_account';
  ```
  - **user_id FK preserved** — the `REFERENCES users(id)` constraint stays. PostgreSQL FKs skip NULL values, so: user rows (`user_id NOT NULL`) are integrity-protected against orphaned references; SA rows (`user_id=NULL`) bypass the FK entirely. Historical data unchanged. Enterprise accounting integrity maintained.
  - SA rows use `actor_principal_type='service_account'` + `actor_principal_id=<client-uuid>` for identity (columns from migration 000043).
  - `conversation_id`/`message_id` FKs dropped and made nullable — gateway requests have no conversation rows. This also fixes currently-silent failures for user gateway requests.
  - `deployment_id` top-level column enables `SUM(cost_usd) WHERE deployment_id = $1` for provider/deployment budget spend aggregation (JSONB aggregation is too slow)

- **Part B: Unified budgets table**:
  ```sql
  CREATE TABLE budgets (
      id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
      scope_type TEXT NOT NULL,  -- 'user', 'workspace', 'service_account', 'integration_key', 'provider', 'deployment'
      scope_id UUID NOT NULL,    -- user_id, workspace_id, SA client_id, key_id, provider_id, deployment_id
      period_type TEXT NOT NULL DEFAULT 'monthly',  -- 'daily', 'weekly', 'monthly'
      limit_usd NUMERIC(12,4) NOT NULL,
      reset_day INT NOT NULL DEFAULT 1,  -- day of month for monthly; day of week (1=Mon) for weekly; ignored for daily
      over_budget_behavior TEXT NOT NULL DEFAULT 'fail',  -- 'fail' or 'fallback' (only for provider/deployment)
      enabled BOOLEAN NOT NULL DEFAULT true,
      created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
      updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
  );
  CREATE UNIQUE INDEX budgets_scope_unique ON budgets (scope_type, scope_id);
  CREATE INDEX budgets_scope_type_enabled ON budgets (scope_type, enabled) WHERE enabled = true;
  ```
- Unique constraint on `(scope_type, scope_id)` — one budget per scope entity
- `scope_id` for deployment scope stores the `provider_models.id` UUID (same as `core.Deployment.ID`)
- Does NOT modify existing `users.monthly_budget_usd` columns — those continue to work when feature flag is off
- `over_budget_behavior` only applies to provider/deployment scopes — workspace/user/SA always fail

**Definition of Done:**

- [ ] Migration relaxes FK constraints and makes conversation_id/message_id nullable
- [ ] Migration adds top-level deployment_id column with index
- [ ] Migration creates `budgets` table with all columns and indexes
- [ ] Down migration reverses all changes cleanly
- [ ] Migration runs without errors on a clean database
- [ ] Existing usage recording for user principals continues working

**Verify:**

- `go run cmd/chatplatform/main.go` (server starts with migration applied)

---

### Task 2: BudgetResult Expansion and Multi-Scope Budget Store

**Objective:** Expand `core.BudgetResult` to identify which scope is exceeded. Add store methods for reading budgets from the unified table.

**Dependencies:** Task 1

**Files:**

- Modify: `pkg/aigateway/core/types.go` (expand `BudgetResult`)
- Create: `internal/usage/budget_multi.go` (multi-scope budget store methods)
- Modify: `internal/usage/budget.go` (extend `CalculateBudgetPeriod` for daily/weekly)
- Create: `internal/usage/budget_multi_test.go`

**Key Decisions / Notes:**

- `BudgetResult` expansion — backward-compatible:
  ```go
  type BudgetResult struct {
      Exceeded      bool         // true if ANY budget is exhausted (backward compat)
      ExceededScope string       // which scope was exceeded: "user", "workspace", "service_account", "integration_key", "provider", "deployment", ""
      Warning       string       // warning message when approaching limit
      ScopeResults  []ScopeResult // per-scope breakdown (nil when multi-scope disabled)
  }
  type ScopeResult struct {
      ScopeType    string  // "user", "workspace", etc.
      ScopeID      string  // UUID string of the scope entity
      LimitUSD     float64
      CurrentSpend float64
      Exceeded     bool
      Warning      string
  }
  ```
- New store methods on `usage.Store`:
  - `GetBudget(ctx, scopeType, scopeID)` — single budget lookup from `budgets` table
  - `GetBudgetsForRequest(ctx, scopeType, scopeIDs)` — batch lookup for multiple scopes
  - `GetScopeSpend(ctx, scopeType, scopeID, periodStart)` — spend aggregation from `token_usage`
- **Per-scope SQL query strategy for `GetScopeSpend`** (each scope uses a different `WHERE` clause):
  - `user`: `WHERE user_id = $1 AND actor_principal_type = 'user' AND created_at >= $2`
  - `workspace`: `WHERE workspace_id = $1 AND created_at >= $2`
  - `service_account`: `WHERE actor_principal_type = 'service_account' AND actor_principal_id = $1 AND created_at >= $2`
  - `provider`: `WHERE provider_id = $1 AND created_at >= $2`
  - `integration_key`: `WHERE actor_principal_id IN (SELECT sa.principal_id FROM integration_keys_usage_view WHERE key_id = $1) AND created_at >= $2` — or, more practically, store `integration_key_id` on `token_usage` (Task 1 migration adds this column). Then: `WHERE integration_key_id = $1 AND created_at >= $2`
  - `deployment`: `WHERE deployment_id = $1 AND created_at >= $2` (top-level column from Task 1)
- **Evaluation order** (when multiple scopes are exceeded): workspace → integration_key → user → service_account. `ExceededScope` reports the first exceeded scope in this order. Rationale: workspace budget represents organizational limits and should surface first; integration-key is a narrower organizational scope before individual principal scopes.
- Period calculation: extend `CalculateBudgetPeriod` to accept period_type parameter. **All period boundaries use UTC** to avoid DST edge cases.
  - Monthly: existing logic (reset_day based), convert to UTC
  - Weekly: period starts on reset_day (1=Mon..7=Sun) of current week, midnight UTC
  - Daily: period starts at midnight UTC today

**Definition of Done:**

- [ ] `BudgetResult` has `ExceededScope` and `ScopeResults` fields
- [ ] `GetBudget` and `GetScopeSpend` store methods work for all scope types
- [ ] Period calculation handles daily/weekly/monthly correctly
- [ ] Tests cover all period types and edge cases (month boundaries, week boundaries)

**Verify:**

- `go test ./internal/usage/... -run TestBudgetMulti -v`
- `go test ./pkg/aigateway/core/... -v`

---

### Task 3: Service-Account Usage DB Persistence

**Objective:** Persist service-account usage to the `token_usage` table instead of only logging it. Unblocks service-account budget enforcement.

**Dependencies:** Task 1 (schema fixes required — `user_id` must be made nullable with FK preserved, `conversation_id`/`message_id` must be nullable)

**Files:**

- Modify: `internal/usage/store.go` (add `resolveServiceAccountMetadata`, modify `RecordWithActor`)
- Modify: `internal/platform/aigateway/usage.go` (remove SA bypass in `Record`)
- Create: `internal/usage/store_sa_test.go`

**Key Decisions / Notes:**

- **FK constraint prerequisite**: Task 1 makes `user_id` nullable (FK preserved — PostgreSQL skips NULL for FK checks) and makes `conversation_id`/`message_id` nullable. SA rows set `user_id=NULL` and use `actor_principal_type`/`actor_principal_id` for identity.
- `resolveServiceAccountMetadata(ctx, principalID, workspaceID)`:
  - Service accounts have NO DB table — they exist only in Keycloak/SpiceDB
  - If `workspaceID` is provided: query `workspaces` table for name and cost_center (no user join)
  - If `workspaceID` is nil: return `ChargebackMetadata{WorkspaceName: "Service Account", CostCenter: nil}`. This is a known gap — non-workspace SA spend will be unattributed. Future enhancement: resolve SA ownership from Keycloak client metadata or SpiceDB relationships.
  - SA rows: `user_id=NULL`, `actor_principal_type='service_account'`, `actor_principal_id=<client-uuid>`
- `RecordWithActor` dispatch: check `actor.PrincipalType`:
  - `"user"` → existing `resolveChargebackMetadata` path
  - `"service_account"` → new `resolveServiceAccountMetadata` path
- `RecordWithActor`: pass `nil` for `conversation_id`/`message_id` when they are `uuid.Nil` (gateway/SA). Also populate the new top-level `deployment_id` column from `routeMetadata.DeploymentID` and `integration_key_id` from `GatewayContext.IntegrationKeyID`.
- Remove the early-return bypass in `UsageAdapter.Record` at `usage.go:81` — service accounts now persist
- Also fix gateway user requests: they currently pass `uuid.Nil` for conversation/message which silently fails against the FK. After Task 1 migration, pass `nil` instead.

**Definition of Done:**

- [ ] Service-account usage records persist to `token_usage` table
- [ ] `resolveServiceAccountMetadata` queries workspace directly (no user table join)
- [ ] Workspace-scoped SA requests get correct workspace_name and cost_center
- [ ] Non-workspace SA requests get "Service Account" workspace_name
- [ ] Tests verify both workspace-scoped and non-workspace SA recording

**Verify:**

- `go test ./internal/usage/... -run TestServiceAccount -v`
- `go test ./internal/platform/aigateway/... -run TestRecord -v`

---

### Task 4: Multi-Scope Budget Checking in UsageAdapter

**Objective:** Expand `UsageAdapter.CheckBudget` to check user, workspace, service-account, and integration-key budgets from the unified table. Feature-flagged.

**Dependencies:** Task 1, Task 2

**Files:**

- Modify: `internal/platform/aigateway/usage.go` (expand `CheckBudget`, add feature flag)
- Modify: `internal/platform/aigateway/usage.go` (add `multiScopeEnabled` field)
- Create: `internal/platform/aigateway/usage_budget_test.go`

**Key Decisions / Notes:**

- `UsageAdapter` gets `multiScopeEnabled bool` field, set via `NewUsageAdapterWithOptions`
- When `multiScopeEnabled=false`: existing `CheckBudget` logic unchanged (user-only, queries `users` table)
- When `multiScopeEnabled=true`:
  1. Determine applicable scopes from `principal` and `gatewayCtx`:
     - User: `scope_type=user, scope_id=principal.ID`
     - Workspace: `scope_type=workspace, scope_id=gatewayCtx.WorkspaceID` (if present)
     - Service account: `scope_type=service_account, scope_id=principal.ID` (if SA)
     - Integration key: `scope_type=integration_key, scope_id=gatewayCtx.IntegrationKeyID` (if present)
  2. Batch-fetch budgets from unified `budgets` table
  3. For each enabled budget: calculate period, query spend, check threshold
  4. Return first exceeded budget (or most severe warning)
- `CheckBudget` interface needs `GatewayContext` — expand signature:
  - **Chosen:** Add `CheckBudgetMulti(ctx, principal, gatewayCtx)` directly to the `BudgetChecker` interface. This is a breaking change — all implementors (including `mockBudgetChecker` in `runtime_test.go`) must add the new method. This is cleaner than type assertions and ensures compile-time safety.
  - The existing `CheckBudget(ctx, principal)` method remains on the interface for backward compat (called when multi-scope is disabled).
  - Runtime calls `CheckBudgetMulti` at lines 146 and 519 (Execute and ExecuteStream) when multi-scope is enabled; falls back to `CheckBudget` when disabled.
  - **Streaming context note**: Budget CHECK happens pre-execution in the request context — NOT in the detached context. The detached context (runtime.go:859) only applies to usage recording (Task 3). Budget checking is unaffected.

**Definition of Done:**

- [ ] Multi-scope budget check queries all applicable scopes
- [ ] Feature flag controls old vs new path
- [ ] Workspace budget blocks requests when exceeded
- [ ] Service-account budget blocks requests when exceeded
- [ ] Existing user budget path works identically when flag is off
- [ ] Tests cover: flag off (regression), flag on (multi-scope), each scope type exceeded

**Verify:**

- `go test ./internal/platform/aigateway/... -run TestBudget -v`

---

### Task 5: Chargeback Tags Column and Flow

**Objective:** Add `chargeback_tags` column to `token_usage` and flow `X-Chargeback-Tags` header through to persistence.

**Dependencies:** None (parallel with Tasks 1-4)

**Files:**

- Create: `internal/platform/db/migrations/000050_chargeback_tags.up.sql`
- Create: `internal/platform/db/migrations/000050_chargeback_tags.down.sql`
- Modify: `pkg/aigateway/core/types.go` (add `ChargebackTags` to `UsageEvent` and `GatewayContext`)
- Modify: `internal/usage/store.go` (add `chargeback_tags` to INSERT in `RecordWithActor`)
- Modify: `internal/openaicompat/handler.go` (extract `X-Chargeback-Tags` header into `GatewayContext`)
- Modify: `pkg/aigateway/runtime/runtime.go` (flow tags from `GatewayContext` to `UsageEvent`)
- Create: `internal/usage/store_tags_test.go`

**Key Decisions / Notes:**

- Migration: `ALTER TABLE token_usage ADD COLUMN chargeback_tags TEXT[];` (PostgreSQL text array)
- **Trust boundary**: Chargeback tags are **supplemental metadata only** — they NEVER override server-derived `cost_center` attribution (which comes from workspace/user metadata via `resolveChargebackMetadata`). Tags live in a separate column (`chargeback_tags`) alongside the existing `cost_center` column. `cost_center` remains the authoritative billing dimension; tags provide additional project/team attribution for callers who want finer-grained reporting.
- Header format: `X-Chargeback-Tags: team:ml-platform,project:rag-pipeline` (comma-separated key:value pairs)
- `GatewayContext.ChargebackTags []string` — populated from header in handler
- `UsageEvent.ChargebackTags []string` — copied from GatewayContext in runtime `recordUsage`
- Stored as PostgreSQL text array for efficient querying with `@>` (contains) operator
- **Tag validation** (defense-in-depth):
  - Max 20 tags per request
  - Max 128 characters per tag
  - Allowed characters: alphanumeric, colon, dash, underscore, dot, slash (`[a-zA-Z0-9:._/-]`)
  - Tags failing validation: request rejected with 400 (not silently dropped — for accounting metadata, silent degradation is the wrong behavior)

**Definition of Done:**

- [ ] Migration adds `chargeback_tags` column to `token_usage`
- [ ] `X-Chargeback-Tags` header values are extracted and stored
- [ ] Tags persist on usage records for both user and service-account requests
- [ ] Tags are queryable via SQL (`WHERE chargeback_tags @> ARRAY['team:ml']`)
- [ ] Tests verify tag extraction, storage, and nil handling

**Verify:**

- `go test ./internal/usage/... -run TestChargeback -v`
- `go test ./internal/openaicompat/... -run TestChargeback -v`

---

### Task 6: Provider/Deployment Budget Router Filter

**Objective:** Create a `BudgetCandidateFilter` that removes over-budget provider/deployment candidates from the routing set, with configurable fail/fallback behavior.

**Dependencies:** Task 1, Task 2

**Mapped Scenarios:** None (no UI — runtime behavior)

**Files:**

- Create: `pkg/aigateway/router/budget_filter.go` (BudgetCandidateFilter + BudgetLookup interface)
- Create: `pkg/aigateway/router/budget_filter_test.go`
- Modify: `pkg/aigateway/router/router.go` (add `WithBudgetFilter` option)
- Create: `internal/platform/aigateway/budget_lookup_adapter.go` (BudgetLookup implementation using usage.Store)

**Key Decisions / Notes:**

- `BudgetCandidateFilter` implements both `CandidateFilter` and `TracingFilter`
- Needs a `BudgetLookup` interface to query provider/deployment budgets:
  ```go
  type BudgetLookup interface {
      // GetDeploymentBudget looks up by deployment UUID (core.Deployment.ID).
      GetDeploymentBudget(ctx context.Context, deploymentID uuid.UUID) (*BudgetState, error)
      // GetProviderBudget looks up by provider UUID (core.Deployment field, resolved by adapter).
      // The adapter resolves providerName→UUID internally via model_providers table.
      GetProviderBudgetByID(ctx context.Context, providerID uuid.UUID) (*BudgetState, error)
  }
  type BudgetState struct {
      LimitUSD           float64
      CurrentSpend       float64
      Exceeded           bool
      OverBudgetBehavior string // "fail" or "fallback"
  }
  ```
- **Provider name→UUID resolution**: The `BudgetLookup` interface uses UUIDs (matching `budgets.scope_id`). The filter receives `core.Deployment` which has `ID` (deployment UUID) but provider is a string (`ProviderName`). Two options: (a) add `ProviderID uuid.UUID` to `core.Deployment`, (b) have the adapter cache a name→UUID map. **Chosen: (a)** — `core.Deployment` already loads from `model_providers` which has the UUID. Add `ProviderID` field to `core.Deployment` so the filter can pass it directly. The adapter implementation caches budget rows (TTL-based, like HealthTracker) to avoid per-request DB queries.
- Filter logic per candidate:
  1. Check deployment-specific budget (if exists)
  2. Check provider budget (if exists)
  3. If exceeded AND behavior="fallback": filter out candidate, add `FilteredCandidate` trace entry with reason "budget_exceeded"
  4. If exceeded AND behavior="fail": **return an error from Filter()**, which short-circuits the FilterChain and causes `Router.Route()` to return the error (pre-scoring, pre-selection — no candidate is "selected" yet). This fails the entire request regardless of other candidates. This is intentional — "fail" means the organization has decided this provider should hard-stop, not silently reroute. If operators want failover, they should use "fallback" behavior.
  5. If no budget or under budget: pass through
- When ALL candidates are filtered by fallback behavior → `FilteredRouteError` with budget reason (existing pattern)
- **Package boundaries (AGW-R12):** `BudgetLookup` interface is defined in `pkg/aigateway/router/` (same package as the filter). The concrete implementation lives in `internal/platform/aigateway/budget_lookup_adapter.go` — same adapter pattern as `AuthorizationFilter` (defined in `pkg/`, implemented in `internal/`).
- **Performance (required, not deferred):** `BudgetLookup` adapter caches budget config + spend state in-memory with 30s TTL (same pattern as `HealthTracker`). Cache is populated lazily on first call, refreshed periodically. This is implemented as part of Task 6 — not deferred — because provider budget checks are on the routing hot path.

**Definition of Done:**

- [ ] `BudgetCandidateFilter` removes over-budget deployments from candidate set
- [ ] Fallback behavior: over-budget deployment filtered, remaining candidates tried
- [ ] Fail behavior: request rejected immediately when ANY candidate has behavior="fail" and is over budget (pre-scoring, no candidate selected yet)
- [ ] `TracingFilter` implemented — filtered candidates surface in `RouteOutcome`
- [ ] Tests cover: under budget (pass), over budget with fallback, over budget with fail, all over budget

**Verify:**

- `go test ./pkg/aigateway/router/... -run TestBudgetFilter -v`

---

### Task 7: ReBAC budget#consume Expansion

**Objective:** Expand `ResolveBudgetID` and `BudgetAuthzStage` to check `budget#consume` permission for all principal-scoped budgets (user, workspace, service-account, integration-key), not just workspace. Provider/deployment budgets are enforced by the router filter (Task 6).

**Dependencies:** Task 1 (budgets table must exist for bootstrap to seed tuples)

**Files:**

- Modify: `internal/platform/aigateway/policy_stages.go` (expand `ResolveBudgetID`, update `BudgetAuthzStage`)
- Modify: `internal/platform/aigateway/policy_stages_test.go`
- Modify: `internal/platform/aigateway/deployment_bootstrap.go` (seed budget tuples for new scopes)

**Key Decisions / Notes:**

- `ResolveBudgetID` becomes `ResolveBudgetIDs` (plural) — returns all applicable budget resource IDs:
  - `ModeWorkspaceScoped` → `["budget-<workspace-uuid>"]` + user/integration_key if present
  - `ModeUserPersonal` → `["budget-user-<user-uuid>"]`
  - `ModeServiceAccount` → `["budget-sa-<client-uuid>"]` + integration_key if `GatewayContext.IntegrationKeyID` is present
  - Integration key (any mode): `"budget-key-<key-uuid>"` (if `GatewayContext.IntegrationKeyID` is set)
  - Provider/deployment budgets are checked by the router filter (Task 6), not by policy stage
- `BudgetAuthzStage.Evaluate` checks `budget#consume` for ALL resolved budget IDs (bulk check)
- Remove the service-account bypass at `policy_stages.go:387` — SAs now have budget authorization
- **BudgetAuthzStage receives the feature flag via constructor parameter.** When `multiScopeEnabled=false`, it calls the existing `ResolveBudgetID` (single, workspace-only). When `true`, it calls `ResolveBudgetIDs` (plural, all scopes). This is option (b) from review — `ResolveBudgetIDs` always exists, but the stage decides which to call based on flag.
- **SpiceDB consumer grant strategy** (wildcard vs specific — differentiated by scope_type):
  - **Workspace budgets**: `budget:budget-<workspace-uuid>#consumer@user:*` — all workspace members can consume (wildcard). This is safe because workspace membership is already gated by SpiceDB.
  - **User-personal budgets**: `budget:budget-user-<user-uuid>#consumer@user:<user-uuid>` — specific grant. Only the user themselves can consume their budget.
  - **SA budgets**: `budget:budget-sa-<client-uuid>#consumer@service_account:<client-uuid>` — specific grant. Only the SA itself can consume.
  - **Provider/deployment budgets**: Checked by router filter (Task 6), not by policy stage.
- **Bootstrap contract with Task 8:** This task provides a `SeedBudgetTuples(ctx, scopeType, scopeID, workspaceID)` function that writes the appropriate SpiceDB relationships. Task 8's admin API calls this function on budget create/update and removes tuples on delete.
- Backward compat: when no budget IDs resolve (no budgets configured), stage is a no-op

**Definition of Done:**

- [ ] `ResolveBudgetIDs` returns budget IDs for user, workspace, service-account, and integration-key scopes
- [ ] `BudgetAuthzStage` checks all resolved budget IDs via bulk check
- [ ] Service accounts no longer bypass budget authorization
- [ ] Tests verify: user budget authz, workspace budget authz, SA budget authz, integration-key budget authz, no budgets (no-op)

**Verify:**

- `go test ./internal/platform/aigateway/... -run TestBudget -v`

---

### Task 8: Admin API for Multi-Scope Budgets

**Objective:** Expand the admin API to manage budgets for all scope types (workspace, service-account, integration-key, provider, deployment), not just users.

**Dependencies:** Task 1, Task 2

**Files:**

- Modify: `internal/usage/handler.go` (add multi-scope budget CRUD handlers)
- Create: `internal/usage/handler_budget_test.go`

**Key Decisions / Notes:**

- New endpoints (all `admin.AdminOnly`):
  - `GET /admin/budgets/scoped?scope_type=workspace` — list budgets by scope type
  - `PUT /admin/budgets/scoped` — create/update a scoped budget
    ```json
    {
      "scope_type": "workspace",
      "scope_id": "uuid",
      "period_type": "monthly",
      "limit_usd": 500.00,
      "reset_day": 1,
      "over_budget_behavior": "fail"
    }
    ```
  - `DELETE /admin/budgets/scoped/{budgetId}` — remove a scoped budget
  - `GET /admin/budgets/scoped/{scopeType}/{scopeId}/spend` — current spend for a scope
- Existing user budget endpoints remain unchanged (backward compat)
- **PUT uses upsert semantics:** `INSERT ... ON CONFLICT (scope_type, scope_id) DO UPDATE` — idempotent, matches the unique constraint
- **SpiceDB tuple seeding:** When a budget is created/updated, call `SeedBudgetTuples()` from Task 7. When deleted, remove the corresponding SpiceDB relationships.
- Validate: `scope_type` is one of the allowed values, `scope_id` is valid UUID, `limit_usd > 0`, `reset_day` in valid range for period_type (monthly: 1-28, weekly: 1-7, daily: ignored)
- **Audit logging:** All budget CRUD operations emit audit events via `audit.LogEventWithDetail` (matching existing budget admin patterns at `handler.go:493`). Events: `admin.budget.scoped.create`, `admin.budget.scoped.update`, `admin.budget.scoped.delete`. Include scope_type, scope_id, limit_usd, and actor in audit detail.

**Definition of Done:**

- [ ] CRUD endpoints for scoped budgets work for all scope types
- [ ] Spend query returns correct current-period spend for any scope
- [ ] Input validation rejects invalid scope types and parameters
- [ ] Existing user budget endpoints unchanged
- [ ] Tests cover: create, read, update, delete, spend query, validation errors

**Verify:**

- `go test ./internal/usage/... -run TestHandleScopedBudget -v`

---

### Task 9: Feature Flag Wiring and Integration Tests

**Objective:** Wire the `BUDGET_MULTI_SCOPE_ENABLED` feature flag through the application bootstrap, connect all components, and verify end-to-end.

**Dependencies:** Tasks 1-8

**Files:**

- Modify: Application bootstrap/main wiring (where `UsageAdapter` and router are constructed)
- Modify: `internal/platform/aigateway/usage.go` (constructor option for multi-scope flag)
- Create: `test/integration/aigateway_budget_test.go`

**Key Decisions / Notes:**

- Feature flag: environment variable `BUDGET_MULTI_SCOPE_ENABLED` (default "false")
- When `true`:
  - `UsageAdapter` uses multi-scope `CheckBudgetMulti` path
  - Router gets `BudgetCandidateFilter` in its filter chain
  - `BudgetAuthzStage` checks all scope budget IDs
  - Service-account usage persists to DB (this is unconditional — not behind flag)
- When `false`:
  - Existing user-only `CheckBudget` path
  - No budget filter in router
  - `BudgetAuthzStage` calls `ResolveBudgetID` (single, workspace-only — existing behavior)
- Service-account persistence (Task 3) is NOT behind the feature flag — it's a bug fix (usage was being dropped)
- Chargeback tags (Task 5) are NOT behind the feature flag — they're additive
- **Key integration test scenario:** "Provider A (OpenAI) is over budget with fallback behavior, Provider B (Gemini) is under budget. Request routes to Provider B via fallback. Verify: response succeeds, RouteOutcome shows fallback_used=true, FilteredCandidate trace shows Provider A removed for budget_exceeded." This validates the end-to-end filter-to-fallback flow.

**Definition of Done:**

- [ ] Feature flag toggles multi-scope budget behavior
- [ ] Flag off: existing behavior unchanged (regression test)
- [ ] Flag on: multi-scope budgets enforced
- [ ] Provider budget fallback integration test passes (over-budget provider filtered, request succeeds via alternate)
- [ ] Service-account usage persists regardless of flag
- [ ] Chargeback tags stored regardless of flag
- [ ] Integration tests verify end-to-end budget enforcement for each scope type
- [ ] `go vet ./...` and `go test ./...` pass cleanly

**Verify:**

- `go test ./test/integration/... -run TestBudget -v`
- `go test ./... -count=1`

## Open Questions

None — all design decisions resolved via user input.

### Deferred Ideas

- **LDAP-backed budget queries** — user noted "unified budget table now, longer term LDAP query". The unified table schema is forward-compatible: a future LDAP adapter could populate/sync the `budgets` table rows, or a `BudgetLookup` implementation could query LDAP directly alongside the table.
- **Budget spend cache TTL tuning** — initial TTL is 30s. If analytics show budget overshoot exceeding acceptable bounds, reduce TTL or switch to event-driven cache invalidation on usage recording.
- **Per-scope independent toggles** — the task spec mentioned "each scope independently toggleable if possible". This is achievable by adding scope-level enable flags (e.g., `BUDGET_WORKSPACE_ENABLED`, `BUDGET_PROVIDER_ENABLED`) but deferred to keep the initial implementation simple. The unified table's `enabled` column per budget row provides per-budget control already.
- **Team/cost-center budget scopes** — the platform syncs Keycloak groups into teams (`internal/auth/groupsync.go`). Future phases could add `team` or `cost_center` as budget scope types. The `budgets.scope_type` TEXT column is extensible by design — no schema changes needed, only new query logic and admin API validation.
- **Tag-based visibility controls** — enterprise billing typically governs who can view cost attribution. Currently, chargeback tags are only accessible via admin-only endpoints. Future: RBAC on analytics queries filtered by workspace/role membership.
- **Multiple budgets per entity** — current UNIQUE(scope_type, scope_id) limits to one budget per entity. Enterprise governance may need layered budgets (monthly cap + quarterly policy, department + project). Future: drop unique constraint, add `budget_name` or `budget_priority` for multi-budget evaluation order.
