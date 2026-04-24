# MCP Admin And Prompts CRUD Authorization Hardening

Created: 2026-04-23
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 3
Worktree: No
Type: Feature

## Summary

**Goal:** Close the remaining authorization gaps on MCP admin endpoints and prompt CRUD by enforcing workspace-scoped permissions via SpiceDB and platform-admin group checks.

**Architecture:** Add `authz.RequirePermission` workspace-level checks to MCP create and prompt CRUD handlers (no SpiceDB `prompt_template` relationships — all authorization uses workspace permissions), add `AdminOnly` checks to allowed-hosts endpoints (both GET and PUT), make MCP server creation atomic with workspace association, and migrate prompt `workspace_id` to NOT NULL. All changes follow existing patterns in `internal/collab/handler.go` and `internal/admin/handler.go`.

**Tech Stack:** Go, SpiceDB (authzed), pgx/v5, chi router

## Scope

### In Scope

- MCP `HandleCreate` — atomic create + workspace association with `workspace:manage_integrations` check
- MCP `HandleGetAllowedHosts` — add platform-admin check (prevents hostname enumeration)
- MCP `HandleSetAllowedHosts` — add platform-admin check
- Prompt CRUD (create, get, update, delete) — workspace-scoped permission checks
- Prompt list endpoints — require `workspace_id`, enforce `workspace:view`
- Wire prompts checker in `cmd/server/main.go`
- Migration to make `prompt_templates.workspace_id` NOT NULL (deployed AFTER handler changes)
- Negative/positive authorization tests for all hardened endpoints

### Out of Scope

- MCP `HandleDelete`, `HandleInvoke`, `HandleListAvailableTools` — already have proper authz checks
- SQLite/local mode prompt authorization (no Keycloak/SpiceDB in local mode)
- SpiceDB schema changes (schema already defines `mcp_server` and `prompt_template` with workspace relations)
- Integration tests against real database (documented as test debt, separate effort)
- E2E test updates (downstream of API changes, separate PR)

## Design Decisions (Resolved)

### D1. MCP server creation and workspace association → **D1.A: Atomic create + associate**

`workspace_id` required in create body. Handler writes both `mcp_server_definitions` and `mcp_workspace_servers` rows in a single DB transaction. Authorization checks `workspace:manage_integrations` before insert.

**SpiceDB dual-relation write:** After DB commit, handler writes TWO SpiceDB relations: (1) `mcp_server:workspace` (enables workspace-derived permissions) and (2) `mcp_server:admin` for the creator (preserves direct manage access independent of workspace role). This matches the SpiceDB schema where `permission manage = workspace->manage_integrations + admin`.

