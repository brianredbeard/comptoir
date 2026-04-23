# Workspace Agent Automation — Foundation Implementation Plan

Created: 2026-04-23
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 2
Worktree: Yes
Type: Feature

## Summary

**Goal:** Implement the foundation layer for workspace agent automation: three new database tables (`agent_blueprints`, `agent_blueprint_versions`, `agent_installs`), Go domain models, CRUD store/handler layers in a new `internal/agents/` package, and server wiring — enabling workspaces to publish versioned agent blueprints and other workspaces to install them.

**Architecture:** Normalized envelope (identity, status, FK linkage) + JSONB manifest (instructions, interface schema, tool requirements, execution contract). Three-table design: blueprint identity, immutable versioned payload, consumer install state. New unified `internal/agents/` package following existing chi handler + pgxpool store patterns.

**Tech Stack:** Go (chi, pgxpool, pgx/v5), PostgreSQL (JSONB, UUID PKs), SpiceDB ReBAC, audit logging.

## Scope

### In Scope

- Database migrations for `agent_blueprints`, `agent_blueprint_versions`, `agent_installs`
- Go domain models in `pkg/models/`
- Store layer (blueprint CRUD, version management, install CRUD) in `internal/agents/`
- HTTP handler layer with RESTful endpoints in `internal/agents/`
- Server wiring in `cmd/server/main.go`
- ReBAC authorization (workspace-scoped `manage` permission)
- Audit logging for blueprint/install mutations
- Unit tests for store and handler layers
- Frontend TypeScript API client (`web/src/api/agents.ts`)

### Out of Scope

- Workspace Interfaces (cross-workspace callable contracts) — follow-on plan
- Runs (execution instances) — follow-on plan
- Scheduling and triggers — follow-on plan
- Directory and discovery UX — follow-on plan
- A2A boundary protocol mapping — follow-on plan
- Event-driven triggers — follow-on plan
- Multi-interface per blueprint — follow-on plan
- In-flight rollback semantics — follow-on plan (no runs yet)
- Publisher-side install approval handshake — follow-on plan
- Frontend UI components (pages, modals) — follow-on plan

## Approach

**Chosen:** Unified `internal/agents/` package with split store files

**Why:** Blueprints and installs are one bounded domain — installs are meaningless without blueprints, auth/workspace checks overlap heavily. Single package keeps coupling explicit without the wiring duplication of separate packages. Split store files (`store_blueprints.go`, `store_installs.go`) prevent a monolithic store file.

**Alternatives considered:**
- Separate `internal/blueprints/` + `internal/installs/` — rejected because foundation scope is too small to justify the duplication, and the entities share authorization context
- Extend `internal/collab/` — rejected because collab is workspace/membership CRUD, not automation inventory

## Open Question Resolutions

| # | Question | Resolution | Rationale |
|---|----------|------------|-----------|
| 1 | Exact data model | 3 tables: `agent_blueprints` (identity), `agent_blueprint_versions` (immutable payload), `agent_installs` (consumer state) | Matches append-only versioning pattern from `internal/prompts/store.go` |
| 2 | Event-driven triggers | Deferred — no trigger tables | Not part of foundation scope |
| 3 | Schedule/event audit and pause | Deferred — installs have no runnable schedules yet | Not part of foundation scope |
| 4 | Multiple interfaces per blueprint | No — one blueprint version owns one contract surface | Keep simple; independent interface versioning deferred |
| 5 | Rollback for in-flight runs | No runs in foundation; install updates only affect future executions; rollback = repin to older version | Runs are out of scope |
| 6 | Approval for cross-workspace installs | Blueprint must be `published`; installer needs `manage` on consumer workspace; no publisher-side approval; visibility enum (`private`/`org`/`public_internal`) on blueprint | Simplest viable cross-workspace model |

## Context for Implementer

> Write for an implementer who has never seen the codebase.

### Patterns to follow

- **Handler pattern:** Reference `internal/collab/handler.go:29-35` for structure, but agents uses a simpler signature:
  ```go
  // Exact agents package signatures:
  func NewHandler(store StoreInterface, checker rebac.Checker) *Handler
  func (h *Handler) RegisterRoutes(r chi.Router)  // no extra params
  ```
  Note: collab's `NewHandler` takes an additional `*admin.UserStore` and `RegisterRoutes` takes `*admin.UserStore` — agents does NOT need either.
