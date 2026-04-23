# Workspace Interfaces & A2A Boundary Mapping Implementation Plan

Created: 2026-04-23
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 1
Worktree: Yes
Type: Feature

## Summary

**Goal:** Add workspace interfaces as first-class entities — explicit callable contracts at the workspace boundary tied to published blueprint versions — and project them as A2A-compliant Agent Cards for cross-workspace discovery. Contract layer only: no invocation, no runs, no streaming.

**Architecture:** New normalized `workspace_interfaces` table with identity/policy columns and JSONB schemas. One exported interface per published blueprint version. Public A2A discovery via shared `/.well-known/agent-card.json` endpoint — clients select a specific interface using `?interface={slug}&workspace={slug}` query params; endpoint returns a single A2A-compliant AgentCard object. Authenticated internal catalog at `/api/v1/catalog/agents` for platform-wide discovery with richer metadata.

**Tech Stack:** Go (chi, pgxpool, pgx/v5), PostgreSQL (JSONB), A2A Agent Card JSON, ReBAC, audit logging.

## Scope

### In Scope

- Database migration for `workspace_interfaces` table
- Go domain model (`WorkspaceInterface` struct + A2A Agent Card types)
- Interface store (CRUD + cross-workspace catalog queries)
- Workspace-scoped HTTP handler for interface management
- A2A Agent Card projection from interface → A2A JSON
- Public discovery endpoint: `GET /.well-known/agent-card.json?interface={slug}&workspace={slug}` (single AgentCard object)
- Internal catalog endpoint: `GET /api/v1/catalog/agents`
- Server wiring
- Frontend TypeScript API client
- Contract validation and schema tests

### Out of Scope

- Interface invocation (SendMessage / execution endpoints) — Runs plan
- Task/Run records — Runs plan
- Streaming / polling — Runs plan
- Artifact/result lifecycle — Runs plan
- Extended authenticated Agent Card — deferred (optional per A2A spec)
- Multi-interface per blueprint version — deferred (enforce one-to-one for foundation)
- Directory/marketplace UI — deferred

## Approach

**Chosen:** Normalized interface table with A2A projection layer

**Why:** The design doc treats Interface as a first-class entity with governance/query fields (identifier, invocation mode, auth policy, exposure policy). A2A Agent Card discovery requires a stable boundary record to project from, not ad hoc reads from manifest JSONB. Separate table enables independent querying for catalog/discovery without full manifest parsing.

**Alternatives considered:**
- Embedded in BlueprintManifest JSONB — rejected because interface fields are governance/query concerns, not just opaque payload. Can't efficiently list interfaces across blueprints for catalog.
- Hybrid manifest + materialized view — rejected because it adds complexity without the benefits of a real table (no FK constraints, no independent lifecycle).

## Context for Implementer

> Write for an implementer who has never seen the codebase.

### Patterns to follow

- **Handler/Store pattern:** `internal/agents/handler.go` — agents package with `StoreInterface`, `Handler` struct, `NewHandler(store, checker)`, `RegisterRoutes(r chi.Router)`
- **Store pattern:** `internal/agents/store.go` — `AgentsPool` interface with `Exec`, `QueryRow`, `Query`, `Begin`
- **Model pattern:** `pkg/models/agent_blueprint.go` — struct with `json`+`db` tags, `json.RawMessage` for JSONB
- **Error responses:** `pkg/api/errors.go:21-30` — `api.WriteError(w, code, errCode, message)`
- **Auth context:** `auth.UserFromContext(r.Context())` returns `*models.User`
- **ReBAC checks:** `checker.Check(ctx, rebac.CheckRequest{ResourceType: "workspace", ResourceID: wsID, Permission: "manage", SubjectType: "user", SubjectID: userID})`
- **Audit logging:** `audit.LogEvent(ctx, actorID, actorType, eventName, resourceType, resourceID)`
- **Public routes:** `cmd/server/main.go` — public routes registered BEFORE SPA wildcard catch-all (see `r.Get("/public/conversations/{token}", ...)` pattern)
- **Migration naming:** Sequential: next is `000039` (000036-000038 exist for RAG changes)

