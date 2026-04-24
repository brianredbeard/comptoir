# MCP Admin And Prompts CRUD Authorization Hardening

Created: 2026-04-23
Status: PENDING
Approved: No
Type: Feature

## Summary

**Goal:** Close the remaining authorization gaps on MCP admin endpoints and prompt CRUD that were identified but scoped out of the principal normalization plan.

**Context:** The principal normalization spec (2026-04-23-keycloak-spicedb-request-authorization.md) established `PrincipalFromContext`, `authz.RequirePermission`, and workspace capability permissions. However, two endpoint families were left without proper workspace-scoped authorization:

1. MCP server creation, allowed-hosts configuration (both read and write), and the server lifecycle have no permission check beyond authentication.
2. Prompt create/get/update/delete have no workspace-scoped permission checks, and the data model allows workspace-less prompts whose authorization semantics are undefined.

These are pre-existing gaps that became more visible once the principal contract was normalized.

## Design Decisions (resolve before implementation)

### D1. MCP server creation and workspace association

**Current state:** `POST /mcp/servers` (`internal/mcpctrl/handler.go:80`) creates a standalone `mcp_server_definitions` row and grants the caller `admin` on the new resource (`handler.go:111`). Workspace association is a separate table (`internal/platform/db/migrations/000025_create_mcp_workspace_servers.up.sql:6`) managed independently.

**Decision needed:** Does `POST /mcp/servers` also write the workspace association atomically, or does it remain a two-step process?

| Option | Trade-off |
|--------|-----------|
| **A. Atomic create + associate** — `workspace_id` required in create body; handler writes both `mcp_server_definitions` row and `mcp_workspace_servers` row in a single transaction; authorization checks `workspace:manage_integrations` before insert | Clean API, no orphaned server definitions, workspace context always available for authorization |
| **B. Keep two-step** — create remains global, a separate `POST /mcp/servers/{id}/workspaces` associates to workspaces; authorization deferred to the association step | Backward compatible, but leaves a window where server definitions exist without workspace context and no admin-level gate on creation |

### D2. Allowed-hosts scope

**Current state:** `GET /mcp/config/allowed-hosts` (`internal/mcpctrl/handler.go:283`) returns the full SSRF allowlist with no auth check at all. `PUT /mcp/config/allowed-hosts` (`handler.go:303`) only checks for authentication.

**Decision needed:** Is this a global admin operation or workspace-scoped?

| Option | Trade-off |
|--------|-----------|
| **A. System admin** — require a platform-admin role (e.g. `system:manage_config` or membership in an admin group) | Matches intent: SSRF allowlist is a global security control, not workspace-scoped |
| **B. Workspace admin** — tie to a specific workspace's `manage_integrations` | Doesn't make sense conceptually: the allowlist is global, not per-workspace |

### D3. Global prompts authorization model

**Current state:** `PromptTemplate.WorkspaceID` is `*uuid.UUID` (`pkg/models/prompt.go:10`), and the schema allows NULL (`internal/platform/db/migrations/000012_create_prompt_templates.up.sql`). `GET /prompts` without `workspace_id` returns all prompts (`internal/prompts/handler.go:90`). `GET /prompts/commands` returns all enabled slash commands globally (`internal/prompts/handler.go:191`).

**Decision needed:** Are global (workspace-less) prompts a supported concept?

| Option | Trade-off |
|--------|-----------|
| **A. All prompts require workspace** — make `workspace_id` non-nullable; migrate existing NULL-workspace prompts to the creator's personal workspace; all CRUD checks `workspace:use_prompts` or `workspace:view` | Simple authorization model, no special-case paths |
| **B. Global prompts are admin-managed** — prompts with `workspace_id = NULL` are system-level; only platform admins can create/edit/delete them; any authenticated principal can read them; workspace-scoped prompts use standard workspace permissions | Preserves the global prompt concept for shared templates, but adds a second authorization path |
| **C. Global prompts are read-only public** — no one creates new global prompts through the API; they come from seed data or admin tooling; the API only manages workspace-scoped prompts | Simplest to implement, but limits flexibility |

## Acceptance Criteria

### MCP Admin Authorization

- [ ] `GET /mcp/config/allowed-hosts` requires authentication (currently returns full allowlist with no auth check — `internal/mcpctrl/handler.go:283`)
- [ ] `PUT /mcp/config/allowed-hosts` requires system-admin permission (or chosen D2 option)
- [ ] `POST /mcp/servers` requires `workspace:manage_integrations` on the target workspace (requires D1 decision on whether `workspace_id` is in the create body or association is atomic)
- [ ] If D1.A chosen: handler writes `mcp_workspace_servers` association in the same transaction as creation
- [ ] If D1.A chosen: created server definitions without workspace association are not possible through the API
- [ ] Negative test: unauthenticated `GET /mcp/config/allowed-hosts` returns 401
- [ ] Negative test: non-admin principal creating MCP server returns 403
- [ ] Negative test: non-admin principal mutating allowed hosts returns 403

### Prompt CRUD Authorization