- **Store pattern:** `internal/collab/store.go:14-27` — AgentsPool interface abstracting pgxpool for testing, Store struct wrapping pool. Exact signature:
  ```go
  func NewStore(pool *pgxpool.Pool) *Store
  ```
- **Model pattern:** `pkg/models/mcp.go:11-23` — struct with `json` + `db` tags, `json.RawMessage` for JSONB fields, `*uuid.UUID` for optional FKs
- **Server wiring:** `cmd/server/main.go:309-314` pattern. Exact agents wiring:
  ```go
  agentStore := agents.NewStore(pool.Pool)
  agentHandler := agents.NewHandler(agentStore, rebacClient)
  agentHandler.RegisterRoutes(r)
  ```
- **Error responses:** `pkg/api/errors.go:21-30` — `api.WriteError(w, code, errCode, message)`
- **Auth context:** `auth.UserFromContext(r.Context())` returns `*models.User` (nil if unauthenticated)
- **ReBAC checks:** `internal/collab/handler.go:160-170` — `checker.Check(ctx, rebac.CheckRequest{...})`
- **Audit logging:** `internal/collab/handler.go:132` — `appAudit.LogEvent(ctx, actorID, actorType, event, resourceType, resourceID)`
- **URL params:** `chi.URLParam(r, "id")` for path parameters
- **Migration naming:** `000NNN_description.up.sql` + `.down.sql`, sequential numbering (next: 000033)

### Conventions

- Package names: lowercase, single word (`agents`)
- Exported types: PascalCase (`AgentBlueprint`, `AgentInstall`)
- Interfaces: define at consumer site (`StoreInterface` in handler, not in store)
- JSONB fields: `json.RawMessage` in Go models, typed structs for marshaling/unmarshaling
- Error wrapping: `fmt.Errorf("verb noun: %w", err)`
- Status strings: lowercase snake_case (`draft`, `published`, `archived`)

### Key files

- `cmd/server/main.go` — all handler construction and route registration
- `internal/collab/handler.go` — reference for workspace-scoped CRUD handler
- `internal/collab/store.go` — reference for pgxpool store with pool interface
- `pkg/models/workspace.go` — current workspace model (6 fields)
- `pkg/models/mcp.go` — reference for JSONB field patterns (`json.RawMessage`)
- `pkg/api/response.go` — `WriteJSON` helper
- `pkg/api/errors.go` — `WriteError` helper
- `internal/rebac/types.go` — ReBAC request/response types
- `internal/audit/audit.go` — audit logging functions

### Gotchas

- ReBAC checker can be nil (SpiceDB optional) — always guard: `if h.checker != nil { ... }`
- `pgx.ErrNoRows` must be checked explicitly — pgxpool doesn't return nil on not-found
- Migration files must have both `.up.sql` and `.down.sql` — migrator requires both
- `cost_center` column was added in migration 000031 but model already has the field — schema evolves ahead of some migrations
- `updated_at` column on workspaces was added in migration 000015 as separate ALTER TABLE

### Domain context

- **Workspace** = isolated boundary for billing, tools, policy, execution. Currently just a name/description/owner container.
- **Agent Blueprint** = a reusable automation product definition published by a workspace. Has stable identity (slug, name) and immutable versioned payloads (manifest JSONB). Not a running service — it's a template.
- **Agent Blueprint Version** = an immutable snapshot of the blueprint's instructions, interface schema, tool requirements, and execution contract. Append-only — versions are never mutated after creation.
- **Agent Install** = a linked fork of a blueprint version inside a consumer workspace. Runs locally, bills locally. Consumer can override display name, model selection, tool config. Pinned to a specific version with an update channel policy.
- **Manifest JSONB** = the publisher-controlled payload stored on each version: instructions (personality/behavior), interface_schema (input/output contract), tool_requirements (required connectors), execution_contract (model/runtime constraints).
- **Install Overrides JSONB** = the consumer-local configuration: display_name, model_family, credential bindings, tool endpoint config.

## Runtime Environment

- **Start:** `go run ./cmd/server/`
- **Port:** configured via `cfg.ListenAddr` (default `:8080`)
- **Health:** `GET /healthz` (liveness), `GET /readyz` (full dependency check)
- **Restart:** kill process, re-run

## Assumptions

