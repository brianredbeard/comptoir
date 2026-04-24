# Integration Test Debt Implementation Plan

Created: 2026-04-23
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 2
Worktree: No
Type: Feature

## Summary

**Goal:** Close 4 integration test gaps inherited from principal normalization and authorization hardening: (1) middleware bearer token full-chain tests, (2) migration 000044 service-account creates against real pgx, (3) authz-layer integration tests against real SpiceDB, (4) MCP create handler compensation path with real DB + SpiceDB.

**Architecture:** Middleware chain tests live in `internal/auth/` as regular unit tests (requires extracting interfaces to decouple from concrete types + changing the middleware injection seam). Database and SpiceDB tests live in `test/integration/` with `//go:build integration`, following existing patterns.

**Tech Stack:** Go, pgx/v5, SpiceDB (authzed-go), `//go:build integration` tag

## Scope

### In Scope

- Middleware bearer token full-chain tests for all 4 auth paths (PAT, OIDC user, OIDC service account, fallback)
- Interface extractions: `UserStoreInterface`, `PATStoreInterface`, `ExtendedValidator`
- Middleware injection seam change: accept `Provider` instead of `*OIDCProvider` to enable mock injection
- Migration 000044 INSERT tests with NULL created_by/owner_id against real PostgreSQL
- Authz-layer integration: `PrincipalContext` → `MapPrincipalToSubject` → `RequirePermission` → real SpiceDB (does NOT test middleware→handler chain)
- MCP create handler compensation: real DB create + SpiceDB write failure → verify handler calls `DeleteWithWorkspace` and no residual state remains

### Out of Scope

- Session cookie auth path tests (already covered in `middleware_test.go:50`)
- Schema validation tests (already in `test/integration/spicedb_test.go`)
- Full middleware→handler→authz httptest chain (would require running server with all dependencies — separate effort)
- E2E browser tests
- Prompt CRUD integration tests

## Approach

**Chosen:** Split by infrastructure requirement — mocked middleware tests in `internal/auth/`, real-infrastructure tests in `test/integration/`.

**Why:** Middleware chain tests don't need a real database — mocking the interfaces is sufficient and means these tests run in `go test ./...` without infrastructure. Database and SpiceDB tests require running services and are correctly gated behind `//go:build integration`.