### Conventions

- Package: extend existing `internal/agents/` (interfaces are part of the agents domain)
- New files: `store_interfaces.go`, `store_interfaces_test.go`, `handler_interfaces.go` (or extend handler.go), `a2a.go` (Agent Card types + projection)
- Interfaces belong to workspaces and are linked to blueprint versions
- Workspace scoping: all queries include `AND workspace_id = $N`
- RowsAffected checks on all UPDATE/DELETE
- Enum validation in handlers before store calls

### Key files

- `internal/agents/handler.go` — existing handler with StoreInterface
- `internal/agents/store.go` — pool interface
- `internal/agents/store_blueprints.go` — blueprint + version CRUD (reference for pattern)
- `pkg/models/agent_blueprint.go` — blueprint models (interface links to `AgentBlueprintVersion`)
- `cmd/server/main.go` — server wiring, public route registration
- `internal/platform/db/migrations/000035_add_agent_check_constraints.up.sql` — last migration

### Gotchas

- Public A2A endpoint (`/.well-known/agent-card.json`) must NOT require authentication — it's a discovery endpoint
- But it should only return interfaces with `exposure_policy = 'public'` (only fully public interfaces; `org` is internal-only, served via authenticated catalog)
- Internal catalog endpoint IS authenticated — shows interfaces based on user's workspace memberships + visibility
- `interface_schema` already exists in `BlueprintManifest` — the new `workspace_interfaces` table supersedes it for contract definition, but the manifest field can remain for backward compatibility
- The `/.well-known/` path must be registered before the SPA catch-all in `cmd/server/main.go`

### Domain context

- **Workspace Interface** = the callable contract at the workspace boundary. Owned by a blueprint version. Defines what consumers can invoke: input schema, output schema, invocation mode (sync/async/stream — deferred), auth requirements, and exposure policy.
- **A2A Agent Card** = a public-facing JSON discovery document per A2A v1.0.0 spec. Projected from a single internal `workspace_interfaces` row. Served from the shared `/.well-known/agent-card.json` endpoint using `?interface={slug}&workspace={slug}` selectors. Contains: name, description, version, url, capabilities, skills, security schemes.
- **Exposure policy** = who can see/discover this interface: `workspace` (only same workspace), `org` (organization-visible), `public` (any unauthenticated consumer can discover)
- **Invocation mode** = how the interface is invoked: `sync` (request/response), `async` (returns task ID), `stream` (SSE). For this plan: stored as metadata only — actual invocation deferred.
- **A2A spec version** = implementation targets A2A Protocol v1.0.0 (latest released). Agent Card structure follows the v1.0.0 canonical data model. Required fields: name, description, version, url, skills.
- **Internal catalog** = authenticated platform endpoint listing all interfaces the requesting user can see, with richer metadata than the public A2A card.

## Runtime Environment

- **Start:** `go run ./cmd/server/`
- **Port:** configured via `cfg.ListenAddr` (default `:8080`)
- **Health:** `GET /healthz` (liveness), `GET /readyz` (full dependency check)
- **Restart:** kill process, re-run

## Assumptions