- Workspaces table already exists and has `id`, `owner_id`, `updated_at` columns — supported by migrations 000011 + 000015 — Tasks 1-9 depend on this
- SpiceDB `workspace` resource type already exists with `manage`/`view` permissions — supported by `internal/collab/handler.go:62,162` — Tasks 6, 7 depend on this
- `json.RawMessage` is the established JSONB pattern — supported by `pkg/models/mcp.go:18` — Tasks 2, 3, 5 depend on this
- `auth.UserFromContext()` returns `*models.User` with a valid `.ID` field — supported by `internal/collab/handler.go:40-44` — Tasks 6, 7 depend on this
- Chi router supports nested route groups under `/api/v1` — supported by `cmd/server/main.go:280` — Task 8 depends on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| JSONB manifest schema evolves in ways that break existing versions | Medium | High | Versions are immutable — new versions get new schema. Add a `manifest_version` field to the manifest JSONB for forward compatibility |
| Cross-workspace installs create unexpected data coupling | Low | High | All install queries are workspace-scoped (WHERE workspace_id = $1). No joins across workspace boundaries. Blueprint lookup is read-only |
| Slug uniqueness conflicts across concurrent creates | Low | Medium | UNIQUE constraint on (workspace_id, slug) at DB level. Handler returns 409 CONFLICT on duplicate |
| ReBAC becomes required (currently optional) for agent operations | Medium | Medium | Guard all checker calls with nil check. Agent CRUD still works without SpiceDB, just without fine-grained permissions |

## Goal Verification

### Truths

1. A workspace can create a blueprint with a name, slug, and description
2. A blueprint can be published by creating an immutable version with a manifest
3. A published blueprint from one workspace can be installed into another workspace
4. Installs are scoped to the consumer workspace and cannot access publisher internals
5. Blueprint versions are immutable — updating a blueprint creates a new version
6. Install overrides (display_name, model_family, tool config) are stored separately from the blueprint manifest
7. All mutations are audit-logged

### Artifacts

1. `internal/platform/db/migrations/000033_create_agent_blueprints.up.sql` — blueprint + version tables
2. `internal/platform/db/migrations/000034_create_agent_installs.up.sql` — install table
3. `internal/platform/db/migrations/000035_add_agent_check_constraints.up.sql` — enum CHECK constraints (added during verification)
4. `pkg/models/agent_blueprint.go` — Go types with JSONB support
5. `pkg/models/agent_install.go` — Go install type with overrides
6. `pkg/models/models_test.go` — model serialization tests (updated)
7. `internal/agents/store.go` — pool interface with transaction support
8. `internal/agents/store_blueprints.go` — blueprint + version CRUD
9. `internal/agents/store_blueprints_test.go` — store unit tests
10. `internal/agents/store_installs.go` — install CRUD
11. `internal/agents/store_installs_test.go` — install store unit tests
12. `internal/agents/handler.go` — HTTP endpoints with auth + audit
13. `internal/agents/handler_test.go` — handler unit tests (98 tests, 85% coverage)
14. `cmd/server/main.go` — server wiring (modified)
15. `test/e2e/agents_test.go` — E2E lifecycle test
16. `web/src/api/agents.ts` — frontend TypeScript API client
17. `web/src/api/agents.test.ts` — frontend API tests
18. `web/src/test/mocks/handlers.ts` — MSW mock handlers (updated)
19. `docs/user-stories.md` — user stories US-13.1 through US-13.10 (updated)

## Progress Tracking

- [x] Task 1: Database migrations for agent tables
- [x] Task 2: Go domain models (blueprint, version, install)
- [x] Task 3: Blueprint store (CRUD + version management)
- [x] Task 4: Blueprint HTTP handler
- [x] Task 5: Install store (CRUD)
- [x] Task 6: Install HTTP handler
- [x] Task 7: Server wiring
- [x] Task 8: Frontend TypeScript API client
- [x] Task 9: E2E smoke test

**Total Tasks:** 9 | **Completed:** 9 | **Remaining:** 0

## Implementation Tasks

### Task 1: Database Migrations

**Objective:** Create the three foundation tables for agent automation — blueprints, blueprint versions, and installs — with proper constraints, indexes, and down migrations.

**Dependencies:** None

**Files:**

- Create: `internal/platform/db/migrations/000033_create_agent_blueprints.up.sql`
- Create: `internal/platform/db/migrations/000033_create_agent_blueprints.down.sql`
- Create: `internal/platform/db/migrations/000034_create_agent_installs.up.sql`
- Create: `internal/platform/db/migrations/000034_create_agent_installs.down.sql`

**Key Decisions / Notes:**