- [ ] D3 decision resolved and documented
- [ ] `POST /prompts` requires `workspace:use_prompts` on the target workspace when `workspace_id` is set
- [ ] `POST /prompts` with no `workspace_id`: behavior matches D3 decision (reject, require admin, or disallow)
- [ ] `GET /prompts/{id}` requires `workspace:view` when the prompt has a workspace (fetch prompt, then check)
- [ ] `GET /prompts/{id}` for global prompts: behavior matches D3 decision
- [ ] `PUT /prompts/{id}` requires `workspace:edit` on the prompt's workspace
- [ ] `DELETE /prompts/{id}` requires `workspace:edit` on the prompt's workspace
- [ ] `GET /prompts` without `workspace_id` (`internal/prompts/handler.go:90`): behavior matches D3 decision (return all? require auth? filter by accessible workspaces?)
- [ ] `GET /prompts/commands` (`internal/prompts/handler.go:191`): behavior matches D3 decision
- [ ] Negative test: unauthorized principal reading/writing workspace-scoped prompts returns 403
- [ ] Negative test: non-admin principal creating/editing global prompts returns 403 (if D3.B chosen)

## File Map

### MCP

- `internal/mcpctrl/handler.go` — HandleCreate, HandleGetAllowedHosts, HandleSetAllowedHosts
- `internal/mcpctrl/handler_test.go` — negative permission tests
- `pkg/models/mcp.go` — possibly add WorkspaceID to MCPServerDefinition (if D1.A)
- `internal/mcpctrl/store.go` — atomic create + associate (if D1.A)

### Prompts

- `internal/prompts/handler.go` — HandleCreate, HandleGet, HandleList, HandleUpdate, HandleDelete, HandleListCommands
- `internal/prompts/handler_test.go` — negative permission tests
- `pkg/models/prompt.go` — possibly make WorkspaceID non-nullable (if D3.A)
- Migration for non-nullable WorkspaceID (if D3.A)

## Inherited Test Debt from Principal Normalization

The following gaps were identified during the principal normalization spec but belong here because they require either design decisions (D1-D3) or real database infrastructure:

- **Integration tests for 000044 migration**: Service-account create flows (workspace, blueprint, version, install, schedule) need to be verified against the migrated schema with real pgx, not just pgxmock. The unit tests prove handler acceptance with mock stores, but not that `INSERT ... (created_by) VALUES (NULL)` succeeds against the actual DDL. This requires a test database setup similar to `internal/rebac/client_integration_test.go`.
- **Middleware bearer token propagation**: Current tests verify `WithAccessToken`/`AccessTokenFromContext` helpers in isolation. Full middleware-chain tests that prove the middleware writes tokens on all four live bearer auth paths (PAT, OIDC user bearer, OIDC service account bearer, and fallback bearer validation) would require mocking the PAT store and OIDC provider together.
- **End-to-end authz flow**: No test currently drives an authenticated service-account request through middleware into a real handler and verifies both permission checks and actor attribution together. The coverage is unit-sliced (middleware tests, authz tests, handler tests each test their layer).

## Required Test Coverage

### MCP Admin Tests (`internal/mcpctrl/handler_test.go`)

Existing coverage at handler_test.go:114 has create/delete/tool-list tests. Add:

- `POST /mcp/servers` denied without `workspace:manage_integrations` (negative)
- `POST /mcp/servers` success with manage_integrations (positive)
- If D1.A: missing `workspace_id` in create body returns 400
- If D1.A: invalid `workspace_id` returns 400
- If D1.A: forbidden workspace returns 403
- If D1.A: success path writes both `mcp_server_definitions` and `mcp_workspace_servers` rows
- If D1.A: rollback behavior if one write succeeds and the other fails
- `GET /mcp/config/allowed-hosts` unauthenticated returns 401
- `GET /mcp/config/allowed-hosts` authenticated succeeds
- `PUT /mcp/config/allowed-hosts` non-admin returns 403
- `PUT /mcp/config/allowed-hosts` admin succeeds
- Service-account principal behavior on all MCP admin endpoints
- Contract test for global-vs-workspace MCP design decision (lock in the chosen behavior)

### Prompt CRUD Auth Tests (`internal/prompts/handler_test.go`)

Existing coverage at handler_test.go:110 is mostly syntax and happy-path CRUD. Add:

- `POST /prompts` forbidden without `use_prompts` on target workspace (negative)
- `POST /prompts` success with `use_prompts` (positive)
- `GET /prompts/{id}` forbidden when caller lacks workspace access (negative)
- `GET /prompts/{id}` not-found when prompt doesn't exist (existing but verify with authz)
- `PUT /prompts/{id}` forbidden without edit permission (negative)
- `DELETE /prompts/{id}` forbidden without edit permission (negative)
- `GET /prompts` without `workspace_id`: behavior matches D3 decision
- `GET /prompts/commands`: behavior matches D3 decision
- Service-account principal access to workspace-scoped prompts
- Once D3 is resolved:
  - Global prompt creation: allowed or forbidden (depends on decision)
  - Global prompt read/update/delete rules
  - Whether `/prompts/commands` includes global-only, workspace-only, or both depending on caller context