- Foundation tables exist: `agent_blueprints`, `agent_blueprint_versions`, `agent_installs` — supported by migrations 000033-000035 — All tasks depend on this
- `internal/agents/` package exists with working handler, store, and StoreInterface — supported by foundation plan — Tasks 3-6 depend on this
- Agents handler `StoreInterface` can be extended with interface methods — Tasks 3, 4 depend on this
- Public routes can be registered before the SPA catch-all at `r.Handle("/*", ...)` — supported by `cmd/server/main.go` existing pattern — Task 7 depends on this
- One published blueprint version → one exported interface (no multi-interface) — design decision — Task 3 enforces via UNIQUE constraint

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| A2A spec evolves — Agent Card structure changes | Medium | Medium | Use typed `AgentCard` Go struct with explicit field mapping. Changes isolated to `a2a.go` projection code. |
| Exposure policy allows unintended public discovery | Low | High | Default exposure to `workspace` (most restrictive). Public A2A endpoint filters `WHERE exposure_policy = 'public'` only. `org` visible only in authenticated catalog. Validate enum in handler. |
| Interface slug conflicts across workspaces | Low | Low | UNIQUE constraint on `(workspace_id, slug)` at DB level |
| Blueprint version deleted but interface remains | Low | Medium | FK ON DELETE CASCADE from interface to version — interface removed when version is removed |

## Goal Verification

### Truths

1. A published blueprint version can have one exported workspace interface with input/output schemas
2. Interface contracts are stored as first-class entities with their own identity, auth policy, and exposure policy
3. The shared `/.well-known/agent-card.json` endpoint returns a single valid A2A AgentCard object when queried with `?interface={slug}&workspace={slug}` for a public interface
4. An authenticated `/api/v1/catalog/agents` endpoint lists all discoverable interfaces based on user visibility
5. Interfaces with `workspace` exposure are NOT visible in the public A2A endpoint or to users from other workspaces
6. Interfaces with `public` exposure ARE discoverable externally via Agent Card; `org` exposure is discoverable only via authenticated catalog
7. All interface mutations are audit-logged

### Artifacts

1. `internal/platform/db/migrations/000039_create_workspace_interfaces.up.sql`
2. `pkg/models/workspace_interface.go` — interface + A2A Agent Card types
3. `internal/agents/store_interfaces.go` — interface CRUD + catalog queries
4. `internal/agents/store_interfaces_test.go`
5. `internal/agents/handler_interfaces.go` — workspace-scoped interface endpoints
6. `internal/agents/a2a.go` — Agent Card projection logic
7. `internal/agents/a2a_test.go` — A2A projection tests
8. `cmd/server/main.go` — wiring + public A2A route
9. `web/src/api/interfaces.ts` — frontend API client

## Progress Tracking

- [x] Task 1: Database migration for workspace_interfaces
- [x] Task 2: Go domain models (WorkspaceInterface + AgentCard types)
- [x] Task 3: Interface store (CRUD + catalog queries)
- [x] Task 4: Interface HTTP handler (workspace-scoped)
- [x] Task 5: A2A Agent Card projection
- [x] Task 6: Public A2A discovery endpoint
- [x] Task 7: Internal catalog endpoint
- [x] Task 8: Server wiring
- [x] Task 9: Frontend TypeScript API client
- [x] Task 10: Contract validation and E2E test

**Total Tasks:** 10 | **Completed:** 10 | **Remaining:** 0

## Implementation Tasks

### Task 1: Database Migration

**Objective:** Create the `workspace_interfaces` table with proper constraints, indexes, and FK cascades.

**Dependencies:** None (foundation migrations 000033-000035 already applied)

**Files:**

- Create: `internal/platform/db/migrations/000039_create_workspace_interfaces.up.sql`
- Create: `internal/platform/db/migrations/000039_create_workspace_interfaces.down.sql`

**Key Decisions / Notes:**

- Schema:
  ```sql
  id UUID PK DEFAULT uuid_generate_v4()
  workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE
  blueprint_version_id UUID NOT NULL REFERENCES agent_blueprint_versions(id) ON DELETE CASCADE
  slug TEXT NOT NULL
  name TEXT NOT NULL
  description TEXT
  status TEXT NOT NULL DEFAULT 'draft'  -- draft, active, deprecated
  invocation_mode TEXT NOT NULL DEFAULT 'sync'  -- sync, async, stream
  auth_policy JSONB  -- e.g. {"schemes": ["bearer"], "scopes": ["agent:execute"]}
  exposure_policy TEXT NOT NULL DEFAULT 'workspace'  -- workspace, org, public
  input_schema JSONB  -- JSON Schema for accepted input
  output_schema JSONB  -- JSON Schema for produced output
  a2a_overrides JSONB  -- optional: override name/description/tags for Agent Card
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
  UNIQUE(workspace_id, slug)
  UNIQUE(blueprint_version_id)  -- enforces one interface per version
  CHECK(status IN ('draft', 'active', 'deprecated'))
  CHECK(invocation_mode IN ('sync', 'async', 'stream'))
  CHECK(exposure_policy IN ('workspace', 'org', 'public'))
  ```