- `agent_blueprints` schema:
  ```sql
  id UUID PK DEFAULT uuid_generate_v4()
  workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE
  slug TEXT NOT NULL
  name TEXT NOT NULL
  description TEXT
  status TEXT NOT NULL DEFAULT 'draft'  -- draft, published, archived
  visibility TEXT NOT NULL DEFAULT 'private'  -- private, org, public_internal
  current_version_id UUID  -- FK added after agent_blueprint_versions created
  created_by UUID NOT NULL REFERENCES users(id)
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
  UNIQUE(workspace_id, slug)
  ```

- `agent_blueprint_versions` schema:
  ```sql
  id UUID PK DEFAULT uuid_generate_v4()
  blueprint_id UUID NOT NULL REFERENCES agent_blueprints(id) ON DELETE CASCADE
  version TEXT NOT NULL  -- semver string e.g. '0.1.0'
  manifest JSONB NOT NULL  -- immutable publisher payload
  published_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
  created_by UUID NOT NULL REFERENCES users(id)
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
  UNIQUE(blueprint_id, version)
  ```

- `agent_installs` schema:
  ```sql
  id UUID PK DEFAULT uuid_generate_v4()
  workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE
  blueprint_id UUID REFERENCES agent_blueprints(id) ON DELETE SET NULL
  blueprint_version_id UUID REFERENCES agent_blueprint_versions(id) ON DELETE SET NULL
  display_name TEXT NOT NULL
  status TEXT NOT NULL DEFAULT 'active'  -- active, paused
  update_channel TEXT NOT NULL DEFAULT 'pinned'  -- pinned, auto_minor, auto_patch
  overrides JSONB  -- consumer-local config
  created_by UUID NOT NULL REFERENCES users(id)
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
  ```

- **Delete semantics (explicit):**
  - **Blueprint delete:** CASCADE deletes all versions. Installs get blueprint_id/blueprint_version_id SET NULL (orphaned but preserved for audit trail). Orphaned installs are excluded from list queries via `WHERE blueprint_id IS NOT NULL`.
  - **Install delete:** Hard DELETE. No soft-delete via status — keeps the model simple for foundation. Audit log captures the deletion event independently.

- Add `current_version_id` FK to `agent_blueprints` via ALTER TABLE after creating versions table (avoids circular dependency)
- Index: `idx_agent_blueprints_workspace` on `(workspace_id)`
- Index: `idx_agent_blueprint_versions_blueprint` on `(blueprint_id)`
- Index: `idx_agent_installs_workspace` on `(workspace_id)`
- Index: `idx_agent_installs_blueprint` on `(blueprint_id)`

**Definition of Done:**

- [x] All tests pass
- [x] No diagnostics errors
- [x] Migrations run successfully up and down without errors
- [x] `agent_blueprints`, `agent_blueprint_versions`, `agent_installs` tables exist after migration up
- [x] All tables dropped cleanly after migration down

**Verify:**

```bash
go test ./internal/platform/db/... -count=1
```

---

### Task 2: Go Domain Models

**Objective:** Create Go structs for AgentBlueprint, AgentBlueprintVersion, AgentInstall, and their JSONB payload types (BlueprintManifest, InstallOverrides) with proper JSON/DB tags and marshaling tests.

**Dependencies:** None (models are pure Go structs)

**Files:**

- Create: `pkg/models/agent_blueprint.go`
- Create: `pkg/models/agent_install.go`

**Key Decisions / Notes:**

- Follow `pkg/models/mcp.go:11-23` pattern: struct with `json` + `db` tags, `json.RawMessage` for JSONB
- `BlueprintManifest` typed struct for marshal/unmarshal:
  ```go
  type BlueprintManifest struct {
      Instructions     string                 `json:"instructions"`
      InterfaceSchema  map[string]interface{} `json:"interface_schema,omitempty"`
      ToolRequirements []ToolRequirement      `json:"tool_requirements,omitempty"`
      ExecutionContract *ExecutionContract     `json:"execution_contract,omitempty"`
  }
  type ToolRequirement struct {
      Name     string `json:"name"`
      Category string `json:"category"`
      Required bool   `json:"required"`
  }
  type ExecutionContract struct {
      ModelFamilies []string `json:"model_families,omitempty"`
      RuntimeImage  string   `json:"runtime_image,omitempty"`
  }
  ```
