# Gateway Governance Surfaces Implementation Plan

Created: 2026-04-28
Author: sovereign@local
Status: COMPLETE
Approved: Yes
Iterations: 2
Worktree: No
Type: Feature

## Correction (2026-08-23)

> **This plan was marked COMPLETE, but the 2026-08-23 security review found several tasks below were not actually wired into production.** The code existed but was never connected, so the features were dead. Corrected and completed under docs/plans/2026-08-23-security-remediation.md; findings in docs/reviews/2026-08-23-security-review.md.
>
> - **Task 8 / Task 9 / Task 11 (Guardrails):** `GuardrailStage` was never added to the production pipeline and the guardrail CRUD store was never assigned to the usage handler — so guardrails had zero runtime effect and could not even be created. Fixed 2026-08-23 (`a7b0307`, `61e23a6`).
> - **Guardrail `apply` semantics reversed (Truth #11, Task 9, Assumption line 129):** the per-guardrail `guardrail#apply = manage` check *skipped* a rule when the requester lacked it, so guardrails enforced against admins and were bypassed by ordinary users — the opposite of intent. The per-principal `apply` gate was **removed**; guardrails now apply to every request in the workspace. `guardrail#apply` in the schema is now vestigial.
> - **Guardrail load-error behavior:** changed from fail-open to fail-closed (a guardrail is a security control; consistent with the budget stage).
> - **Task 5 (gateway-key workspace binding):** the handler-side validation of `X-Workspace-ID` against the key's workspace (lines 358–362, 394–403) was **not** implemented in `extractPrincipal`. Added 2026-08-23 (`4b9db19`) as pre-enablement hardening.
> - **Task 4 / Task 11 (gateway-key auth path):** ~~the `gk_` middleware path is still not wired~~ **Wired 2026-08-23 (`8831115`)**, gated on `GATEWAY_KEY_HMAC_SECRET` (disabled by default; gk_ tokens fall through to OIDC when unset). Truths #2–#5 are now reachable when enabled. SA-owned keys, rotation, and scopes remain Phase 9.

## Summary

**Goal:** Expand AGW-R6 coverage by implementing discrete ReBAC-backed permissions for gateway keys, agents, and guardrails. Wire integration-key budget enforcement end-to-end through gateway key authentication.

**Architecture:**
- **Gateway keys:** User-owned, workspace-scoped API keys with `gk_` Bearer prefix. HMAC-SHA256 lookup hash (index-addressable, O(1)). Vault stores plaintext for audit. Middleware extracts key → sets principal + `GatewayKeyWorkspaceID` + `GatewayKeyID` on `PrincipalContext`. Handler validates key's workspace against `X-Workspace-ID` header (must match or be absent).
- **Agent enforcement:** Inline ReBAC checks in agent handlers. Only checks materialized resources (blueprint + install IDs with tuples). Tuple lifecycle on create/delete. Feature-flagged.
- **Guardrails:** Content governance via extended `policy.Request` — new `UserMessages` and `MaxTokens` fields populated by runtime from `CompletionParams`. `GuardrailStage` inspects these in preflight. Per-guardrail `guardrail#apply` permission. Four rule types: content filter, topic restriction, token limit, injection detection.

**Tech Stack:** Go, PostgreSQL (pgx), SpiceDB (authzed-go), HashiCorp Vault (KV2), chi router

## Scope

### In Scope

- `gateway_keys` DB table (user-owned, workspace-scoped, HMAC-SHA256 lookup, Vault-backed)
- Gateway key CRUD API with ReBAC `gateway_key#manage` authorization (checked on the gateway_key resource, not just AdminOnly)
- Gateway key auth extraction — `Bearer gk_<key>` sets principal + workspace + key ID on `PrincipalContext`
- Workspace binding: key's workspace added to `PrincipalContext.GatewayKeyWorkspaceID`, handler validates against `X-Workspace-ID` header
- Integration-key budget wiring — `GatewayContext.IntegrationKeyID` from gateway key; requires `BUDGET_MULTI_SCOPE_ENABLED=true`
- `SeedBudgetTuples` signature extended with `ownerUserID` for consumer grants on integration-key budgets (both tuple writers patched)
- `policy.Request` extended with `UserMessages []string` and `MaxTokens *int` for content inspection
- Runtime populates `UserMessages`/`MaxTokens` when constructing policy request from `CompletionParams`
- Per-operation agent ReBAC enforcement on materialized resources only (blueprint + install IDs). Workspace-level ops (create blueprint, list) check `workspace#run_agents`
- Agent tuple lifecycle: write tuples on blueprint/install create, delete on destroy
- `guardrails` DB table (workspace-scoped content rules)
- Guardrail CRUD API with ReBAC `guardrail#manage` authorization (checked on the guardrail resource)
- `GuardrailStage` as preflight policy stage with per-guardrail `guardrail#apply` check
- Guardrail types: regex content filtering, topic restriction (system prompt injection in stage), token limits, prompt injection regex detection
- Bootstrap tuple seeding for gateway keys (workspace + owner), guardrails (workspace + admin), agents (workspace relation for blueprints + installs + interfaces)
- Compensation strategies for multi-system writes (Vault → DB → SpiceDB ordering with cleanup on failure)

### Out of Scope

- SA-owned gateway keys — `AGW-R6` deferred to Phase 9 (SA identity resolution from clientID → UUID needs design). User-owned keys only for first slice.
- Gateway key rotation — `AGW-R6` deferred to Phase 9 (revoke + re-create for now)
- Gateway key scopes — `AGW-R6` deferred to Phase 9 (full workspace access for now)
- Post-execution guardrail response filtering — `AGW-R6` deferred to Phase 9 (pre-execution only)
- ML-based injection detection — `AGW-R6` deferred to Phase 9 (regex heuristics for now)
- Gateway key rate limiting — not AGW-R6; separate operational concern (Phase 10)

## Requirements Carried Forward

| Requirement | Status After This Plan | Remaining Work | Next Phase/Doc |
|-------------|----------------------|----------------|----------------|
| `AGW-R5` | Extended — ReBAC spine now covers agents, guardrails, gateway keys | None for this plan's surfaces | Maintained |
| `AGW-R6` (gateway_key) | ~~Partial — user-owned management + enforcement~~ **Corrected 2026-08-23:** workspace-binding added (`4b9db19`); `gk_` auth path now wired (`8831115`, config-gated on `GATEWAY_KEY_HMAC_SECRET`) | SA-owned keys, rotation, fine-grained scopes | Phase 9 |
| `AGW-R6` (guardrail) | ~~Partial — pre-execution enforcement~~ **Corrected 2026-08-23:** enforcement was never wired; now live (`a7b0307`, `61e23a6`), per-principal `apply` gate removed, fail-closed | Post-execution response filtering, ML injection, drop vestigial `guardrail#apply` | Phase 9 |
| `AGW-R6` (agent) | Done — per-operation ReBAC enforcement | None | N/A |
| `AGW-R6` (integration_key budget) | Done — end-to-end wiring | None (requires `BUDGET_MULTI_SCOPE_ENABLED=true`) | N/A |
| `AGW-R6` (model, provider, deployment, tool, budget, gateway_endpoint) | Already done | None — verified in prior plans | N/A |
| `AGW-R12` | Maintained — narrow packages, composable stages | Continuous | Continuous |
| `AGW-R13` | Maintained — this section + deferred items name next phase | Continuous | Continuous |

## Approach

**Chosen:** HMAC-indexed user-owned gateway keys, extended policy.Request for guardrails, materialized-resource-only agent checks

**Why:**
- HMAC-SHA256 is deterministic and index-addressable (O(1) lookup). Argon2 requires O(N) scan — rejected.
- Extending `policy.Request` with `UserMessages`/`MaxTokens` keeps guardrails as composable policy stages while giving them content access. The runtime already has `CompletionParams` when constructing the request.
- Checking only materialized resources (blueprints + installs with tuples) avoids synthetic resource IDs that have no backing tuples. Workspace-level operations use `workspace#run_agents` (existing workspace permission).

**Alternatives considered:**
- Handler-level middleware for guardrails — rejected: loses composability and priority ordering that policy stages provide
- SA-owned gateway keys — deferred: resolving SA UUID from Keycloak clientID is unsolved without a DB table or Keycloak API call. User-owned keys cover the primary use case.
- Per-schedule/per-interface agent resources — deferred: would require materializing tuples for every nested resource. Schedules/interfaces inherit permissions from their parent install.

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:**
  - PAT auth: `internal/auth/middleware.go:50-86` — `cpat_` prefix, store lookup, principal context. Gateway keys follow same pattern with `gk_` prefix + HMAC lookup.
  - Policy stages: `internal/platform/aigateway/policy_stages.go:38-65` — `WorkspaceInvokeStage` (simplest example). Implement `policy.Stage`.
  - Vault client: `internal/platform/vault/vault.go:51-107` — `GetSecret`/`SetSecret` for KV2.
  - Bootstrap tuples: `internal/platform/aigateway/deployment_bootstrap.go:109-156` — query DB, check-before-write, batch write.
  - Budget tuple seeding: `internal/platform/aigateway/policy_stages.go:540-620` — `SeedBudgetTuples`.
  - Admin handler + audit: `internal/usage/handler.go:1050-1065` — `admin.AdminOnly` routes, `audit.LogEventWithDetail`.

- **Key files:**
  - `internal/auth/middleware.go` — auth chain. Insert gateway key between PAT (line 86) and OIDC (line 89).
  - `internal/auth/principal.go` — `PrincipalContext`. Add `GatewayKeyID` and `GatewayKeyWorkspaceID` fields.
  - `internal/auth/pat.go` — PAT reference pattern.
  - `pkg/aigateway/policy/policy.go` — `Request` struct. Add `UserMessages` and `MaxTokens` fields.
  - `pkg/aigateway/runtime/runtime.go:112` — constructs `policy.Request` from `CompletionParams`. Populate new fields here.
  - `internal/agents/handler.go:88` — `NewHandler(store, checker)` — checker available but unused.
  - `internal/agents/handler.go:816-864` — `RegisterRoutes()` — all route registrations.
  - `internal/agents/handler_interfaces.go` — interface CRUD.
  - `internal/agents/handler_runs.go` — run lifecycle (complete, fail, cancel).
  - `internal/agents/handler_schedules.go` — schedule CRUD (enable, disable).
  - `deploy/dev/spicedb/schema.zed` — `gateway_key`, `guardrail`, `agent` definitions.

- **Gotchas:**
  - **Vault failure model:** Validation uses DB HMAC hash only (no Vault). Creation needs Vault. Key auth works during Vault outage — only creation blocked.
  - **Gateway key auth requires `GATEWAY_KEY_HMAC_SECRET` env var** but NOT Vault at validation time. Vault is only needed for creation. Task 10 wiring must reflect this: key auth enabled when HMAC secret is set, key creation additionally requires Vault.
  - **`workspace#run_agents = manage + agent_runner`** in the schema. No generic "member" relation exists on workspace. Only owners/admins and explicitly-granted `agent_runner` subjects get `run_agents`. This means agent enforcement with default bootstrap tuples will deny non-admin users unless they have `agent_runner` granted. The feature flag (default OFF) protects against this.
  - **SA-owned keys deferred:** SA identity in the codebase uses Keycloak `clientID` (string), but `ServiceAccountID` on `PrincipalContext` is a UUID parsed from `identity.Subject`. There is no reliable clientID → UUID resolution without a Keycloak API call. Deferring to Phase 9.
  - **Owner column CHECK constraint:** `gateway_keys` must have exactly one owner (`owner_user_id` NOT NULL). SA support removed from first slice.
  - **Two budget tuple writers:** Both `SeedBudgetTuples` (policy_stages.go) and `Handler.seedBudgetTuples` (handler.go) need consumer grant for integration-key scope. Both must be patched.
  - **`SeedBudgetTuples` signature change:** Needs `ownerUserID *uuid.UUID` parameter for consumer grant. All callers (admin handler, bootstrap, gateway key create) must pass owner identity.

## Runtime Environment

- **Start command:** `go run cmd/server/main.go`
- **Port:** 8080 (HTTP)
- **Health check:** `GET /healthz`

## Assumptions

- Vault KV2 available at `VAULT_ADDR` — supported by `vault.go:12-28` — Tasks 2, 3 depend on this (creation only)
- `agent_blueprints` and `agent_installs` have `workspace_id` — supported by models — Task 6 depends on this
- SpiceDB `agent#run` = `manage + runner + workspace->run_agents` — supported by `schema.zed:131` — Tasks 6, 9 depend on this
- `workspace#run_agents` = `manage + agent_runner` — supported by `schema.zed:30` — Tasks 6, 9 depend on this (NOT all members by default)
- `BUDGET_MULTI_SCOPE_ENABLED` feature flag controls multi-scope budget enforcement — supported by `usage.go:31` — Task 5 depends on this
- `GATEWAY_KEY_HMAC_SECRET` env var available for HMAC-SHA256 hashing — Tasks 2, 4 depend on this
- Handler validates `X-Workspace-ID` against key's workspace: must match or be absent — Task 4 depends on this
- `gateway_key#manage = workspace->manage + owner` — supported by `schema.zed:100` — Tasks 3, 9 depend on this
- `guardrail#apply = manage` and `manage = workspace->manage + admin` — supported by `schema.zed:124-125` — Task 8 depends on this. `apply` requires `manage` — workspace admins and explicit guardrail admins can enable guardrails.

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Vault unavailability blocks key creation | Medium | Medium | Fail-closed for creation only. Validation uses DB HMAC (no Vault). Keys work during Vault outage. |
| Agent enforcement denies non-admin users | High | High | Feature flag `AGENT_REBAC_ENABLED` default OFF. With flag off, all operations permitted. When enabling, admins must grant `agent_runner` to workspace members. |
| Key revocation window (up to 30s) | Low | Medium | HMAC cache TTL max 30s. Revoked key valid for up to 30s. Same trade-off as budget enforcement. |
| Multi-system write failures (Vault/DB/SpiceDB) | Medium | Medium | Ordered writes with compensation: SpiceDB first → Vault → DB. If DB fails, delete SpiceDB tuples + Vault secret. |
| Guardrail regex performance | Low | Medium | Rules cached 30s TTL. Compiled regexes cached. Max 50 per workspace. Short-circuit on first block. |

## Goal Verification

### Truths

1. Gateway keys created via ReBAC-authorized API (`gateway_key#manage`), secret stored in Vault, plaintext shown once
2. `Bearer gk_<key>` resolves to correct principal + workspace + key ID via HMAC (O(1), no workspace pre-knowledge)
3. Gateway key workspace validated against `X-Workspace-ID` header (must match or absent)
4. Gateway key requests have `GatewayContext.IntegrationKeyID` populated; `integration_key` budget enforcement works when `BUDGET_MULTI_SCOPE_ENABLED=true`
5. `budget#consumer` grant written for key owner (authorizes the actual requester, not just workspace)
6. Agent create/update/delete blueprints/installs require `agent#manage` on the resource (403 without)
7. Agent run/start/cancel/complete/fail require `agent#run` on the install (403 without)
8. Agent get/list operations require `workspace#run_agents` on the workspace (403 without)
9. Creating an agent blueprint/install writes SpiceDB tuples; deleting removes them
10. Guardrail CRUD authorized via `guardrail#manage` (not just AdminOnly)
11. Requests matching a content filter guardrail are blocked pre-execution, only when `guardrail#apply` permits that guardrail
12. `AGENT_REBAC_ENABLED=false` preserves current no-auth agent behavior
13. Interface/schedule operations inherit permissions from parent install/blueprint

### Artifacts

1. `internal/platform/db/migrations/000051_gateway_keys_and_guardrails.up.sql`
2. `internal/auth/gateway_key.go` — HMAC-indexed key store
3. `internal/auth/gateway_key_test.go`
4. `internal/auth/middleware.go` — modified for `gk_` prefix + workspace binding
5. `internal/auth/principal.go` — modified: `GatewayKeyID`, `GatewayKeyWorkspaceID`
6. `pkg/aigateway/policy/policy.go` — modified: `UserMessages`, `MaxTokens` on Request
7. `pkg/aigateway/runtime/runtime.go` — modified: populate new Request fields
8. `internal/agents/handler.go` — modified: ReBAC checks + tuple lifecycle
9. `internal/agents/handler_interfaces.go` — modified: ReBAC checks
10. `internal/agents/handler_runs.go` — modified: ReBAC checks
11. `internal/agents/handler_schedules.go` — modified: ReBAC checks
12. `internal/platform/aigateway/guardrail_store.go`
13. `internal/platform/aigateway/guardrail_stage.go`
14. `internal/usage/handler_gateway_key.go`
15. `internal/usage/handler_guardrail.go`
16. `internal/platform/aigateway/deployment_bootstrap.go` — expanded
17. `internal/platform/aigateway/policy_stages.go` — `SeedBudgetTuples` signature extended
18. `internal/usage/handler.go` — `seedBudgetTuples` signature extended

## Progress Tracking

- [x] Task 1: DB migration — gateway_keys and guardrails tables
- [x] Task 2: Gateway key store (HMAC-indexed, Vault-backed)
- [x] Task 3: Gateway key CRUD API (ReBAC-authorized)
- [x] Task 4: Auth middleware — gateway key extraction + workspace binding ✅ wired 2026-08-23 (`8831115`, config-gated) — see Correction (2026-08-23)
- [x] Task 5: Integration-key budget wiring + tuple fix ⚠️ handler-side workspace-binding validation was missing; added `4b9db19` — see Correction (2026-08-23)
- [x] Task 6: Agent per-operation ReBAC enforcement + tuple lifecycle
- [x] Task 7: Extend policy.Request for content inspection
- [x] Task 8: Guardrail store and CRUD API (ReBAC-authorized) ⚠️ CRUD store never wired; fixed `a7b0307` — see Correction (2026-08-23)
- [x] Task 9: GuardrailStage policy enforcement ⚠️ never wired into pipeline + inverted `apply`; fixed `a7b0307` — see Correction (2026-08-23)
- [x] Task 10: Bootstrap tuple seeding
- [x] Task 11: Feature flag wiring and integration tests ✅ guardrail + gateway-key wiring completed 2026-08-23 (`a7b0307`, `8831115`) — see Correction (2026-08-23)

**Total Tasks:** 11 | **Completed:** 11 | **Remaining:** 0

## Implementation Tasks

### Task 1: DB Migration — Gateway Keys and Guardrails Tables

**Objective:** Create both tables with proper constraints.

**Dependencies:** None

**Files:**

- Create: `internal/platform/db/migrations/000051_gateway_keys_and_guardrails.up.sql`
- Create: `internal/platform/db/migrations/000051_gateway_keys_and_guardrails.down.sql`

**Key Decisions / Notes:**

- **gateway_keys table:**
  ```sql
  CREATE TABLE gateway_keys (
      id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
      workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
      name TEXT NOT NULL,
      description TEXT,
      hmac_hash BYTEA NOT NULL,              -- HMAC-SHA256 (deterministic, index-addressable)
      vault_path TEXT NOT NULL,               -- Vault KV2 path for plaintext
      owner_user_id UUID NOT NULL REFERENCES users(id),  -- user-owned only (SA deferred)
      enabled BOOLEAN NOT NULL DEFAULT true,
      created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
      last_used_at TIMESTAMPTZ,
      expires_at TIMESTAMPTZ
  );
  CREATE UNIQUE INDEX idx_gateway_keys_hmac ON gateway_keys (hmac_hash);
  CREATE INDEX idx_gateway_keys_workspace ON gateway_keys (workspace_id) WHERE enabled = true;
  ```
  - `owner_user_id` is NOT NULL — SA-owned keys deferred to Phase 9
  - `hmac_hash` unique index enables O(1) lookup

- **guardrails table:**
  ```sql
  CREATE TABLE guardrails (
      id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
      workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
      name TEXT NOT NULL,
      description TEXT,
      rule_type TEXT NOT NULL,
      config JSONB NOT NULL,
      action TEXT NOT NULL DEFAULT 'block',
      priority INT NOT NULL DEFAULT 100,
      enabled BOOLEAN NOT NULL DEFAULT true,
      created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
      updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
  );
  CREATE INDEX idx_guardrails_workspace ON guardrails (workspace_id, priority) WHERE enabled = true;
  ```

**Definition of Done:**

- [ ] Both tables created with all constraints
- [ ] `owner_user_id` is NOT NULL (no SA-owned keys)
- [ ] `hmac_hash` has unique index
- [ ] Down migration drops both tables

**Verify:**

- `go build -o /dev/null ./cmd/server`

---

### Task 2: Gateway Key Store (HMAC-Indexed, Vault-Backed)

**Objective:** HMAC-SHA256 key store with Vault storage and DB lookup.

**Dependencies:** Task 1

**Files:**

- Create: `internal/auth/gateway_key.go`
- Create: `internal/auth/gateway_key_test.go`

**Key Decisions / Notes:**

- Key format: `gk_<base64url-encoded-32-bytes>`
- HMAC-SHA256 with `GATEWAY_KEY_HMAC_SECRET` env var → deterministic hash → DB unique index → O(1) lookup
- Vault path: `secret/data/gateway-keys/<key-uuid>`
- `Create`: generate key → HMAC hash → write Vault → write DB → return plaintext. If DB write fails, delete Vault secret (compensation).
- `ValidateKey`: HMAC plaintext → query DB by hash (O(1)) → return `GatewayKey` with workspace_id, owner_user_id. No Vault needed.
- Cache: validated key metadata cached 30s TTL. Revocation window: up to 30s.
- `IsGatewayKey(token) bool` — `gk_` prefix check
- `Revoke`: set `enabled=false`, delete Vault secret

**Definition of Done:**

- [ ] Create: Vault → DB, compensation on DB failure
- [ ] ValidateKey: HMAC → DB index lookup (O(1), no Vault)
- [ ] Revoke: disable + Vault delete
- [ ] Cache 30s TTL
- [ ] Tests: create, validate, revoke, expired, Vault failure, cache

**Verify:**

- `go test ./internal/auth/... -run TestGatewayKey -v`

---

### Task 3: Gateway Key CRUD API (ReBAC-Authorized)

**Objective:** Admin endpoints authorized via `gateway_key#manage` on the resource.

**Dependencies:** Task 2

**Files:**

- Create: `internal/usage/handler_gateway_key.go`
- Create: `internal/usage/handler_gateway_key_test.go`
- Modify: `internal/usage/handler.go` (add routes)

**Key Decisions / Notes:**

- **Authorization per endpoint:**
  - Create: check `gateway_key#manage` on `gateway_key:<workspace_id>` (workspace-level). The schema resolves this via `workspace->manage + owner`.
  - List: same workspace-level check
  - Revoke: check `gateway_key#manage` on `gateway_key:<key_id>` (resource-level, owner can manage their own key)
- **SpiceDB tuple lifecycle:**
  - Create: write `gateway_key#workspace@workspace:<ws_id>` and `gateway_key#owner@user:<owner_id>` for `gateway_key:<key_id>`
  - Also seed budget tuple: call `SeedBudgetTuples(ctx, checker, "integration_key", keyID, &workspaceID, &ownerUserID)` — new signature with `ownerUserID` for consumer grant
  - Revoke: delete all gateway_key and budget tuples
  - Write order: SpiceDB → Vault → DB. Compensation: if Vault or DB fails, delete SpiceDB tuples.
- **Patch both tuple writers:** Update `SeedBudgetTuples` signature in `policy_stages.go` to accept `ownerUserID *uuid.UUID`. When scope is `integration_key` and `ownerUserID` is provided, also write `budget#consumer@user:<owner_id>`. Update `Handler.seedBudgetTuples` in `handler.go` to match.
- **Audit logging:** `admin.gateway_key.create`, `admin.gateway_key.revoke`

**Definition of Done:**

- [ ] CRUD endpoints with ReBAC `gateway_key#manage` authorization
- [ ] SpiceDB tuples + budget consumer grant on create
- [ ] Tuple + Vault cleanup on revoke
- [ ] Both `SeedBudgetTuples` functions updated with `ownerUserID` parameter
- [ ] Compensation on multi-system write failure
- [ ] Tests: create, list, revoke, unauthorized (403), budget tuple verification

**Verify:**

- `go test ./internal/usage/... -run TestGatewayKey -v`

---

### Task 4: Auth Middleware — Gateway Key Extraction + Workspace Binding

**Objective:** Detect `gk_` Bearer tokens, validate, set principal + workspace on context.

**Dependencies:** Task 2

**Files:**

- Modify: `internal/auth/middleware.go`
- Modify: `internal/auth/principal.go`
- Modify: `internal/auth/middleware_test.go`

**Key Decisions / Notes:**

- **New auth method:** `AuthMethodGatewayKey AuthMethod = "gateway_key"`
- **New PrincipalContext fields:** `GatewayKeyID *uuid.UUID`, `GatewayKeyWorkspaceID *uuid.UUID`
- **Insertion point:** After PAT check (line 86), before OIDC (line 89)
- **Principal resolution:** Look up owner_user_id → query users table → set `PrincipalUser`
- **Workspace binding:** Set `GatewayKeyWorkspaceID` from key's workspace_id. Handler validates:
  - If `X-Workspace-ID` absent: use key's workspace (auto-bind)
  - If `X-Workspace-ID` present: must match key's workspace (mismatch → 403)
  - Validation happens in `internal/openaicompat/handler.go` where `X-Workspace-ID` is parsed
- **Middleware constructor:** `Middleware(sessions, users, authProvider, patStore, gatewayKeyStore)` — gatewayKeyStore optional
- **`UpdateLastUsed`:** async goroutine on successful validation

**Definition of Done:**

- [ ] `gk_` tokens validated via HMAC
- [ ] PrincipalContext includes GatewayKeyID + GatewayKeyWorkspaceID
- [ ] Non-gk_ tokens pass through to OIDC
- [ ] Workspace header validated against key's workspace (match or absent)
- [ ] Expired/disabled keys → 401
- [ ] Tests: valid key, expired, disabled, workspace match, workspace mismatch (403), passthrough

**Verify:**

- `go test ./internal/auth/... -run TestMiddleware -v`

---

### Task 5: Integration-Key Budget Wiring + Tuple Fix

**Objective:** Populate `GatewayContext.IntegrationKeyID` and fix both budget tuple writers for integration-key consumer grants.

**Dependencies:** Task 4, Task 3 (for SeedBudgetTuples signature change)

**Files:**

- Modify: `internal/openaicompat/context.go`
- Modify: `internal/openaicompat/handler.go` (workspace validation for gateway key auth)

**Key Decisions / Notes:**

- **IntegrationKeyID wiring:** In `buildGatewayContext()`, extract `GatewayKeyID` from `PrincipalContext` → set as `IntegrationKeyID`
- **Workspace binding validation:** In handler, after parsing `X-Workspace-ID`, check `PrincipalContext.GatewayKeyWorkspaceID`:
  ```go
  if principal.GatewayKeyWorkspaceID != nil {
      if workspaceID == nil {
          workspaceID = principal.GatewayKeyWorkspaceID // auto-bind
      } else if *workspaceID != *principal.GatewayKeyWorkspaceID {
          return 403, "WORKSPACE_MISMATCH", "gateway key is bound to a different workspace"
      }
  }
  ```
- **Prerequisite documented:** `BUDGET_MULTI_SCOPE_ENABLED=true` required for budget enforcement. This plan does NOT change the default.
- **Both tuple writers already patched in Task 3** — `SeedBudgetTuples` (policy_stages.go) and `Handler.seedBudgetTuples` (handler.go) both write consumer grant for `integration_key` scope when `ownerUserID` is provided.

**Definition of Done:**

- [ ] `IntegrationKeyID` populated from gateway key
- [ ] Workspace auto-binding (header absent → use key's workspace)
- [ ] Workspace mismatch → 403
- [ ] Non-gateway-key requests unaffected
- [ ] Tests: key ID extraction, auto-bind, mismatch rejection

**Verify:**

- `go test ./internal/openaicompat/... -run TestBuildGatewayContext -v`

---

### Task 6: Agent Per-Operation ReBAC Enforcement + Tuple Lifecycle

**Objective:** Add ReBAC checks to all agent handler operations, checking only materialized resources. Write/delete tuples alongside CRUD.

**Dependencies:** None (agent handler already has `rebac.Checker`)

**Files:**

- Modify: `internal/agents/handler.go`
- Modify: `internal/agents/handler_interfaces.go`
- Modify: `internal/agents/handler_runs.go`
- Modify: `internal/agents/handler_schedules.go`
- Modify: `internal/agents/handler_test.go`

**Key Decisions / Notes:**

- **Permission matrix — materialized resources only:**
  | Operation | Permission | Resource | Notes |
  |-----------|------------|----------|-------|
  | Create blueprint | `workspace#run_agents` | `workspace:<ws_id>` | Workspace-level (no blueprint yet) |
  | Update/Delete blueprint | `agent#manage` | `agent:<blueprint_id>` | Materialized tuple |
  | Get/List blueprints | `workspace#run_agents` | `workspace:<ws_id>` | Workspace-level |
  | Create version | `agent#manage` | `agent:<blueprint_id>` | Parent blueprint |
  | List versions | `agent#view` | `agent:<blueprint_id>` | Parent blueprint |
  | Create install | `agent#manage` | `agent:<blueprint_id>` | Parent blueprint |
  | Update/Delete install | `agent#manage` | `agent:<install_id>` | Materialized tuple |
  | Update install version | `agent#manage` | `agent:<install_id>` | Materialized tuple |
  | Get/List installs | `workspace#run_agents` | `workspace:<ws_id>` | Workspace-level |
  | Create run | `agent#run` | `agent:<install_id>` | Parent install |
  | Start/Complete/Fail/Cancel run | `agent#run` | `agent:<install_id>` (via run lookup) | Resolve run → install |
  | Get/List runs | `workspace#run_agents` | `workspace:<ws_id>` | Workspace-level |
  | Create interface | `workspace#run_agents` | `workspace:<ws_id>` | Workspace-level |
  | Update/Delete interface | `agent#manage` | `agent:<install_id>` | Parent install (via interface lookup) |
  | Get/List interfaces | `workspace#run_agents` | `workspace:<ws_id>` | Workspace-level |
  | Create schedule | `agent#manage` | `agent:<install_id>` | Parent install |
  | Update/Delete/Enable/Disable schedule | `agent#manage` | `agent:<install_id>` (via schedule lookup) | Resolve schedule → install |
  | Get/List schedules | `workspace#run_agents` | `workspace:<ws_id>` | Workspace-level |

- **Key insight:** List/Get operations and create (for top-level resources) check `workspace#run_agents` on the workspace — a permission that already exists and is resolved via `manage + agent_runner` in the schema. Resource-specific operations (update, delete, run) check `agent#manage` or `agent#run` on the specific resource (blueprint or install).

- **Interfaces and schedules inherit from parent install:** No separate agent tuples for interfaces/schedules. Operations on them check the parent install's permissions.

- **Runs resolve to install:** Run lifecycle operations (start, complete, fail, cancel) look up the run's install_id and check `agent#run` on that install.

- **Tuple lifecycle on CRUD:**
  - `HandleCreateBlueprint`: after DB insert, write `agent#workspace@workspace:<ws_id>` for `agent:<blueprint_id>`
  - `HandleDeleteBlueprint`: before DB delete, delete all tuples for `agent:<blueprint_id>`
  - `HandleCreateInstall`: after DB insert, write `agent#workspace@workspace:<ws_id>` for `agent:<install_id>`
  - `HandleDeleteInstall`: before DB delete, delete all tuples for `agent:<install_id>`

- **Feature flag:** `agentRebacEnabled bool` on `Handler`. Default OFF.

**Definition of Done:**

- [ ] All Handle* methods check appropriate permission per matrix above
- [ ] Tuple writes on blueprint/install create
- [ ] Tuple deletes on blueprint/install delete
- [ ] Interfaces/schedules/runs inherit from parent install
- [ ] Feature flag off → all permitted + no tuple writes
- [ ] Tests: manage/run/view allowed/denied, tuple lifecycle, flag regression, interface/schedule inheritance

**Verify:**

- `go test ./internal/agents/... -run TestHandle -v`

---

### Task 7: Extend policy.Request for Content Inspection

**Objective:** Add `UserMessages` and `MaxTokens` fields to `policy.Request` and populate them from runtime.

**Dependencies:** None

**Files:**

- Modify: `pkg/aigateway/policy/policy.go` (add fields to `Request`)
- Modify: `pkg/aigateway/runtime/runtime.go` (populate fields from `CompletionParams`)
- Modify: `pkg/aigateway/runtime/runtime_test.go`

**Key Decisions / Notes:**

- **New fields on `policy.Request`:**
  ```go
  UserMessages []string // extracted user message contents for content inspection
  MaxTokens    *int     // requested max_tokens (nil if not specified)
  ```
- **Runtime population at `runtime.go:112`:** Extract user messages from `params.Messages` (filter to role=user), set `MaxTokens` from `params.MaxTokens`
- **Backward compatible:** Existing stages ignore these fields. Only `GuardrailStage` (Task 9) uses them.
- **Topic restriction support:** `GuardrailStage` can modify `policyReq.SystemPrompt` (new field) which the runtime injects before execution. Or simpler: add `SystemPromptOverride *string` to Request that the runtime prepends to messages if set.

Actually, simpler approach: `GuardrailStage` doesn't modify the request. Topic restriction guardrails check if the user messages match the allowed topics list. If they don't, the guardrail blocks. System prompt injection for topic steering is a separate concern — the guardrail just enforces.

**Definition of Done:**

- [ ] `UserMessages` and `MaxTokens` fields on `policy.Request`
- [ ] Runtime extracts user messages from `CompletionParams.Messages`
- [ ] Runtime sets `MaxTokens` from `CompletionParams.MaxTokens`
- [ ] Existing tests pass (backward compat)
- [ ] Tests verify fields populated correctly

**Verify:**

- `go test ./pkg/aigateway/runtime/... -v`
- `go test ./pkg/aigateway/policy/... -v`

---

### Task 8: Guardrail Store and CRUD API (ReBAC-Authorized)

**Objective:** Guardrail persistence and ReBAC-authorized admin endpoints.

**Dependencies:** Task 1

**Files:**

- Create: `internal/platform/aigateway/guardrail_store.go`
- Create: `internal/platform/aigateway/guardrail_store_test.go`
- Create: `internal/usage/handler_guardrail.go`
- Create: `internal/usage/handler_guardrail_test.go`

**Key Decisions / Notes:**

- **Authorization:** Check `guardrail#manage` on `guardrail:<guardrail_id>` (resource-level for update/delete) or `workspace#manage` for create/list (workspace-level).
  - `guardrail#manage = workspace->manage + admin` — workspace admins and explicit guardrail admins.
- **Endpoints:** POST/GET/PUT/DELETE `/admin/guardrails`
- **Config validation:** Per rule_type (same as before — regex validity, allowed_topics array, token limits, sensitivity)
- **Max 50 guardrails per workspace**
- **SpiceDB tuple lifecycle:**
  - Create: write `guardrail#workspace@workspace:<ws_id>` AND `guardrail#admin@workspace:<ws_id>` for `guardrail:<guardrail_id>`. Both relations needed — `workspace` for `apply` permission arrow, `admin` for `manage`.
  - Delete: delete all tuples. Fail-closed.
  - Consistent between CRUD and bootstrap (both write workspace + admin).
- **Audit logging**

**Definition of Done:**

- [ ] CRUD for all rule types with validation
- [ ] ReBAC authorization on all endpoints
- [ ] SpiceDB tuples (workspace + admin) consistent between CRUD and bootstrap
- [ ] Max 50 per workspace
- [ ] Tests: CRUD, validation, 403, workspace limit

**Verify:**

- `go test ./internal/usage/... -run TestHandleGuardrail -v`

---

### Task 9: GuardrailStage Policy Enforcement

**Objective:** Preflight policy stage evaluating per-guardrail rules with `guardrail#apply` check.

**Dependencies:** Tasks 7, 8

**Files:**

- Create: `internal/platform/aigateway/guardrail_stage.go`
- Create: `internal/platform/aigateway/guardrail_stage_test.go`
- Modify: `pkg/aigateway/core/errors.go` (add `ErrGuardrailViolation`)

**Key Decisions / Notes:**

- Implements `policy.Stage`
- **Per-guardrail evaluation:**
  1. No workspace → skip
  2. Fetch enabled guardrails for workspace (cached 30s, sorted by priority)
  3. For each guardrail: check `guardrail#apply` on `guardrail:<id>` → if denied, skip
  4. Evaluate rule against `req.UserMessages` / `req.MaxTokens`
  5. First `block` match → `ErrGuardrailViolation`

- **Rule evaluation:**
  - `content_filter`: regex match on user messages
  - `topic_restriction`: check user messages against allowed topics list (keyword match, no system prompt injection)
  - `token_limit`: check `req.MaxTokens` against configured limits
  - `injection_detection`: regex patterns at sensitivity levels (low/medium/high)

- **Cache:** Per-workspace, 30s TTL, compiled regexes cached

**Definition of Done:**

- [ ] Each rule type evaluated correctly
- [ ] Per-guardrail `guardrail#apply` check (denied = skipped)
- [ ] Priority ordering, first block wins
- [ ] Cached with compiled regexes
- [ ] Warn/log actions (non-blocking) work correctly
- [ ] Tests: each rule type, priority, apply denied, cache, warn/log

**Verify:**

- `go test ./internal/platform/aigateway/... -run TestGuardrailStage -v`

---

### Task 10: Bootstrap Tuple Seeding

**Objective:** Seed tuples for existing gateway keys, guardrails, agents (blueprints + installs + interfaces).

**Dependencies:** Tasks 1, 6, 8

**Files:**

- Modify: `internal/platform/aigateway/deployment_bootstrap.go`
- Modify: `internal/platform/aigateway/deployment_bootstrap_test.go`

**Key Decisions / Notes:**

- **Gateway keys:** workspace + owner tuples for enabled keys
- **Guardrails:** workspace + admin tuples (consistent with Task 8 CRUD)
- **Agents:** `agent#workspace@workspace:<ws_id>` for each blueprint, install, AND interface (all three have workspace_id). No `runner@user:*` wildcard. Run access governed by `workspace->run_agents` arrow.
- **Check-before-write** for all three
- **Fail-closed:** errors logged, don't block startup (missing tuples = denied = safe)

**Definition of Done:**

- [ ] Gateway key tuples seeded (workspace + owner)
- [ ] Guardrail tuples seeded (workspace + admin)
- [ ] Agent tuples seeded for blueprints, installs, AND interfaces (all three)
- [ ] No wildcard grants
- [ ] Tests: each bootstrap function

**Verify:**

- `go test ./internal/platform/aigateway/... -run TestEnsure -v`

---

### Task 11: Feature Flag Wiring and Integration Tests

**Objective:** Wire all components and verify end-to-end.

**Dependencies:** Tasks 1-10

**Files:**

- Modify: `cmd/server/main.go`
- Modify: `internal/openaicompat/handler.go` (map `ErrGuardrailViolation`)
- Create: `test/integration/gateway_governance_test.go`

**Key Decisions / Notes:**

- **Flags:**
  - `AGENT_REBAC_ENABLED` (default `"false"`)
  - `GUARDRAIL_ENABLED` (default `"true"`)
  - `GATEWAY_KEY_HMAC_SECRET` (required for key auth — if not set, key auth disabled)
  - Key auth enabled when HMAC secret set. Key CREATION additionally requires Vault. Validation is HMAC-only (works without Vault).
- **Error mapping:** `ErrGuardrailViolation` → 403 `GUARDRAIL_VIOLATION`
- **Integration tests:**
  - Gateway key: create → auth → verify workspace + key ID
  - Gateway key: workspace mismatch → 403
  - Agent: flag on → denied without tuple → allowed after
  - Agent: flag off → all permitted
  - Guardrail: content filter → blocked
  - Guardrail: `apply` denied → guardrail skipped
  - Budget: gateway key → integration_key budget check (with multi-scope enabled)

**Definition of Done:**

- [ ] All components wired correctly
- [ ] Key auth: HMAC secret enables auth, Vault enables creation
- [ ] Agent flag regression
- [ ] Guardrail blocking + apply permission
- [ ] Integration tests pass
- [ ] `go vet ./...` and `go test ./...` clean

**Verify:**

- `go test ./test/integration/... -run TestGatewayGovernance -v`
- `go test ./... -count=1`

## Open Questions

1. **Agent `agent_runner` grants:** With `AGENT_REBAC_ENABLED=true`, only workspace owners/admins and explicitly-granted `agent_runner` subjects can run agents. Should bootstrap automatically grant `agent_runner` to all existing workspace members, or should admins do this manually after enabling the flag? (Current plan: manual — flag is OFF by default, admin enables and grants as needed.)

### Deferred Ideas

- **SA-owned gateway keys** (`AGW-R6`, Phase 9) — needs clientID → UUID resolution from Keycloak or a service_accounts DB table
- **Gateway key rotation** (`AGW-R6`, Phase 9) — atomic rotation with grace period
- **Gateway key scopes** (`AGW-R6`, Phase 9) — fine-grained (specific models, endpoints)
- **Post-execution guardrails** (`AGW-R6`, Phase 9) — response content filtering via PostRouteStage
- **ML injection detection** (`AGW-R6`, Phase 9) — embedding similarity or fine-tuned classifier
- **Gateway key rate limiting** (Phase 10) — per-key request rate caps