**DB/SpiceDB failure handling:** If SpiceDB writes fail after DB commit, the handler performs a **compensating delete** — deletes both DB rows and returns 500. This ensures no server definitions exist in Postgres without corresponding SpiceDB authorization state. The compensating delete is best-effort (logs errors but doesn't fail the 500 response).

### D2. Allowed-hosts scope → **D2.B: Platform admin for both GET and PUT**

Both `GET /mcp/config/allowed-hosts` and `PUT /mcp/config/allowed-hosts` require `platform-admins` group membership. The SSRF allowlist contains internal hostnames that should not be enumerable by non-admin principals. Reuses existing `AdminOnly` middleware pattern from `internal/admin/handler.go:106`.

### D3. Global prompts authorization model → **D3.A: All prompts require workspace**

`workspace_id` becomes NOT NULL. Existing NULL-workspace prompts are backfilled to creator's personal workspace. Orphan prompts (no creator, no workspace) are deleted. All CRUD checks workspace-level permissions (e.g., `workspace:use_prompts`, `workspace:view`, `workspace:edit`) — no `prompt_template` SpiceDB relationships are written or checked. `GET /prompts` and `GET /prompts/commands` require `workspace_id` parameter.

**Behavioral change:** Prompts that were previously globally visible via `/prompts/commands` become workspace-scoped after backfill. This is an intentional visibility reduction — prompts are only visible within the workspace they belong to.

## Approach

**Chosen:** Incremental handler hardening — handler code changes first, migration last. Prompt CRUD and list authorization (Tasks 3-4) land before the NOT NULL migration (Task 5), ensuring no broken intermediate state where `List(nil)` silently returns empty.

**Why:** Handler changes are independently testable and deployable. The migration is the final lock-down step, applied only after all code paths enforce workspace_id. This avoids shipping a state where the migration changes List behavior before handlers require workspace_id.

**Deployment order:** Tasks 1-2 (MCP) can deploy independently. **Tasks 3-5 are a single security rollout** — handlers (Tasks 3-4) deploy first, migration 000045 (Task 5) deploys immediately after in the same release. Prompt auth hardening is only complete after 000045 has been applied everywhere. Post-migration verification: confirm `SELECT count(*) FROM prompt_templates WHERE workspace_id IS NULL` returns 0.

**Alternatives considered:**
- *Middleware-based approach* — rejected because permission checks need request-body data (workspace_id) and resource lookups (fetch prompt to get its workspace), which don't fit cleanly in middleware.
- *SpiceDB-only approach (no platform-admins check)* — rejected for D2 because no `system` resource type exists in the schema, and adding one for a single endpoint is over-engineering.
- *Migration first, handlers second* — rejected because `List(nil)` queries `WHERE workspace_id IS NULL`, which would silently return empty results after migration before handlers require workspace_id.

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:**
  - Workspace permission check: `internal/collab/handler.go:123-145` — fetch principal, check `authz.RequirePermission` with workspace target
  - Resource permission check: `internal/mcpctrl/handler.go:176-185` — check permission on specific resource ID
  - AdminOnly check: `internal/admin/handler.go:106-128` — check `platform-admins` group in user's OIDC groups
  - Transaction pattern: `internal/prompts/store.go:78-131` — `pool.Begin()`, defer `tx.Rollback()`, `tx.Commit()`
  - SpiceDB relationship write: `internal/mcpctrl/handler.go:112-129` — write relationship after successful create

- **Conventions:**
  - Auth check first: `auth.PrincipalFromContext(r.Context())` returns nil → 401
  - Permission denied: `api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")`
  - Checker is optional: always guard with `if h.checker != nil` (checker is nil in local/SQLite mode)
  - Table-driven tests with `t.Run()` subtests

- **Key files:**
  - `internal/authz/authorize.go` — `RequirePermission(ctx, checker, Target{ResourceType, ResourceID, Permission, RequiredScope})`
  - `internal/auth/principal.go` — `PrincipalContext` struct, `PrincipalFromContext`, `UserFromContext`
  - `deploy/dev/spicedb/schema.zed` — SpiceDB permission model (already has `mcp_server`, `prompt_template`, `workspace` definitions)
  - `cmd/server/main.go:440-449` — where prompts handler is wired (PostgreSQL and SQLite paths)

- **Gotchas:**
  - `internal/mcpctrl/store.go` uses `PoolInterface` which lacks `Begin()` — needs extending for transactions
  - `internal/prompts/store.go` uses `*pgxpool.Pool` directly (not interface) — transactions already work
  - Prompts `HandleUpdate` creates a new version row via store transaction — authz check must happen in handler *before* calling `store.Update`, by fetching the prompt first to get its workspace_id
  - Prompts `HandleDelete` currently has NO auth check at all — needs both principal check and workspace permission check
  - `ListCommands` store query has no workspace filter — needs WHERE clause added
  - Prompts checker is not wired in `cmd/server/main.go:443` — `prompts.NewHandler(promptStore)` missing `.WithChecker(rt.AuthzChecker)`
  - MCP `HandleCreate` currently writes a direct `admin` relation for the creator at `handler.go:111-129` — under D1.A, this is preserved alongside the new `workspace` relation (dual-write)

- **Domain context:**
  - `mcp_workspace_servers` join table (`000025`) links MCP server definitions to workspaces. Currently written separately from server creation.
  - `mcp_server_definitions.scope` column (enum: global/workspace_only) exists but is not used in authorization — this plan doesn't change that.
  - `prompt_templates.workspace_id` is currently nullable in schema (`000012`), and the store `List(nil)` explicitly queries `WHERE workspace_id IS NULL`.
  - Prompts previously visible globally via `/prompts/commands` will become workspace-scoped after migration — this is an intentional behavioral change.

## Assumptions

- SpiceDB schema already defines correct permissions for `mcp_server` and `prompt_template` — supported by `deploy/dev/spicedb/schema.zed:44-68` — Tasks 2, 3, 4 depend on this
- `AdminOnly` middleware pattern (`platform-admins` group check) is the accepted mechanism for system-level admin operations — supported by `internal/admin/handler.go:106` and `internal/feedback/handler.go:209` — Task 1 depends on this
- Every user has a personal workspace — supported by `internal/collab/store.go:73` `GetPersonalWorkspace` — Task 5 depends on this (migration backfill)
- SQLite/local mode has no checker and no workspaces, so authorization is skipped via `if h.checker != nil` guards — supported by `cmd/server/main.go:440-449` — Tasks 3, 4 depend on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Migration fails on orphan prompts without creator | Medium | High | Migration deletes orphans (no creator AND no workspace) before NOT NULL constraint, with explicit count logging |
| Frontend breaks on required workspace_id in prompt list/commands | Medium | Medium | Frontend already passes workspace_id in most cases; breaking change is documented; empty workspace_id now returns 400 with clear error |
| MCP create breaks existing clients not passing workspace_id | Low | Medium | Current MCP create has no known external consumers besides the admin UI, which already has workspace context |
| SpiceDB write fails after DB commit on MCP create | Low | High | Compensating delete removes DB rows; 500 returned to caller; no inconsistent state persists |
| Previously global prompts become invisible after backfill | Medium | Medium | Backfill assigns to creator's workspace; behavioral change is intentional and documented; admin can reassign prompts post-migration if needed |
| Prompt migration deployed before handler changes | Low | High | Task ordering enforced: Tasks 3-4 (handlers) must deploy before Task 5 (migration); migration has explicit dependency on handler tasks |
| Pre-migration NULL workspace_id prompts bypass authorization | High (during rollout) | Medium | Handler changes (Tasks 3-4) are deployed BEFORE migration (Task 5) by design. During this deployment window, pre-existing NULL workspace_id prompts remain readable/mutable by any authenticated caller because permission checks guard on `pt.WorkspaceID != nil`. This gap closes when migration 000045 backfills all prompts and adds NOT NULL. Rollout window minimized by deploying migration immediately after handlers. |

## Goal Verification

### Truths

1. Non-admin `GET /mcp/config/allowed-hosts` returns 403 (internal hostnames not enumerable)
2. Non-admin `PUT /mcp/config/allowed-hosts` returns 403
3. `POST /mcp/servers` without `workspace_id` returns 400
4. `POST /mcp/servers` with valid `workspace_id` but lacking `workspace:manage_integrations` returns 403
5. `POST /mcp/servers` success writes both `mcp_server_definitions` and `mcp_workspace_servers` rows, plus SpiceDB `workspace` and `admin` relations
6. All prompt CRUD endpoints enforce workspace-scoped permissions (403 for unauthorized callers)
7. `prompt_templates.workspace_id` column is NOT NULL after migration

### Artifacts

1. `internal/mcpctrl/handler.go` — admin checks on allowed-hosts, workspace-aware create with compensating delete
2. `internal/mcpctrl/store.go` — `CreateWithWorkspace` transactional method
3. `internal/mcpctrl/handler_test.go` — negative/positive authorization tests
4. `internal/prompts/handler.go` — workspace permission checks on all CRUD
5. `internal/prompts/handler_test.go` — negative/positive authorization tests
6. `internal/prompts/store.go` — `ListCommands` with workspace filter
7. `cmd/server/main.go` — prompts checker wiring
8. `internal/platform/db/migrations/000045_require_prompt_workspace_id.{up,down}.sql`

## Progress Tracking

- [x] Task 1: MCP allowed-hosts authorization
- [x] Task 2: MCP atomic create with workspace association
- [x] Task 3: Prompt CRUD authorization
- [x] Task 4: Prompt list and commands authorization
- [x] Task 5: Prompt workspace_id NOT NULL migration

**Total Tasks:** 5 | **Completed:** 5 | **Remaining:** 0

## Implementation Tasks

### Task 1: MCP Allowed-Hosts Authorization

**Objective:** Add platform-admin authorization to both `HandleGetAllowedHosts` and `HandleSetAllowedHosts`.
**Dependencies:** None

**Files:**

- Modify: `internal/mcpctrl/handler.go` — add admin checks to both handlers
- Modify: `internal/mcpctrl/handler_test.go` — add authorization tests

**Key Decisions / Notes:**

- `HandleGetAllowedHosts` (`handler.go:284`): add `UserFromContext` check → 401 if nil. Then check `platform-admins` group membership → 403. The SSRF allowlist contains internal hostnames that should not be enumerable. Pattern: inline check like `internal/admin/handler.go:114-117`.
- `HandleSetAllowedHosts` (`handler.go:304`): replace the current `PrincipalFromContext` nil check with the same `UserFromContext` + `platform-admins` group check. Service accounts should not manage SSRF allowlists.
- Do NOT use `AdminOnly` as middleware on the route — keep inline to match handler-level auth pattern used elsewhere in this file.
- Test helpers: create `adminCtx()` that returns a context with a user in the `platform-admins` group.

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Unauthenticated GET /mcp/config/allowed-hosts returns 401
- [ ] Non-admin GET /mcp/config/allowed-hosts returns 403
- [ ] Admin GET /mcp/config/allowed-hosts succeeds
- [ ] Non-admin PUT /mcp/config/allowed-hosts returns 403
- [ ] Admin PUT /mcp/config/allowed-hosts succeeds

**Verify:**

- `go test ./internal/mcpctrl/ -run TestHandleGetAllowedHosts -v`
- `go test ./internal/mcpctrl/ -run TestHandleSetAllowedHosts -v`

---

### Task 2: MCP Atomic Create with Workspace Association

**Objective:** Modify `POST /mcp/servers` to require `workspace_id`, check `workspace:manage_integrations`, atomically write both the server definition and workspace association, and write dual SpiceDB relations with compensating delete on failure.
**Dependencies:** None

**Files:**

- Modify: `internal/mcpctrl/store.go` — add `Begin` to `PoolInterface`, add `CreateWithWorkspace` method, add `DeleteByID` method (for compensating delete)
- Modify: `internal/mcpctrl/handler.go` — parse `workspace_id` from request, check permission, call new store method, write SpiceDB relations, compensate on failure
- Modify: `internal/mcpctrl/handler_test.go` — update mock store, add authorization and validation tests

**Key Decisions / Notes:**

- Add `Begin(ctx context.Context) (pgx.Tx, error)` to `PoolInterface` — same pattern as `internal/agents/store.go:16` and `internal/chat/attachment_store.go:19`
- New store method `CreateWithWorkspace(ctx, def, workspaceID, addedBy)`: begin tx → insert `mcp_server_definitions` → insert `mcp_workspace_servers` → commit. Returns the created definition with ID.
- New store method `DeleteWithWorkspace(ctx, serverID, workspaceID)`: delete both rows (compensating delete on SpiceDB failure). Best-effort — logs errors.
- Handler changes at `handler.go:81`:
  1. Parse `workspace_id` from JSON body (use a request struct with embedded `MCPServerDefinition` + `WorkspaceID uuid.UUID`). Validate non-empty → 400.
  2. Check `authz.RequirePermission(ctx, checker, authz.Target{ResourceType: "workspace", ResourceID: wsID.String(), Permission: "manage_integrations"})` → 403.
  3. Call `store.CreateWithWorkspace` (DB transaction).
  4. Write TWO SpiceDB relations: `mcp_server:workspace` AND `mcp_server:admin` for the creator (preserves existing behavior at line 111-129).
  5. If SpiceDB write fails: call `store.DeleteWithWorkspace` to remove DB rows, log the error, return 500.
- The existing `admin` relation write is preserved — the creator retains direct `manage` access independent of workspace role changes. The new `workspace` relation enables workspace-derived access for all workspace members with `manage_integrations`.
- Update mock store to implement `Begin`, `CreateWithWorkspace`, and `DeleteWithWorkspace`.

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] POST /mcp/servers without workspace_id returns 400
- [ ] POST /mcp/servers with forbidden workspace returns 403
- [ ] POST /mcp/servers success writes both mcp_server_definitions and mcp_workspace_servers rows
- [ ] SpiceDB writes both workspace and admin relations (verified via mock `WriteRelationships` assertion; integration test against real SpiceDB is documented test debt)
- [ ] SpiceDB write failure triggers compensating delete and returns 500