**Alternatives considered:**
- *All tests in test/integration/* — rejected because middleware chain tests don't need real infrastructure and should run in CI without special setup.
- *Testcontainers for all* — rejected because dev services already run via `deploy/dev/scripts/dev-up.sh` and the `test/integration/` pattern is established.

## Context for Implementer

- **Existing integration pattern:** `test/integration/integration_test.go` — `TestMain` loads config from env vars (defaults to localhost), `Config.dbConnString()` builds connection string. SpiceDB client via `newSpiceDBClient(t)` in `spicedb_test.go:19`.
- **Existing SpiceDB rebac tests:** `internal/rebac/client_integration_test.go` — write/check/delete lifecycle test. Uses `//go:build integration`.
- **Middleware injection seam:** `Middleware(sessions SessionStoreInterface, users *UserStore, oidc *OIDCProvider, patStore *PATStore)` — accepts concrete `*OIDCProvider`, wraps it into `*OIDCAuthProvider` at line 18, then casts back at line 96. **This must change:** accept `Provider` (already defined interface) instead of `*OIDCProvider`. Remove the internal `NewOIDCAuthProvider(oidc)` wrapping. Callers pass the already-wrapped `OIDCAuthProvider`. Then at line 96, cast to `ExtendedValidator` interface.
- **UserStore methods used by middleware:** `GetBySub(ctx, sub)`, `GetByID(ctx, id)`, `UpsertFromOIDC(ctx, sub, email, displayName)`.
- **PATStore.ValidateToken:** `ValidateToken(ctx, tokenStr) (uuid.UUID, []string, error)`.
- **OIDCAuthProvider.ValidateBearerTokenExtended:** (at `internal/auth/oidc.go:194`) returns `*BearerIdentity` with `IsServiceAccount`, `Subject`, `ClientID`, `Email`, `Groups`. Note: this is on `OIDCAuthProvider`, not `OIDCProvider`.
- **Migration 000044 tables:** `workspaces.owner_id`, `agent_blueprints.created_by`, `agent_blueprint_versions.created_by`, `agent_installs.created_by`, `agent_schedules.created_by` — all made nullable.
- **MCP create compensation:** handler at `internal/mcpctrl/handler.go` calls `store.CreateWithWorkspace` (DB tx), then `checker.WriteRelationships` (SpiceDB). On SpiceDB failure, calls `store.DeleteWithWorkspace` (compensation). Test must exercise this handler path with real DB + a checker that fails on WriteRelationships.
- **SpiceDB schema:** `mcp_server.invoke = workspace->use_tools + manage + invoker` — testing invoke permission requires a workspace-side `use_tools` grant in addition to the `mcp_server:workspace` relation.

## Assumptions

- Dev services (PostgreSQL, SpiceDB) are running via `deploy/dev/scripts/dev-up.sh` when integration tests execute — supported by `test/integration/integration_test.go` config defaults — Tasks 2, 3, 4 depend on this
- All migrations up to 000045 have been applied on the dev database — supported by `dev-up.sh` running migrations — Task 2 depends on this
- `OIDCAuthProvider` (not `OIDCProvider`) implements `ValidateBearerTokenExtended` — supported by `internal/auth/oidc.go:194` — Task 1 depends on this
- Callers of `Middleware()` in `cmd/server/main.go` already construct `OIDCAuthProvider` or can be updated to pass it as `Provider` — Task 1 depends on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Middleware signature change breaks callers | Medium | Medium | All callers pass the same concrete types that satisfy the new interfaces; update `cmd/server/main.go` to pass `NewOIDCAuthProvider(oidcProvider)` instead of `oidcProvider` |
| Integration tests flaky due to shared dev DB state | Medium | Low | Each test uses unique IDs (uuid.New()), cleans up after itself, runs in isolated transactions where possible |
| SpiceDB state pollution between tests | Low | Medium | Each test writes unique resource/subject IDs and cleans up via DELETE relationships |
| MCP compensation test needs both real DB and real SpiceDB | Medium | Medium | Test uses httptest handler with real pgxpool and a wrapper checker that injects SpiceDB write failures |

## Goal Verification

### Truths

1. Middleware bearer token test covers all 4 paths (PAT, OIDC user, OIDC service account, fallback) and verifies PrincipalFromContext + AccessTokenFromContext
2. `go test ./internal/auth/ -v` passes including new chain tests (no build tag needed)
3. Migration 000044 test proves INSERT with NULL created_by succeeds for all 5 tables
4. Authz-layer test drives service-account and user principals through RequirePermission against real SpiceDB
5. MCP create handler test writes dual SpiceDB relations and verifies both via CheckPermission
6. MCP compensation test exercises the actual handler path: DB create succeeds → SpiceDB write fails → handler calls DeleteWithWorkspace → no residual DB rows or SpiceDB relations

### Artifacts

1. `internal/auth/middleware.go` — interfaces extracted, injection seam changed to accept `Provider`
2. `internal/auth/user.go` — `UserStoreInterface`
3. `internal/auth/pat.go` — `PATStoreInterface`
4. `internal/auth/oidc.go` — `ExtendedValidator` interface
5. `internal/auth/middleware_test.go` — full-chain bearer token tests
6. `test/integration/migration_044_test.go` — NULL created_by INSERT tests
7. `test/integration/authz_flow_test.go` — authz-layer integration with real SpiceDB
8. `test/integration/mcp_create_test.go` — handler-level dual-write + compensation with real DB + SpiceDB

## Progress Tracking

- [x] Task 1: Middleware bearer token full-chain tests
- [x] Task 2: Migration 000044 service-account creates
- [x] Task 3: Authz-layer integration test
- [x] Task 4: MCP create handler compensation test

**Total Tasks:** 4 | **Completed:** 4 | **Remaining:** 0

## Implementation Tasks

### Task 1: Middleware Bearer Token Full-Chain Tests

**Objective:** Change the middleware injection seam to accept interfaces instead of concrete types, extract `UserStoreInterface`, `PATStoreInterface`, and `ExtendedValidator` interfaces, and write full-chain middleware tests for all 4 bearer token auth paths (testing the primary OIDC code path via `ExtendedValidator`, not the fallback).
**Dependencies:** None

**Files:**

- Modify: `internal/auth/middleware.go` — change parameter `*OIDCProvider` → `Provider`, change `*UserStore` → `UserStoreInterface`, change `*PATStore` → `PATStoreInterface`. Remove internal `NewOIDCAuthProvider(oidc)` wrapping. Change `*OIDCAuthProvider` cast at line 96 to `ExtendedValidator` interface cast.
- Modify: `internal/auth/user.go` — add `UserStoreInterface` with `GetByID`, `GetBySub`, `UpsertFromOIDC`
- Modify: `internal/auth/pat.go` — add `PATStoreInterface` with `ValidateToken`
- Modify: `internal/auth/oidc.go` — add `ExtendedValidator` interface with `ValidateBearerTokenExtended`
- Modify: `internal/auth/middleware_test.go` — add full-chain tests with mock stores
- Modify: `cmd/server/main.go` — update Middleware() call to pass `NewOIDCAuthProvider(oidcProvider)` instead of raw `oidcProvider`, and pass concrete `*UserStore`/`*PATStore` (which satisfy the new interfaces)

**Key Decisions / Notes:**

- **Injection seam change (critical):** The current middleware accepts `*OIDCProvider` and wraps it internally: `authProvider = NewOIDCAuthProvider(oidc)`. This means mocks can't be injected into the live OIDC branch. Fix: accept `Provider` directly. Callers construct and pass the wrapped provider. Then at line 96, cast to `ExtendedValidator` instead of `*OIDCAuthProvider`.
- `UserStoreInterface` extracts 3 methods: `GetByID(ctx, uuid.UUID) (*models.User, error)`, `GetBySub(ctx, string) (*models.User, error)`, `UpsertFromOIDC(ctx, sub, email, displayName string) (*models.User, error)`.
- `PATStoreInterface` extracts 1 method: `ValidateToken(ctx context.Context, token string) (uuid.UUID, []string, error)`.
- `ExtendedValidator` extracts 1 method: `ValidateBearerTokenExtended(ctx context.Context, token string) (*BearerIdentity, error)`. `OIDCAuthProvider` already implements this.
- Mock `mockAuthProvider` implements both `Provider` AND `ExtendedValidator` — enables testing the primary OIDC code path.
- Test matrix: (1) PAT valid → verify PrincipalUser + AuthMethodPAT + scopes + AccessToken. (2) OIDC user valid → verify PrincipalUser + AuthMethodOIDCBearer + AccessToken. (3) OIDC service account → verify PrincipalServiceAccount + AuthMethodClientCredential + nil UserFromContext + AccessToken. (4) Invalid bearer → 401. (5) No auth → 401.
- No `//go:build integration` tag — these are unit tests with mocks.

**Definition of Done:**

- [x] All tests pass (`go test ./internal/auth/ -v`)
- [x] No diagnostics errors
- [x] PAT path test verifies PrincipalFromContext, UserFromContext, AccessTokenFromContext
- [x] OIDC user path test verifies principal and access token via ExtendedValidator (primary path)
- [x] Service account path test verifies PrincipalServiceAccount and nil UserFromContext via ExtendedValidator
- [x] Existing tests still pass (interface change is backward-compatible)
- [x] `go build ./cmd/server/` succeeds (caller updated)

**Verify:**

- `go test ./internal/auth/ -v`
- `go build ./cmd/server/`

---

### Task 2: Migration 000044 Service-Account Creates

**Objective:** Verify that INSERT with NULL `created_by`/`owner_id` succeeds against the real database schema for all 5 tables affected by migration 000044.
**Dependencies:** None

**Files:**

- Create: `test/integration/migration_044_test.go`

**Key Decisions / Notes:**

- Uses `//go:build integration` tag.
- Connects to dev database via `cfg.dbConnString()`.
- For each table, run a transaction that: INSERTs a row with NULL created_by/owner_id → verifies no error → ROLLBACKs (no persistent state).
- Tables: `workspaces` (owner_id NULL), `agent_blueprints` (created_by NULL), `agent_blueprint_versions` (created_by NULL), `agent_installs` (created_by NULL), `agent_schedules` (created_by NULL).
- Each INSERT must include all required NOT NULL columns with test values. Use `uuid_generate_v4()` for IDs where possible.
- Pattern follows `test/integration/postgres_test.go` — `pgx.Connect`, `defer conn.Close`, wrap in transaction.

**Definition of Done:**

- [x] All 5 tables accept NULL created_by/owner_id without error
- [x] Tests clean up (ROLLBACK transactions)
- [x] `go test -tags=integration ./test/integration/ -run TestMigration044 -v` passes

**Verify:**

- `go test -tags=integration ./test/integration/ -run TestMigration044 -v`

---

### Task 3: Authz-Layer Integration Test

**Objective:** Test that both service-account and user principals pass through `RequirePermission` correctly against real SpiceDB — write workspace relationships, then verify the principal has (or doesn't have) the expected permission. This tests the authz layer (`PrincipalContext → MapPrincipalToSubject → SpiceDB CheckPermission`) specifically, not the middleware→handler chain.
**Dependencies:** None

**Files:**

- Create: `test/integration/authz_flow_test.go`

**Key Decisions / Notes:**

- Uses `//go:build integration` tag.
- Test flow: (1) Write SpiceDB relationship granting `integration_admin` RELATION on workspace to a service account (this grants the `manage_integrations` PERMISSION per schema). (2) Construct a `PrincipalContext` for that service account. (3) Call `authz.RequirePermission` with `Target{ResourceType: "workspace", Permission: "manage_integrations"}`. (4) Verify no error (permission granted). (5) Call with a different service account → verify error (permission denied). (6) Repeat for user principal with `admin` relation. (7) Clean up SpiceDB relationships.
- **SpiceDB relations vs permissions:** The schema defines writable RELATIONS (`owner`, `admin`, `editor`, `viewer`, `tool_user`, `integration_admin`, etc.) and computed PERMISSIONS (`manage`, `view`, `use_tools`, `manage_integrations`, etc.). Tests must write RELATIONS and check PERMISSIONS.
- This tests the full `PrincipalContext → MapPrincipalToSubject → SpiceDB CheckPermission` chain.
- Uses `internal/rebac.NewClient` directly (same pattern as `rebac/client_integration_test.go`).
- **Scope clarification:** Does NOT test middleware→handler chain — that would require a running server with all dependencies. Tests the authz decision layer specifically.

**Definition of Done:**

- [x] Service account with `integration_admin` relation passes RequirePermission for `manage_integrations` permission
- [x] Service account without relationship fails RequirePermission
- [x] User principal with workspace relationship passes RequirePermission
- [x] Cleanup removes all test relationships
- [x] `go test -tags=integration ./test/integration/ -run TestAuthzLayer -v` passes

**Verify:**

- `go test -tags=integration ./test/integration/ -run TestAuthzLayer -v`

---

### Task 4: MCP Create Handler Compensation Test

**Objective:** Test the MCP create handler's actual compensation path: DB create succeeds → SpiceDB write fails → handler calls `DeleteWithWorkspace` → no residual DB rows or SpiceDB relations. Uses real PostgreSQL + a checker wrapper that injects SpiceDB write failures.
**Dependencies:** Task 2 (dev DB available and tested)

**Files:**

- Create: `test/integration/mcp_create_test.go`

**Key Decisions / Notes:**

- Uses `//go:build integration` tag.
- **Dual-write success test:** (1) Write `mcp_server:admin` + `mcp_server:workspace` SpiceDB relations for a fake MCP server. (2) Write a `workspace:tool_user` RELATION for a test user on that workspace (this grants the `use_tools` PERMISSION required by schema for `mcp_server:invoke`). (3) Check `mcp_server:manage` permission for the admin subject → granted. (4) Check `mcp_server:invoke` for the workspace user → granted (via workspace→use_tools→mcp_server:invoke chain). (5) Clean up all relationships.
- **SpiceDB relations vs permissions:** Write RELATIONS (`admin`, `workspace`, `tool_user`), check PERMISSIONS (`manage`, `invoke`). See `deploy/dev/spicedb/schema.zed:44-51`.
- **Compensation test:** Uses httptest with the real MCP handler. (1) Create a real `pgxpool.Pool` from `cfg.dbConnString()`. (2) Create an MCP store with real pool. (3) Create a `failingChecker` wrapper that implements `rebac.Checker` — delegates all methods to a real SpiceDB client EXCEPT `WriteRelationships`, which returns an error. (4) Create handler with real store + failing checker. (5) Send POST /mcp/servers with workspace_id via httptest. (6) Verify: response is 500, `mcp_server_definitions` table has no row for the server ID, `mcp_workspace_servers` table has no row for the server ID.
- The `failingChecker` pattern ensures we test the actual handler code path, not a simulation.
- Cleanup: each test uses unique UUIDs and cleans up DB rows + SpiceDB relationships.

**Definition of Done:**

- [x] Dual-write creates both admin and workspace SpiceDB relations
- [x] Admin subject has manage permission via admin relation
- [x] Workspace user has invoke permission via workspace→use_tools chain (requires workspace use_tools grant)
- [x] Compensation test: handler returns 500 when SpiceDB write fails
- [x] Compensation test: no residual rows in mcp_server_definitions or mcp_workspace_servers after failure
- [x] `go test -tags=integration ./test/integration/ -run TestMCPCreate -v` passes

**Verify:**

- `go test -tags=integration ./test/integration/ -run TestMCPCreate -v`

---

## Open Questions

None — all design decisions resolved.