- `InstallOverrides` typed struct:
  ```go
  type InstallOverrides struct {
      DisplayName string                 `json:"display_name,omitempty"`
      ModelFamily string                 `json:"model_family,omitempty"`
      ToolConfig  map[string]interface{} `json:"tool_config,omitempty"`
  }
  ```
- `AgentBlueprint.Manifest` stored as `json.RawMessage` on the version row, not on the blueprint identity row

**Definition of Done:**

- [x] All tests pass
- [x] No diagnostics errors
- [x] `BlueprintManifest` round-trips through JSON marshal/unmarshal correctly
- [x] `InstallOverrides` round-trips through JSON marshal/unmarshal correctly
- [x] All struct fields have correct `json` and `db` tags

**Verify:**

```bash
go test ./pkg/models/... -count=1
```

---

### Task 3: Blueprint Store (CRUD + Version Management)

**Objective:** Implement the store layer for blueprint and version CRUD operations using pgxpool, following the `internal/collab/store.go` pattern.

**Dependencies:** Task 1 (tables), Task 2 (models)

**Files:**

- Create: `internal/agents/store.go` — AgentsPool interface, Store struct, NewStore
- Create: `internal/agents/store_blueprints.go` — blueprint + version CRUD methods
- Create: `internal/agents/store_blueprints_test.go` — unit tests with mock pool

**Key Decisions / Notes:**

- Follow `internal/collab/store.go:14-27` for pool interface pattern
- Methods on Store:
  - `CreateBlueprint(ctx, *models.AgentBlueprint) error` — INSERT, RETURNING id + created_at
  - `GetBlueprint(ctx, workspaceID, id) (*models.AgentBlueprint, error)` — `WHERE id = $1 AND workspace_id = $2`
  - `GetBlueprintForInstall(ctx, blueprintID) (*models.AgentBlueprint, error)` — read-only, no workspace scope (cross-workspace reads)
  - `ListBlueprintsByWorkspace(ctx, workspaceID) ([]*models.AgentBlueprint, error)` — `WHERE workspace_id = $1`
  - `UpdateBlueprint(ctx, workspaceID, id, name, description, status, visibility) error` — `WHERE id = $1 AND workspace_id = $2`
  - `DeleteBlueprint(ctx, workspaceID, id) error` — `DELETE WHERE id = $1 AND workspace_id = $2`. FK CASCADE deletes versions. FK SET NULL orphans installs (blueprint_id/blueprint_version_id become NULL). Orphaned installs are filtered out of list queries.
  - `CreateVersion(ctx, workspaceID, *models.AgentBlueprintVersion) error` — verify blueprint belongs to workspace, INSERT + update current_version_id
  - `GetVersionByID(ctx, id) (*models.AgentBlueprintVersion, error)` — version ID is globally unique, no workspace scope needed
  - `ListVersionsByBlueprint(ctx, workspaceID, blueprintID) ([]*models.AgentBlueprintVersion, error)` — verify blueprint belongs to workspace
  - `GetLatestVersion(ctx, blueprintID) (*models.AgentBlueprintVersion, error)`
- **⛔ Workspace/path scoping:** All Get/Update/Delete queries for blueprints MUST include `AND workspace_id = $N` to prevent cross-workspace resource access via guessed UUIDs. The workspace_id comes from the URL path param `{wsId}`, not from the resource row.
- `CreateVersion` should also set blueprint status to `published` if currently `draft`
- Use `pgx.ErrNoRows` → return nil, nil (not error) for not-found, matching `internal/collab/store.go:41-43`

**Definition of Done:**

- [x] All tests pass
- [x] No diagnostics errors
- [x] Blueprint CRUD: create, get, list, update, delete all work
- [x] Version CRUD: create version, get version, list versions, get latest
- [x] Creating first version transitions blueprint status from draft to published

**Verify:**

```bash
go test ./internal/agents/... -count=1 -run TestBlueprint
```

---

### Task 4: Blueprint HTTP Handler

**Objective:** Implement RESTful HTTP endpoints for blueprint and version management with auth, ReBAC, and audit logging.

**Dependencies:** Task 3 (blueprint store)

**Files:**

- Create: `internal/agents/handler.go` — Handler struct, NewHandler, RegisterRoutes, blueprint endpoints
- Create: `internal/agents/handler_test.go` — handler unit tests

**Key Decisions / Notes:**