**Verify:**

- `go test ./internal/mcpctrl/ -run TestHandleCreate -v`

---

### Task 3: Prompt CRUD Authorization

**Objective:** Wire the authz checker into the prompts handler and add workspace-scoped permission checks to create, get, update, and delete endpoints.
**Dependencies:** None (handler changes work with nullable workspace_id; checker guards ensure no-op in SQLite mode)

**Files:**

- Modify: `cmd/server/main.go` — add `.WithChecker(rt.AuthzChecker)` to prompts handler (PostgreSQL path only, line 443)
- Modify: `internal/prompts/handler.go` — add permission checks to HandleCreate, HandleGet, HandleUpdate, HandleDelete
- Modify: `internal/prompts/handler_test.go` — add authorization tests

**Key Decisions / Notes:**

- `cmd/server/main.go:443`: change `prompts.NewHandler(promptStore)` to `prompts.NewHandler(promptStore).WithChecker(rt.AuthzChecker)`. SQLite path (line 447) stays without checker.
- `HandleCreate` (`handler.go:42`): after auth check, when `h.checker != nil`: validate `pt.WorkspaceID != nil` → 400 if nil. Check permission via `authz.RequirePermission(ctx, checker, authz.Target{ResourceType: "workspace", ResourceID: pt.WorkspaceID.String(), Permission: "use_prompts"})`. Guard with `if h.checker != nil`.
- `HandleGet` (`handler.go:123`): when `h.checker != nil`, add `PrincipalFromContext` nil check → 401 first. Then after fetching prompt, when `pt.WorkspaceID != nil`: check permission via `authz.RequirePermission(ctx, checker, authz.Target{ResourceType: "workspace", ResourceID: pt.WorkspaceID.String(), Permission: "view"})`. Guard handles nullable workspace_id gracefully (pre-migration prompts with NULL workspace pass through).
- `HandleUpdate` (`handler.go:150`): after auth check and ID parsing, fetch the existing prompt via `h.store.GetByID` to get its workspace_id. When `h.checker != nil` and `existing.WorkspaceID != nil`: check `Target{ResourceType: "workspace", ResourceID: ws.String(), Permission: "edit"}`. Then proceed to `h.store.Update`. Return 404 if prompt not found.
- `HandleDelete` (`handler.go:137`): add `PrincipalFromContext` nil check → 401 (currently missing!). Fetch prompt via `h.store.GetByID` → 404 if not found. When `h.checker != nil` and `pt.WorkspaceID != nil`: check `Target{ResourceType: "workspace", ResourceID: ws.String(), Permission: "edit"}` → 403. Then delete.
- Test helper: add `serviceAccountCtx()` helper for service-account authorization tests (parallel to `userCtx()`).
- **Auth gate rule:** All prompt endpoints gate on `PrincipalFromContext != nil` → 401 FIRST when `h.checker != nil`, then apply workspace authorization. This ensures consistent behavior: unauthenticated callers always get 401, never 400 or unprotected reads.
- All permission checks guard on `pt.WorkspaceID != nil` so they work correctly both before and after the NOT NULL migration.
- No `prompt_template` SpiceDB relationships are written or checked — all authorization uses workspace-level permissions (`use_prompts`, `view`, `edit`).

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] POST /prompts without workspace_id returns 400 (when checker present)
- [ ] POST /prompts forbidden without workspace:use_prompts returns 403
- [ ] GET /prompts/{id} forbidden without workspace:view returns 403
- [ ] PUT /prompts/{id} forbidden without workspace:edit returns 403
- [ ] DELETE /prompts/{id} unauthenticated returns 401
- [ ] DELETE /prompts/{id} forbidden without workspace:edit returns 403
- [ ] Prompts with NULL workspace_id pass through when checker is present (pre-migration compatibility)