- `UNIQUE(blueprint_version_id)` enforces one-to-one: one interface per published version
- `ON DELETE CASCADE` from `blueprint_version_id` — deleting a version removes its interface
- Index: `idx_workspace_interfaces_workspace` on `(workspace_id)`
- Index: `idx_workspace_interfaces_exposure` on `(exposure_policy)` — for catalog/discovery queries
- Index: `idx_workspace_interfaces_version` on `(blueprint_version_id)`

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Migration runs up and down without errors
- [ ] UNIQUE(blueprint_version_id) prevents duplicate interfaces per version
- [ ] CHECK constraints reject invalid enum values

**Verify:**

```bash
go test ./internal/platform/db/... -count=1
```

---

### Task 2: Go Domain Models

**Objective:** Create Go structs for `WorkspaceInterface`, A2A `AgentCard`, `AgentSkill`, and related types with proper JSON/DB tags.

**Dependencies:** None (pure Go structs)

**Files:**

- Create: `pkg/models/workspace_interface.go`

**Key Decisions / Notes:**

- `WorkspaceInterface` struct:
  ```go
  type WorkspaceInterface struct {
      ID                 uuid.UUID       `json:"id" db:"id"`
      WorkspaceID        uuid.UUID       `json:"workspace_id" db:"workspace_id"`
      BlueprintVersionID uuid.UUID       `json:"blueprint_version_id" db:"blueprint_version_id"`
      Slug               string          `json:"slug" db:"slug"`
      Name               string          `json:"name" db:"name"`
      Description        string          `json:"description,omitempty" db:"description"`
      Status             string          `json:"status" db:"status"`
      InvocationMode     string          `json:"invocation_mode" db:"invocation_mode"`
      AuthPolicy         json.RawMessage `json:"auth_policy,omitempty" db:"auth_policy"`
      ExposurePolicy     string          `json:"exposure_policy" db:"exposure_policy"`
      InputSchema        json.RawMessage `json:"input_schema,omitempty" db:"input_schema"`
      OutputSchema       json.RawMessage `json:"output_schema,omitempty" db:"output_schema"`
      A2AOverrides       json.RawMessage `json:"a2a_overrides,omitempty" db:"a2a_overrides"`
      CreatedAt          time.Time       `json:"created_at" db:"created_at"`
      UpdatedAt          time.Time       `json:"updated_at" db:"updated_at"`
      // JOIN fields
      BlueprintName    string `json:"blueprint_name,omitempty" db:"-"`
      BlueprintSlug    string `json:"blueprint_slug,omitempty" db:"-"`
      WorkspaceName    string `json:"workspace_name,omitempty" db:"-"`
      VersionString    string `json:"version_string,omitempty" db:"-"`
  }
  ```
- A2A Agent Card types (strict A2A compliance on the wire):
  ```go
  type A2AAgentCard struct {
      Name              string            `json:"name"`
      Description       string            `json:"description"`
      Version           string            `json:"version"`
      URL               string            `json:"url"`
      DocumentationURL  string            `json:"documentationUrl,omitempty"`
      IconURL           string            `json:"iconUrl,omitempty"`
      Provider          *A2AProvider      `json:"provider,omitempty"`
      Capabilities      A2ACapabilities   `json:"capabilities"`
      Skills            []A2ASkill        `json:"skills"`
      DefaultInputModes []string          `json:"defaultInputModes,omitempty"`
      DefaultOutputModes[]string          `json:"defaultOutputModes,omitempty"`
      SecuritySchemes   map[string]any    `json:"securitySchemes,omitempty"`
      Security          []map[string][]string `json:"security,omitempty"`
  }
  ```