- Handler struct: `type Handler struct { store StoreInterface; checker rebac.Checker }`
- StoreInterface defined in handler.go (consumer-site interface pattern) — must include workspace_id params on all Get/Update/Delete methods
- **⛔ Path/resource scoping:** Every handler that reads `chi.URLParam(r, "id")` MUST also read `chi.URLParam(r, "wsId")` and pass BOTH to the store method. The store enforces `WHERE id = $1 AND workspace_id = $2`. Never trust that a resource ID belongs to the URL workspace without checking.
- Routes (all under `/workspaces/{wsId}/blueprints`):
  ```
  POST   /workspaces/{wsId}/blueprints              → HandleCreateBlueprint
  GET    /workspaces/{wsId}/blueprints              → HandleListBlueprints
  GET    /workspaces/{wsId}/blueprints/{id}         → HandleGetBlueprint
  PUT    /workspaces/{wsId}/blueprints/{id}         → HandleUpdateBlueprint
  DELETE /workspaces/{wsId}/blueprints/{id}         → HandleDeleteBlueprint
  POST   /workspaces/{wsId}/blueprints/{id}/versions → HandleCreateVersion
  GET    /workspaces/{wsId}/blueprints/{id}/versions → HandleListVersions
  ```
- Auth: `auth.UserFromContext` — 401 if nil
- ReBAC: check `manage` permission on workspace for mutations, `view` for reads
- Audit: `appAudit.LogEvent` for create/update/delete/publish
- Blueprint create request body: `{ "name": "...", "slug": "...", "description": "..." }`
- Version create request body: `{ "version": "0.1.0", "manifest": { ... } }`
- Slug validation: lowercase alphanumeric + hyphens, 3-63 chars, matches `^[a-z][a-z0-9-]{2,62}$`
- Return 409 CONFLICT on duplicate slug

**Definition of Done:**

- [x] All tests pass
- [x] No diagnostics errors
- [x] All 7 endpoints return correct status codes (201, 200, 204, 400, 401, 403, 404, 409)
- [x] Auth enforced on all endpoints
- [x] ReBAC permissions checked when checker is non-nil
- [x] Audit events logged for all mutations

**Verify:**

```bash
go test ./internal/agents/... -count=1 -run TestHandler
```

---

### Task 5: Install Store (CRUD)

**Objective:** Implement the store layer for agent install CRUD operations — creating, reading, updating, and removing installs that link a consumer workspace to a blueprint version.

**Dependencies:** Task 1 (tables), Task 2 (models), Task 3 (blueprint store for cross-reference)

**Files:**

- Create: `internal/agents/store_installs.go` — install CRUD methods
- Create: `internal/agents/store_installs_test.go` — unit tests

**Key Decisions / Notes:**

- Methods on Store:
  - `CreateInstall(ctx, *models.AgentInstall) error` — INSERT with install invariant validation, RETURNING id + created_at
  - `GetInstall(ctx, workspaceID, id) (*models.AgentInstall, error)` — `WHERE ai.id = $1 AND ai.workspace_id = $2`, includes blueprint name via JOIN
  - `ListInstallsByWorkspace(ctx, workspaceID) ([]*models.AgentInstall, error)` — `WHERE ai.workspace_id = $1 AND ai.blueprint_id IS NOT NULL`
  - `UpdateInstall(ctx, workspaceID, id, displayName, status, updateChannel, overrides) error` — `WHERE id = $1 AND workspace_id = $2`
  - `UpdateInstallVersion(ctx, workspaceID, id, newVersionID) error` — repin with install invariant re-validation, `WHERE id = $1 AND workspace_id = $2`
  - `DeleteInstall(ctx, workspaceID, id) error` — hard `DELETE WHERE id = $1 AND workspace_id = $2`
- **⛔ Workspace/path scoping:** All Get/Update/Delete queries for installs MUST include `AND workspace_id = $N`. Same rationale as blueprints — prevent cross-workspace access via guessed UUIDs.
- **Install invariant (enforced in CreateInstall and UpdateInstallVersion):**
  1. `version.blueprint_id == blueprint.id` — version must belong to the referenced blueprint
  2. `blueprint.status == 'published'` — blueprint must be published (not draft/archived)
  3. Same-workspace installs always allowed; cross-workspace requires `blueprint.visibility != 'private'`
  All three checks are enforced in a single query via JOIN + WHERE clause, returning an error if any condition fails.
- **Install delete:** Hard DELETE (no soft-delete). Audit log captures the event independently.
- JOIN to `agent_blueprints` and `agent_blueprint_versions` on read to return blueprint name + version string
- **List filtering:** `WHERE ai.blueprint_id IS NOT NULL` to exclude orphaned installs (from blueprint deletion)