**Verify:**

- `go test ./internal/prompts/ -v`
- `go test ./cmd/server/ -run TestMain -v 2>&1 | head -20` (verify import compiles)

---

### Task 4: Prompt List and Commands Authorization

**Objective:** Require `workspace_id` on `GET /prompts` and `GET /prompts/commands`, enforce `workspace:view` permission, and update the store's `ListCommands` query to filter by workspace.
**Dependencies:** Task 3 (checker is wired)

**Files:**

- Modify: `internal/prompts/handler.go` — HandleList: require workspace_id (400 if missing when checker present). HandleListCommands: add workspace_id param, check permission, pass to store
- Modify: `internal/prompts/store.go` — update `ListCommands` to accept `*uuid.UUID` and add WHERE clause
- Modify: `internal/prompts/handler_test.go` — add tests for required workspace_id and permission checks on list/commands

**Key Decisions / Notes:**

- `HandleList` (`handler.go:90`): when `h.checker != nil`: add `PrincipalFromContext` nil check → 401 first. Then if no `workspace_id` query param → 400 with error "workspace_id query parameter is required". When checker is nil (SQLite mode), keep existing behavior (return all). The existing `Target{ResourceType: "workspace", Permission: "view"}` check at line 101-110 already handles the authorized path.
- `HandleListCommands` (`handler.go:191`): when `h.checker != nil`: add `PrincipalFromContext` nil check → 401 first. Then add `workspace_id` query param parsing: require workspace_id → 400 if missing, check `Target{ResourceType: "workspace", ResourceID: wsID.String(), Permission: "view"}` → 403 if denied. Pass workspace_id to store. When checker is nil, pass nil to store (keep existing behavior).
- Store `ListCommands` signature change: `ListCommands(ctx context.Context) → ListCommands(ctx context.Context, workspaceID *uuid.UUID)`. If workspaceID != nil, add `WHERE workspace_id = $1` to the existing query. If nil, keep current behavior (all commands).
- Update `StoreInterface` in `handler.go:25` to match new `ListCommands` signature.
- Update mock store in `handler_test.go`.
- The SQLite `localstore.PromptStore` also implements `StoreInterface` — update its `ListCommands` signature to accept `*uuid.UUID` (ignore the param since SQLite has no workspace concept).

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] GET /prompts without workspace_id returns 400 (when checker present)
- [ ] GET /prompts/commands without workspace_id returns 400 (when checker present)
- [ ] GET /prompts/commands with forbidden workspace returns 403
- [ ] GET /prompts/commands with authorized workspace returns filtered commands
- [ ] SQLite/local mode unaffected (no 400 on missing workspace_id)