- Keep A2A types in same file since they're closely related to interface model
- Tests for JSON round-trip in `pkg/models/models_test.go`

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] WorkspaceInterface round-trips through JSON
- [ ] A2AAgentCard serializes to valid A2A-compliant JSON structure

**Verify:**

```bash
go test ./pkg/models/... -count=1
```

---

### Task 3: Interface Store (CRUD + Catalog Queries)

**Objective:** Implement store methods for interface CRUD and cross-workspace catalog discovery queries.

**Dependencies:** Task 1 (table), Task 2 (models)

**Files:**

- Create: `internal/agents/store_interfaces.go`
- Create: `internal/agents/store_interfaces_test.go`

**Key Decisions / Notes:**

- Methods on Store:
  - `CreateInterface(ctx, *models.WorkspaceInterface) error` — INSERT, RETURNING id + timestamps
  - `GetInterface(ctx, workspaceID, id) (*models.WorkspaceInterface, error)` — `WHERE id = $1 AND workspace_id = $2` with JOIN for blueprint/version names
  - `GetInterfaceBySlug(ctx, workspaceID, slug) (*models.WorkspaceInterface, error)` — slug-based lookup
  - `GetInterfaceByVersionID(ctx, versionID) (*models.WorkspaceInterface, error)` — for A2A projection (no workspace scope — cross-workspace reads)
  - `ListInterfacesByWorkspace(ctx, workspaceID) ([]*models.WorkspaceInterface, error)` — `WHERE workspace_id = $1`
  - `UpdateInterface(ctx, workspaceID, id, ...) error` — with RowsAffected check
  - `DeleteInterface(ctx, workspaceID, id) error` — hard DELETE with RowsAffected check
  - `ListCatalogInterfaces(ctx, userWorkspaceIDs []uuid.UUID) ([]*models.WorkspaceInterface, error)` — interfaces visible to user: own workspaces + `exposure_policy IN ('org','public')`. JOIN for blueprint/workspace names.
  - `ListPublicInterfaces(ctx) ([]*models.WorkspaceInterface, error)` — `WHERE exposure_policy = 'public' AND status = 'active'` — for unauthenticated A2A discovery (org-exposed interfaces excluded from public endpoint)
- **⛔ Workspace/path scoping:** All Get/Update/Delete include `AND workspace_id = $N`
- **⛔ One-per-version:** CreateInterface checks UNIQUE(blueprint_version_id) constraint — returns 409 on conflict
- Enum validation: `status`, `invocation_mode`, `exposure_policy` validated in handler before reaching store

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Interface CRUD: create, get, list, update, delete all work
- [ ] Catalog query returns interfaces from user's workspaces + org/public visibility
- [ ] Public query returns only public + active interfaces (org excluded from public endpoint)
- [ ] All queries scope by workspace_id
- [ ] RowsAffected checked on UPDATE/DELETE

**Verify:**

```bash
go test ./internal/agents/... -count=1 -run TestInterface
```

---

### Task 4: Interface HTTP Handler

**Objective:** Add RESTful endpoints for workspace-scoped interface management with auth, ReBAC, and audit logging.

**Dependencies:** Task 3 (store)

**Files:**

- Create: `internal/agents/handler_interfaces.go` — interface-specific handlers
- Modify: `internal/agents/handler.go` — extend StoreInterface + RegisterRoutes

**Key Decisions / Notes:**

- Extend existing `StoreInterface` in handler.go with interface methods
- Routes (all under `/workspaces/{wsId}/interfaces`):
  ```
  POST   /workspaces/{wsId}/interfaces              → HandleCreateInterface
  GET    /workspaces/{wsId}/interfaces              → HandleListInterfaces
  GET    /workspaces/{wsId}/interfaces/{id}         → HandleGetInterface
  PUT    /workspaces/{wsId}/interfaces/{id}         → HandleUpdateInterface
  DELETE /workspaces/{wsId}/interfaces/{id}         → HandleDeleteInterface
  ```