**Definition of Done:**

- [x] All tests pass
- [x] No diagnostics errors
- [x] Install CRUD: create, get, list, update, delete all work
- [x] Install invariant enforced: version.blueprint_id == blueprint.id AND blueprint.status == 'published' AND (same-workspace OR visibility != 'private')
- [x] Version repin re-validates install invariant
- [x] Delete is hard DELETE — GET returns nil after delete
- [x] List excludes orphaned installs (WHERE blueprint_id IS NOT NULL)
- [x] Get/List returns blueprint name and version string via JOIN
- [x] All queries scope by workspace_id (WHERE id = $1 AND workspace_id = $2)

**Verify:**

```bash
go test ./internal/agents/... -count=1 -run TestInstall
```

---

### Task 6: Install HTTP Handler

**Objective:** Add RESTful HTTP endpoints for install management to the agents handler, with auth, workspace-scoped ReBAC, and audit logging.

**Dependencies:** Task 4 (handler structure), Task 5 (install store)

**Files:**

- Modify: `internal/agents/handler.go` — add install endpoints and extend StoreInterface + RegisterRoutes
- Modify: `internal/agents/handler_test.go` — add install handler tests

**Key Decisions / Notes:**

- Routes (all under `/workspaces/{wsId}/installs`):
  ```
  POST   /workspaces/{wsId}/installs              → HandleCreateInstall
  GET    /workspaces/{wsId}/installs              → HandleListInstalls
  GET    /workspaces/{wsId}/installs/{id}         → HandleGetInstall
  PUT    /workspaces/{wsId}/installs/{id}         → HandleUpdateInstall
  DELETE /workspaces/{wsId}/installs/{id}         → HandleDeleteInstall
  PUT    /workspaces/{wsId}/installs/{id}/version → HandleUpdateInstallVersion
  ```
- Install create request: `{ "blueprint_id": "...", "version_id": "...", "display_name": "..." }`
- Auth: `manage` permission on the consumer workspace for all install operations
- Cross-workspace: installer's workspace_id is the consumer; blueprint_id may reference another workspace
- The handler does NOT need to check the publisher workspace's permissions — only that the blueprint is published + visible
- Audit: log `agent_install.create`, `agent_install.update`, `agent_install.delete`, `agent_install.repin`

**Definition of Done:**

- [x] All tests pass
- [x] No diagnostics errors
- [x] All 6 install endpoints return correct status codes
- [x] Install from same workspace works regardless of visibility
- [x] Install from different workspace requires blueprint visibility != 'private'
- [x] Audit events logged for all mutations

**Verify:**

```bash
go test ./internal/agents/... -count=1 -run TestInstall
```

---

### Task 7: Server Wiring

**Objective:** Wire the agents package into `cmd/server/main.go` so blueprint and install endpoints are live under `/api/v1/`.

**Dependencies:** Task 4 (blueprint handler), Task 6 (install handler)

**Files:**

- Modify: `cmd/server/main.go` — add import, construct store + handler, register routes

**Key Decisions / Notes:**

- Follow existing pattern at `cmd/server/main.go:309-314`:
  ```go
  // Agents (blueprints + installs)
  agentStore := agents.NewStore(pool.Pool)
  agentHandler := agents.NewHandler(agentStore, rebacClient)
  agentHandler.RegisterRoutes(r)
  ```
- Place after the workspace/collab registration block (line ~314) for logical grouping
- Import: `"github.com/redhat/chatplatform/internal/agents"`

**Definition of Done:**

- [x] All tests pass
- [x] No diagnostics errors
- [x] Server compiles and starts without errors
- [x] `GET /api/v1/workspaces/{wsId}/blueprints` returns 401 (auth required — confirmed working)
- [x] `GET /api/v1/workspaces/{wsId}/installs` returns 401 (auth required — confirmed working)

**Verify:**

```bash
go build ./cmd/server/ && go test ./... -count=1
```

---

### Task 8: Frontend TypeScript API Client

**Objective:** Create a TypeScript API client for blueprints and installs, following the existing `web/src/api/workspaces.ts` pattern.

**Dependencies:** Task 7 (server wiring — endpoints must exist)

**Files:**

- Create: `web/src/api/agents.ts`

**Key Decisions / Notes:**