**Verify:**

- `go test ./internal/prompts/ -v`
- `go test ./... -count=1 2>&1 | tail -5`

---

### Task 5: Prompt workspace_id NOT NULL Migration

**Objective:** Backfill NULL `workspace_id` values and add NOT NULL constraint to `prompt_templates.workspace_id`.
**Dependencies:** Task 3 (CRUD authorization), Task 4 (list/commands authorization) — handler code must be deployed first to avoid broken intermediate state where `List(nil)` returns empty

**Files:**

- Create: `internal/platform/db/migrations/000045_require_prompt_workspace_id.up.sql`
- Create: `internal/platform/db/migrations/000045_require_prompt_workspace_id.down.sql`

**Key Decisions / Notes:**

- Up migration strategy (3 steps in order):
  1. Backfill: `UPDATE prompt_templates SET workspace_id = (SELECT w.id FROM workspaces w WHERE w.owner_id = prompt_templates.created_by LIMIT 1) WHERE workspace_id IS NULL AND created_by IS NOT NULL`
  2. Delete orphans: `DELETE FROM prompt_templates WHERE workspace_id IS NULL` (prompts with no creator and no workspace are unrecoverable)
  3. Constraint: `ALTER TABLE prompt_templates ALTER COLUMN workspace_id SET NOT NULL`