- Create request: `{ "blueprint_version_id": "...", "slug": "...", "name": "...", "description": "...", "input_schema": {...}, "output_schema": {...}, "invocation_mode": "sync", "exposure_policy": "org" }`
- Slug validation: same `^[a-z][a-z0-9-]{2,62}$` pattern as blueprints
- Enum validation before store: status (draft/active/deprecated), invocation_mode (sync/async/stream), exposure_policy (workspace/org/public)
- Auth: `manage` permission on workspace for mutations, `view` for reads
- Audit: `workspace_interface.create`, `.update`, `.delete`
- **⛔ Blueprint version validation:** Before INSERT, verify `blueprint_version_id` exists and its blueprint belongs to the target workspace. Return 404 if version not found, 403 if workspace mismatch. Do not rely on DB FK constraint for user-facing error messages.

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] All 5 endpoints return correct status codes
- [ ] Auth and ReBAC enforced
- [ ] Enum validation rejects invalid values
- [ ] Audit events logged for all mutations
- [ ] 409 returned when creating second interface for same blueprint version

**Verify:**

```bash
go test ./internal/agents/... -count=1 -run TestHandlerInterface
```

---

### Task 5: A2A Agent Card Projection

**Objective:** Implement the projection function that converts a `WorkspaceInterface` into an A2A-compliant `AgentCard` JSON document.

**Dependencies:** Task 2 (models)

**Files:**

- Create: `internal/agents/a2a.go` — projection function + types
- Create: `internal/agents/a2a_test.go` — projection tests

**Key Decisions / Notes:**

- Projection function: `ProjectAgentCard(iface *models.WorkspaceInterface, baseURL string) *models.A2AAgentCard`
- Mapping:
  | WorkspaceInterface field | A2A Agent Card field |
  |---|---|
  | `Name` (or a2a_overrides.name) | `name` |
  | `Description` (or a2a_overrides.description) | `description` |
  | `VersionString` (from JOIN) | `version` |
  | Computed from baseURL + slug | `url` |
  | `InputSchema` → derive MIME types | `defaultInputModes` |
  | `OutputSchema` → derive MIME types | `defaultOutputModes` |
  | Single skill from interface | `skills[0]` |
  | `AuthPolicy` → map to OpenAPI schemes | `securitySchemes` + `security` |
  | `InvocationMode` → capabilities | `capabilities` (streaming: mode=="stream") |
- `a2a_overrides` JSONB allows publisher to customize Agent Card fields (name, description, tags, examples) without changing the interface contract
- Skills array: one skill per interface, with `id` = interface slug, `name` = interface name, `description` = interface description
- Tests: verify projection produces valid A2A JSON with correct field mapping

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Projection produces valid A2A Agent Card JSON
- [ ] a2a_overrides correctly override default name/description
- [ ] Auth policy maps to OpenAPI-compatible securitySchemes
- [ ] InvocationMode correctly sets capabilities.streaming

**Verify:**

```bash
go test ./internal/agents/... -count=1 -run TestA2A
```

---

### Task 6: Public A2A Discovery Endpoint

**Objective:** Implement the `/.well-known/agent-card.json` endpoint that serves A2A Agent Cards for publicly exposed interfaces.

**Dependencies:** Task 5 (projection), Task 3 (store)

**Files:**

- Create: `internal/agents/discovery.go` — public discovery handler
- Create: `internal/agents/discovery_test.go`

**Key Decisions / Notes:**