- Follow `web/src/api/workspaces.ts:23-64` pattern: exported const object with method functions
- TypeScript interfaces:
  ```typescript
  export interface AgentBlueprint {
    id: string; workspace_id: string; slug: string; name: string;
    description: string; status: string; visibility: string;
    current_version_id: string | null; created_at: string; updated_at: string;
  }
  export interface AgentBlueprintVersion {
    id: string; blueprint_id: string; version: string;
    manifest: BlueprintManifest; published_at: string;
  }
  export interface BlueprintManifest {
    instructions: string;
    interface_schema?: Record<string, unknown>;
    tool_requirements?: ToolRequirement[];
    execution_contract?: ExecutionContract;
  }
  export interface AgentInstall {
    id: string; workspace_id: string; blueprint_id: string;
    blueprint_version_id: string; display_name: string; status: string;
    update_channel: string; overrides: InstallOverrides | null;
    blueprint_name?: string; version_string?: string;
    created_at: string; updated_at: string;
  }
  ```
- API methods: `listBlueprints(wsId)`, `createBlueprint(wsId, data)`, `getBlueprint(wsId, id)`, `updateBlueprint(wsId, id, data)`, `deleteBlueprint(wsId, id)`, `createVersion(wsId, bpId, data)`, `listVersions(wsId, bpId)`, `listInstalls(wsId)`, `createInstall(wsId, data)`, `getInstall(wsId, id)`, `updateInstall(wsId, id, data)`, `deleteInstall(wsId, id)`, `repinInstall(wsId, id, versionId)`

**Definition of Done:**

- [x] All tests pass
- [x] No diagnostics errors
- [x] No TypeScript compilation errors (`tsc --noEmit`)
- [x] API client exports all CRUD methods for blueprints, versions, and installs
- [x] Follows existing `workspacesApi` pattern (credentials: 'include', Content-Type headers)

**Verify:**

```bash
cd web && npx tsc --noEmit
```

---

### Task 9: E2E Smoke Test

**Objective:** Add an E2E test that exercises the full blueprint → version → install lifecycle through the HTTP API.

**Dependencies:** Task 7 (server wiring)

**Files:**

- Create: `test/e2e/agents_test.go`

**Key Decisions / Notes:**

- Follow `test/e2e/workspace_test.go:12-35` pattern: authenticate, make HTTP calls, assert responses
- Test flow:
  1. Authenticate as alice
  2. Create workspace A (publisher)
  3. Create blueprint in workspace A (defaults to `private` visibility)
  4. Create version (publish) in workspace A — transitions blueprint to `published` status
  5. Create workspace B (consumer)
  6. Attempt install from B while blueprint is still `private` → expect 400/403 (negative case)
  7. Update blueprint visibility to `org`
  8. Install blueprint from A into workspace B (now allowed with `org` visibility)
  9. List installs in workspace B — verify 1 result with correct blueprint_name and version_string
  10. Repin install to same version (verify repin works without error)
  11. Delete install — verify hard delete (GET returns 404 after delete)
  12. Clean up workspaces
- Use `alice.doJSON()` helper from `test/e2e/helpers.go:22`

**Definition of Done:**

- [x] All tests pass
- [x] No diagnostics errors
- [x] Full lifecycle test passes: create blueprint → publish version → cross-workspace install → list → delete
- [x] Test is tagged appropriately for E2E execution (`//go:build e2e`)

**Verify:**

```bash
go test ./test/e2e/ -run TestE2E_Agent -v -timeout 60s
```

## Recommended Next Steps

1. **Workspace Interfaces + A2A boundary mapping** — define the callable contract layer at the workspace edge, map published agent interfaces to A2A-compatible representations. Enables cross-workspace agent interaction through explicit contracts rather than direct access.

2. **Runs + execution history** — implement agent execution instances (Run entity), including initiating actor tracking, execution state, billing attribution, produced artifacts, and audit event history. Prerequisite for scheduling.

3. **Scheduling/triggers + pause/audit model** — add consumer-local schedules and event-driven triggers to installed agents, with pause/resume semantics and auditable schedule history. Depends on Runs being implemented first.

## Deferred Ideas

- Blueprint marketplace/directory UI with search, categories, trust signals
- Agent runtime execution (runs, scheduling, triggers)
- A2A-compatible interface export
- Blueprint forking (copy without link)
- Version diff/changelog generation
- Install health monitoring
- Publisher analytics (install counts, usage)
- Blueprint template library (pre-built blueprints)