- The `LIMIT 1` in backfill handles users with multiple workspaces — picks any workspace owned by the creator. Personal workspace typically comes first but any workspace is acceptable since these are orphan prompts.
- **Behavioral change:** Prompts previously visible globally via `/prompts/commands` (no workspace filter at `internal/prompts/store.go:133`) become workspace-scoped after backfill. This is intentional — D3.A eliminates global prompts. After Tasks 3-4, the handler already requires workspace_id, so the migration locks down what the code already enforces.
- Down migration: `ALTER TABLE prompt_templates ALTER COLUMN workspace_id DROP NOT NULL` (data is not reversible but column constraint is)
- No Go code changes needed — migration only
- **Deployment prerequisite:** Tasks 3 and 4 must be deployed first. Without them, `List(nil)` would query `WHERE workspace_id IS NULL` and silently return empty after this migration.

**Definition of Done:**

- [ ] Migration files created with correct numbering (000045)
- [ ] Up migration: backfills, deletes orphans, sets NOT NULL
- [ ] Down migration: drops NOT NULL constraint
- [ ] Tasks 3 and 4 are complete (handler code deployed)
- [ ] `go test ./... -count=1` passes

**Verify:**

- `go test ./... -count=1 2>&1 | tail -5`

---

## Inherited Test Debt from Principal Normalization