- Route: `GET /.well-known/agent-card.json` — registered as a PUBLIC route (no auth middleware)
- **A2A spec compliance:** The well-known URI MUST return a single AgentCard object, not an array. Per A2A v1.0.0: "the resource at `/.well-known/agent-card.json` must return an AgentCard object."
- **Per-interface routing via query params:** `?interface={slug}&workspace={slug}` selects a specific interface's Agent Card. Both params required — the combination uniquely identifies one interface.
- **Without params:** Returns 404 with a JSON body listing available public interfaces as links (not an Agent Card array). This preserves spec compliance (no AgentCard returned when no specific interface selected) while providing discoverability. Use the internal catalog for full listings.
- Response Content-Type: `application/json`
- Only returns interfaces with `status = 'active'` AND `exposure_policy = 'public'` (public well-known serves only fully public interfaces)
- `org`-exposed interfaces are discoverable only via the authenticated `/api/v1/catalog/agents` endpoint
- Base URL computed from request Host header + scheme
- Handler function: `HandleAgentCardDiscovery(store StoreInterface) http.HandlerFunc` — returns a closure

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] `/.well-known/agent-card.json` returns valid A2A JSON without authentication (public JSON route registered outside auth middleware)
- [ ] Only active + public interfaces included (org-exposed excluded from public endpoint)
- [ ] Workspace-scoped interfaces (exposure_policy='workspace') excluded
- [ ] A2A Agent Card validates against A2A spec v1.0.0 required fields (name, description, version, url, skills)
- [ ] Query params filter to specific interface
- [ ] Response includes correct Content-Type header

**Verify:**

```bash
go test ./internal/agents/... -count=1 -run TestDiscovery
```

---

### Task 7: Internal Catalog Endpoint

**Objective:** Implement an authenticated internal catalog endpoint that lists all interfaces discoverable by the requesting user.

**Dependencies:** Task 3 (store), Task 5 (projection)

**Files:**

- Modify: `internal/agents/handler_interfaces.go` — add catalog handler

**Key Decisions / Notes:**

- Route: `GET /api/v1/catalog/agents` — authenticated endpoint
- Returns: list of interfaces the user can see:
  - All interfaces from user's workspaces (via ReBAC workspace view permission)
  - All interfaces with `exposure_policy IN ('org','public')` from any workspace
- Response includes workspace-native metadata (richer than A2A card):
  ```json
  {
    "interfaces": [{
      "id": "...",
      "workspace_name": "Sales Team",
      "blueprint_name": "Lead Qualifier",
      "slug": "qualify-leads",
      "name": "Lead Qualification",
      "status": "active",
      "exposure_policy": "org",
      "invocation_mode": "sync",
      "version": "1.0.0",
      "agent_card_url": "/.well-known/agent-card.json?interface=qualify-leads&workspace=sales-team"
    }]
  }
  ```
- Supports query params: `?status=active`, `?exposure=org`, `?workspace={id}`
- Optional: include A2A Agent Card URL for each interface so consumers can fetch the public card

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Authenticated users see interfaces from their workspaces + org/public from others
- [ ] Unauthenticated requests return 401
- [ ] Response includes workspace/blueprint context metadata
- [ ] Filtering by status and exposure works

**Verify:**

```bash
go test ./internal/agents/... -count=1 -run TestCatalog
```

---

### Task 8: Server Wiring

**Objective:** Wire interface handlers and A2A discovery endpoint into `cmd/server/main.go`.

**Dependencies:** Task 4 (handler), Task 6 (discovery), Task 7 (catalog)

**Files:**

- Modify: `cmd/server/main.go` — add public A2A route + extend agents registration

**Key Decisions / Notes:**

- Public A2A route (registered BEFORE SPA catch-all, outside auth middleware):
  ```go
  // A2A Agent Card discovery (public, no auth required)
  r.Get("/.well-known/agent-card.json", agents.HandleAgentCardDiscovery(agentStore))
  ```
- Interface routes registered inside existing `agentHandler.RegisterRoutes(r)` — no separate handler construction needed
- Catalog route registered inside the authenticated route group:
  ```go
  // Catalog (inside auth middleware group)
  r.Get("/catalog/agents", agentHandler.HandleCatalog)
  ```