The following gaps were identified during the principal normalization spec but belong here because they require either design decisions (D1-D3, now resolved) or real database infrastructure:

- **Integration tests for 000044 migration**: Service-account create flows (workspace, blueprint, version, install, schedule) need to be verified against the migrated schema with real pgx, not just pgxmock. The unit tests prove handler acceptance with mock stores, but not that `INSERT ... (created_by) VALUES (NULL)` succeeds against the actual DDL. This requires a test database setup similar to `internal/rebac/client_integration_test.go`.
- **Middleware bearer token propagation**: Current tests verify `WithAccessToken`/`AccessTokenFromContext` helpers in isolation. Full middleware-chain tests that prove the middleware writes tokens on all four live bearer auth paths (PAT, OIDC user bearer, OIDC service account bearer, and fallback bearer validation) would require mocking the PAT store and OIDC provider together.
- **End-to-end authz flow**: No test currently drives an authenticated service-account request through middleware into a real handler and verifies both permission checks and actor attribution together. The coverage is unit-sliced (middleware tests, authz tests, handler tests each test their layer).
- **SpiceDB integration tests for MCP create**: The compensating delete mechanism (Task 2) is verified via mocks only. An integration test against a real SpiceDB instance would validate the dual-write (workspace + admin) and compensating delete behavior.

## Open Questions

None — all design decisions resolved.