**Definition of Done:**

- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Server compiles and starts
- [ ] `GET /.well-known/agent-card.json` accessible without auth
- [ ] `GET /api/v1/catalog/agents` requires auth

**Verify:**

```bash
go build ./cmd/server/ && go test ./internal/agents/... -count=1
```

---

### Task 9: Frontend TypeScript API Client

**Objective:** Create TypeScript interfaces and API client for workspace interfaces and catalog.

**Dependencies:** Task 8 (endpoints exist)

**Files:**

- Create: `web/src/api/interfaces.ts`

**Key Decisions / Notes:**

- TypeScript interfaces:
  ```typescript
  export interface WorkspaceInterface {
    id: string; workspace_id: string; blueprint_version_id: string;
    slug: string; name: string; description: string;
    status: string; invocation_mode: string;
    exposure_policy: string; input_schema: Record<string, unknown> | null;
    output_schema: Record<string, unknown> | null;
    blueprint_name?: string; version_string?: string;
    workspace_name?: string;
    created_at: string; updated_at: string;
  }
  export interface A2AAgentCard {
    name: string; description: string; version: string; url: string;
    capabilities: Record<string, boolean>;
    skills: A2ASkill[];
  }
  ```
- API methods: `listInterfaces(wsId)`, `createInterface(wsId, data)`, `getInterface(wsId, id)`, `updateInterface(wsId, id, data)`, `deleteInterface(wsId, id)`, `listCatalog(params?)`, `getAgentCard(slug, workspace?)`
- Follow `web/src/api/agents.ts` pattern

**Definition of Done:**

- [ ] All tests pass
- [ ] No TypeScript compilation errors
- [ ] API client exports all CRUD + catalog + discovery methods

**Verify:**

```bash
cd web && npx tsc --noEmit --skipLibCheck
```

---

### Task 10: Contract Validation and E2E Test

**Objective:** Add E2E test exercising the full lifecycle: create blueprint → publish version → create interface → verify Agent Card discovery → verify catalog.

**Dependencies:** Task 8 (wiring)

**Files:**

- Create: `test/e2e/interfaces_test.go`

**Key Decisions / Notes:**

- Test flow:
  1. Authenticate as alice
  2. Create workspace
  3. Create blueprint + publish version
  4. Create interface tied to version (exposure: `workspace`)
  5. Verify `GET /.well-known/agent-card.json` does NOT include workspace-exposed interface
  6. Update interface exposure to `public`, status to `active`
  7. Verify `GET /.well-known/agent-card.json?interface={slug}&workspace={slug}` returns a single valid Agent Card object
  8. Verify Agent Card has correct A2A structure (name, version, url, skills, capabilities)
  9. Verify `GET /api/v1/catalog/agents` includes the interface
  10. Delete interface, verify Agent Card returns 404
  11. Clean up

**Definition of Done:**

- [ ] All tests pass
- [ ] E2E test compiles with `e2e` build tag
- [ ] Full lifecycle test exercises discovery, catalog, and Agent Card projection
- [ ] A2A Agent Card structure validated against required fields

**Verify:**

```bash
go test ./test/e2e/ -run TestE2E_Interface -v -timeout 60s -tags e2e
```

## Recommended Next Steps

After this plan:

1. **Runs + execution history** — implement SendMessage / invocation, Run entity, execution state, billing attribution
2. **Scheduling/triggers** — consumer-local schedules tied to installs
3. **Extended Agent Card** — auth-tiered discovery with additional private skills

## Deferred Ideas

- Multi-interface per blueprint version
- Interface versioning independent of blueprint version
- A2A SendMessage / SendStreamingMessage implementation
- Extended authenticated Agent Card (auth-tiered discovery)
- Interface health checks / status monitoring
- Interface analytics (discovery counts, invocation counts)
- Agent Card caching / ETags for client-side cache validation
