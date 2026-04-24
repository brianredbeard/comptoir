# Keycloak And SpiceDB Request Authorization Implementation Plan

Created: 2026-04-23
Status: VERIFIED
Approved: Yes
Iterations: 2
Worktree: No
Type: Feature

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

## Summary

**Goal:** Make every authenticated request use one normalized principal contract, one SpiceDB permission check path, and one audit/accounting envelope across web, CLI, PAT, and future service-account flows.

**Architecture:** Keep Keycloak as the authentication authority and SpiceDB as the authorization authority. Introduce a request-scoped `PrincipalContext`, move workspace-scoped capabilities into the SpiceDB schema, add an authorization helper that hides subject translation from handlers, then roll the new contract through the highest-risk endpoints first: MCP, workspaces, documents, prompts, agents, and usage. Preserve backward compatibility for existing `auth.UserFromContext()` callers during the migration so feature work can land incrementally.

**Tech Stack:** Go, Chi, Keycloak/OIDC, PAT auth, SpiceDB/Authzed, PostgreSQL migrations, pgx/pgxmock, existing audit logger, existing CLI PKCE login flow

---

## Why This Plan Exists

The application already has the right building blocks, but they are not assembled into one coherent access-control system:

- `internal/auth/middleware.go` authenticates sessions, PATs, and OIDC bearer tokens, but only injects a user into context.
- `deploy/dev/spicedb/schema.zed` models users, teams, workspaces, conversations, documents, prompts, and MCP servers, but it has no first-class `service_account` subject and no workspace capability permissions like `use_tools` or `run_agents`.
- `internal/mcpctrl/handler.go` exposes `GET /mcp/tools?workspace_id=...` without an authorization check, even though the endpoint reveals workspace-scoped capabilities.
- `internal/mcp/tool_loop.go` checks `mcp_server:invoke` directly for a `user`, which prevents future service-account callers and bypasses the larger workspace capability model.
- `internal/usage/store.go` and `internal/audit/*` already track workspace-centric chargeback and actor metadata, but they do not consistently capture auth method or non-user actors.

The result is drift:

- web and CLI authenticate differently, but handlers do not normalize them into one actor contract;
- PAT scopes act as a side-channel instead of a limiter layered on top of SpiceDB;
- some handlers authorize at the resource root, some at workspace, and some not at all;
- audit and accounting know *who* and *which workspace* only in partial slices of the product.

This plan fixes that by standardizing the request pipeline:

1. authenticate
2. resolve principal
3. resolve target workspace/resource
4. authorize in SpiceDB
5. execute business logic
6. audit
7. account for usage when applicable

## Design Decisions

### D1. Keycloak remains the single authentication authority

- Browser users authenticate through OIDC and server-side sessions.
- Human CLI users authenticate through PKCE and bearer tokens from `cmd/cli/login.go`.
- Automation uses Keycloak client credentials and resolves to a first-class `service_account` principal.
- PATs remain delegated user credentials, not separate principals.

### D2. Workspace is the root authorization object

Resource-specific permissions remain for objects like `conversation` and `document`, but workspace-level capabilities become the policy root for:

- tool use
- prompt use
- document use
- agent execution
- integration administration
- billing visibility

### D3. PAT scopes are a limiter, not a parallel authorization system

The effective permission for a PAT-authenticated request is:

`principal permissions from SpiceDB` intersected with `PAT scopes from context`

No handler should authorize a PAT request by scope alone.

### D4. Backward compatibility is required during migration

Existing callers of `auth.UserFromContext()` must keep working while new code adopts `auth.PrincipalFromContext()`.

### D5. Audit actor and billing owner are distinct concepts

- Actor: the authenticated user or service account that made the request.
- Billing workspace: the workspace that incurred the usage charge.
- A service account acting in a workspace is still billed to the workspace, not to a human user.

## Target Request Contract

Every authenticated request should end up with this shape in context:

```go
type PrincipalType string

const (
	PrincipalUser           PrincipalType = "user"
	PrincipalServiceAccount PrincipalType = "service_account"
)

type AuthMethod string

const (
	AuthMethodSession          AuthMethod = "session"
	AuthMethodOIDCBearer       AuthMethod = "oidc_bearer"
	AuthMethodPAT              AuthMethod = "pat"
	AuthMethodClientCredential AuthMethod = "client_credentials"
)

type PrincipalContext struct {
	PrincipalType PrincipalType
	PrincipalID   string

	UserID           *uuid.UUID
	ServiceAccountID *uuid.UUID

	AuthMethod AuthMethod
	Scopes     []string

	KeycloakSubject  string
	KeycloakClientID *string
}
```

Handler rules:

- Use `auth.PrincipalFromContext()` for authorization and audit.
- Use `auth.UserFromContext()` only where the domain truly requires a local user row.
- Use a helper to convert `PrincipalContext` into the correct SpiceDB subject tuple.

## Target SpiceDB Schema Vocabulary

The schema should move toward this model:

```zed
definition user {}

definition service_account {}

definition team {
  relation member: user | service_account
  relation maintainer: user | service_account
  permission manage = maintainer
}

definition workspace {
  relation owner: user | service_account
  relation admin: user | service_account | team#member
  relation editor: user | service_account | team#member
  relation viewer: user | service_account | team#member
  relation tool_user: user | service_account | team#member
  relation prompt_user: user | service_account | team#member
  relation document_user: user | service_account | team#member
  relation agent_runner: user | service_account | team#member
  relation integration_admin: user | service_account | team#member
  relation billing_viewer: user | service_account | team#member

  permission manage = owner + admin
  permission edit = manage + editor
  permission view = edit + viewer
  permission use_tools = manage + tool_user
  permission use_prompts = manage + prompt_user
  permission use_documents = manage + document_user
  permission run_agents = manage + agent_runner
  permission manage_integrations = manage + integration_admin
  permission view_billing = manage + billing_viewer
}

definition mcp_server {
  relation workspace: workspace
  permission manage = workspace->manage_integrations
  permission invoke = workspace->use_tools
  permission view = invoke + manage
}
```

Equivalent workspace projections should be used for prompt templates, documents, agent runs, installs, schedules, and interfaces.

## Permission Map

Use this table as the source of truth while converting handlers:

| Endpoint family | Permission |
|---|---|
| `GET /workspaces/{id}` | `workspace:view` |
| `PUT /workspaces/{id}` | `workspace:manage` |
| `DELETE /workspaces/{id}` | `workspace:manage` |
| `GET /workspaces/{id}/members` | `workspace:view` |
| `POST/DELETE /workspaces/{id}/members` | `workspace:manage` |
| `GET /documents?workspace_id=...` | `workspace:view` |
| `POST /documents` | `workspace:use_documents` |
| `GET/DELETE /documents/{id}` | `document:view` / `document:manage` |
| `GET /prompts?workspace_id=...` | `workspace:view` |
| `POST/PUT /prompts` | `workspace:use_prompts` or `workspace:edit` depending mutation |
| `GET /mcp/tools?workspace_id=...` | `workspace:use_tools` |
| `POST /mcp/servers` | `workspace:manage_integrations` for the target workspace |
| `POST /mcp/servers/{id}/invoke` | `mcp_server:invoke` |
| chat streaming with tool loop | `workspace:use_tools` and per-server `mcp_server:invoke` |
| agent run creation | `workspace:run_agents` |
| usage endpoints | `workspace:view_billing` for workspace-scoped views |

## File And Responsibility Map

### Auth and principal normalization

- Create: `internal/auth/principal.go`
  - `PrincipalType`, `AuthMethod`, `PrincipalContext`, and helper methods
- Modify: `internal/auth/context.go`
  - add `WithPrincipal`, `PrincipalFromContext`, and keep `WithUser` / `UserFromContext`
- Modify: `internal/auth/middleware.go`
  - resolve all auth mechanisms into `PrincipalContext`
- Modify: `internal/auth/middleware_test.go`
  - cover session, PAT, bearer, and service-account flows

### Authorization helper layer

- Create: `internal/authz/authorize.go`
  - shared helper for SpiceDB subject translation and permission checks
- Create: `internal/authz/authorize_test.go`
  - verify user vs service-account subject mapping and PAT scope limiting
- Modify: `internal/rebac/types.go`
  - add optional caveat-free subject helpers only if needed; keep request type stable where possible

### SpiceDB schema and relationship bootstrapping

- Modify: `deploy/dev/spicedb/schema.zed`
  - add `service_account` and workspace capability permissions
- Modify: `internal/auth/groupsync.go`
  - keep team sync compatible with future non-user members
- Modify: `internal/mcpctrl/handler.go`
  - write workspace relationship for new MCP servers instead of isolated per-server admin ACLs
- Modify: `internal/chat/handler.go`
  - keep workspace/conversation relationships aligned with the new schema

### High-risk handler rollout

- Modify: `internal/mcpctrl/handler.go`
- Modify: `internal/mcp/tool_loop.go`
- Modify: `internal/documents/handler.go`
- Modify: `internal/prompts/handler.go`
- Modify: `internal/collab/handler.go`
- Modify: `internal/collab/member_handler.go`
- Modify: `internal/agents/handler*.go`
- Modify: `internal/usage/handler.go`
- Modify related `*_test.go` files

### Audit and accounting envelope

- Modify: `internal/audit/types.go`
  - keep schema-compatible event shape but standardize detail payload fields
- Modify: `internal/audit/middleware.go`
  - add helper for principal-aware audit payload construction
- Modify: `internal/usage/store.go`
  - extend usage recording to capture actor principal/auth method metadata
- Create: `internal/platform/db/migrations/0000xx_extend_audit_and_usage_actor_metadata.up.sql`
- Create: `internal/platform/db/migrations/0000xx_extend_audit_and_usage_actor_metadata.down.sql`

### Service accounts

- Create: `internal/auth/service_account.go`
  - local representation of service accounts resolved from Keycloak client credentials
- Create: `internal/auth/service_account_test.go`
- Modify: `internal/auth/provider.go`
  - expose enough token info to distinguish human bearer tokens from client-credentials tokens
- Modify: `internal/auth/oidc.go`
  - parse `azp` / `client_id`-style claims needed for service-account identification
- Modify: `cmd/cli/login.go`
  - no change for human login; document that automation uses a separate service-account path

## Task 1: Normalize Principal Context In Auth Middleware

**Files:**
- Create: `internal/auth/principal.go`
- Modify: `internal/auth/context.go`
- Modify: `internal/auth/middleware.go`
- Test: `internal/auth/middleware_test.go`
- Test: `internal/auth/auth_test.go`

- [ ] **Step 1: Write failing tests for principal injection across auth methods**

Add table-driven cases to `internal/auth/middleware_test.go` covering:

```go
func TestMiddleware_StoresPrincipalForSession(t *testing.T) {}
func TestMiddleware_StoresPrincipalForPAT(t *testing.T) {}
func TestMiddleware_StoresPrincipalForOIDCBearer(t *testing.T) {}
```

Each test should assert:

- `auth.PrincipalFromContext(r.Context())` is not `nil`
- session resolves `AuthMethodSession`
- PAT resolves `AuthMethodPAT` and keeps scopes
- bearer resolves `AuthMethodOIDCBearer`
- `auth.UserFromContext(r.Context())` still works for user-backed flows

- [ ] **Step 2: Run auth middleware tests and confirm failure**

Run:

```bash
go test ./internal/auth -run 'TestMiddleware_StoresPrincipal|TestMiddleware_NoAuth' -count=1
```

Expected:

- build or assertion failure because `PrincipalFromContext` and principal injection do not exist yet

- [ ] **Step 3: Add the principal model and context helpers**

Create `internal/auth/principal.go` with:

```go
package auth

type PrincipalType string
type AuthMethod string

const (
	PrincipalUser PrincipalType = "user"
	PrincipalServiceAccount PrincipalType = "service_account"
)

const (
	AuthMethodSession AuthMethod = "session"
	AuthMethodOIDCBearer AuthMethod = "oidc_bearer"
	AuthMethodPAT AuthMethod = "pat"
	AuthMethodClientCredential AuthMethod = "client_credentials"
)
```

Extend `internal/auth/context.go` with:

```go
func WithPrincipal(ctx context.Context, p *PrincipalContext) context.Context
func PrincipalFromContext(ctx context.Context) *PrincipalContext
```

Do not remove `WithUser` or `UserFromContext`.

- [ ] **Step 4: Update middleware to always set a principal**

Modify `internal/auth/middleware.go` so each successful auth path does this before calling the next handler:

```go
ctx := WithPrincipal(r.Context(), principal)
ctx = WithUser(ctx, user) // only when a local user exists
ctx = WithScopes(ctx, scopes) // PAT only
```

Rules:

- session, PAT, and human OIDC bearer resolve to `PrincipalUser`
- PAT stores scopes in both `PrincipalContext.Scopes` and the legacy scopes context
- service-account handling is stubbed for now: if bearer validation returns a non-human client principal, store `PrincipalServiceAccount` even before any service-account DB row exists

- [ ] **Step 5: Run auth tests and verify they pass**

Run:

```bash
go test ./internal/auth -count=1
```

Expected:

```text
ok  	github.com/redhat/chatplatform/internal/auth
```

- [ ] **Step 6: Commit the auth foundation**

Run:

```bash
git add internal/auth/principal.go internal/auth/context.go internal/auth/middleware.go internal/auth/middleware_test.go internal/auth/auth_test.go
git commit -m "feat: normalize authenticated principal context"
```

## Task 2: Add A Shared Authorization Helper And PAT Scope Limiting

**Files:**
- Create: `internal/authz/authorize.go`
- Test: `internal/authz/authorize_test.go`
- Modify: `internal/auth/scopes.go`
- Modify: `internal/rebac/types.go` only if helper ergonomics require it

- [ ] **Step 0: Verify existing PAT scope vocabulary**

Read `internal/auth/scopes.go` and confirm that the scope names used in the permission-to-scope mapping (Step 4) match the existing PAT scope definitions. If they differ, update the mapping to use the real scope names. Document any misalignment as a note in this task.

- [ ] **Step 1: Write failing tests for subject mapping and PAT limiting**

Create `internal/authz/authorize_test.go` with tests for:

```go
func TestRequirePermission_UserPrincipal(t *testing.T) {}
func TestRequirePermission_ServiceAccountPrincipal(t *testing.T) {}
func TestRequirePermission_PATScopeDeniesBeforeChecker(t *testing.T) {}
```

The PAT test should assert that a missing scope returns a forbidden error without invoking the checker mock.

- [ ] **Step 2: Run the new authz tests and confirm failure**

Run:

```bash
go test ./internal/authz -count=1
```

Expected:

- package or symbol failure because the helper package does not exist yet

- [ ] **Step 3: Implement the authorization helper**

Create `internal/authz/authorize.go` with a small surface:

```go
type Target struct {
	ResourceType string
	ResourceID   string
	Permission   string
	RequiredScope string
}

func RequirePermission(ctx context.Context, checker rebac.Checker, target Target) error
```

Behavior:

- read `PrincipalContext` from context
- map it to SpiceDB subject type/id
- if `RequiredScope` is set and auth method is PAT, enforce scope first
- call `checker.Check()` only after scope gating passes

- [ ] **Step 4: Make the PAT scope mapping explicit**

In `internal/authz/authorize.go`, use a narrow mapping such as:

```go
var scopeByPermission = map[string][]string{
	"view":   {"chat:read", "workspace:read", "documents:read"},
	"edit":   {"chat:write", "workspace:write", "documents:write"},
	"manage": {"admin"},
}
```

Keep this minimal and documented. The point is to prevent PATs from bypassing the existing scope model while SpiceDB remains the primary gate.

- [ ] **Step 5: Run authz and auth tests**

Run:

```bash
go test ./internal/authz ./internal/auth -count=1
```

Expected:

```text
ok  	github.com/redhat/chatplatform/internal/authz
ok  	github.com/redhat/chatplatform/internal/auth
```

- [ ] **Step 6: Commit the helper layer**

Run:

```bash
git add internal/authz/authorize.go internal/authz/authorize_test.go internal/auth/scopes.go internal/rebac/types.go
git commit -m "feat: add shared authorization helper"
```

## Task 3: Expand The SpiceDB Schema To Workspace Capability Permissions

**Files:**
- Modify: `deploy/dev/spicedb/schema.zed`
- Test: `internal/mcpctrl/handler_test.go`
- Test: `internal/mcp/tool_loop_test.go`
- Test: `internal/chat/handler_crud_test.go`

- [ ] **Step 1: Write failing tests for workspace tool authorization**

Add tests to `internal/mcpctrl/handler_test.go` for:

```go
func TestHandleListAvailableTools_RequiresWorkspaceUseTools(t *testing.T) {}
func TestHandleListAvailableTools_ForbiddenWhenCheckerDenies(t *testing.T) {}
```

Add a tool-loop test to `internal/mcp/tool_loop_test.go` asserting the checker receives the new subject type and permission path for tool invocation.

- [ ] **Step 2: Run MCP tests and confirm failure**

Run:

```bash
go test ./internal/mcpctrl ./internal/mcp -count=1
```

Expected:

- handler returns `200` without authorization or checker receives the old `user`-only tuple

- [ ] **Step 3: Update the SpiceDB schema**

Modify `deploy/dev/spicedb/schema.zed` to:

- add `definition service_account {}`
- allow `service_account` anywhere `user` is currently valid for workspace-centric permissions
- add workspace capability permissions:
  - `use_tools`
  - `use_prompts`
  - `use_documents`
  - `run_agents`
  - `manage_integrations`
  - `view_billing`
- anchor `mcp_server` to `workspace`

Keep `conversation`, `document`, and `prompt_template` relationships deriving from `workspace`.

- [ ] **Step 4: Update MCP handlers and tool loop to use the new permission vocabulary**

In `internal/mcpctrl/handler.go`:

- require an authenticated principal for `HandleListAvailableTools`
- check `workspace:use_tools` before calling `GetToolsForConversation`

In `internal/mcp/tool_loop.go`:

- stop hard-coding `SubjectType: "user"`
- derive the subject from `PrincipalContext`
- keep per-server `invoke` checks so server disablement and workspace routing still work

- [ ] **Step 5: Run MCP and chat tests**

Run:

```bash
go test ./internal/mcpctrl ./internal/mcp ./internal/chat -count=1
```

Expected:

```text
ok  	github.com/redhat/chatplatform/internal/mcpctrl
ok  	github.com/redhat/chatplatform/internal/mcp
ok  	github.com/redhat/chatplatform/internal/chat
```

- [ ] **Step 6: Commit the schema and MCP authorization change**

Run:

```bash
git add deploy/dev/spicedb/schema.zed internal/mcpctrl/handler.go internal/mcpctrl/handler_test.go internal/mcp/tool_loop.go internal/mcp/tool_loop_test.go
git commit -m "feat: authorize workspace tool access through spicedb"
```

## Task 4: Convert Workspace-Scoped Handlers To The Shared Authorization Contract

**Files:**
- Modify: `internal/documents/handler.go`
- Modify: `internal/documents/handler_test.go`
- Modify: `internal/prompts/handler.go`
- Modify: `internal/prompts/handler_test.go`
- Modify: `internal/collab/handler.go`
- Modify: `internal/collab/handler_test.go`
- Modify: `internal/collab/member_handler.go`
- Modify: `internal/collab/member_handler_test.go`
- Modify: `internal/agents/handler.go`
- Modify: `internal/agents/handler_runs.go`
- Modify: `internal/agents/handler_schedules.go`
- Modify: `internal/agents/handler_interfaces.go`
- Modify related `*_test.go`

- [ ] **Step 1: Write failing tests for the current authorization gaps**

Add or extend tests to prove that:

- documents require `workspace:view`, `document:view`, and `document:manage`
- prompts require `workspace:view` and `workspace:use_prompts`
- workspace get/update/delete/member changes require `workspace:view` or `workspace:manage`
- agent run creation requires `workspace:run_agents`
- usage workspace filters require `workspace:view_billing`

Suggested test names:

```go
func TestUploadDocument_ForbiddenWithoutWorkspaceUseDocuments(t *testing.T) {}
func TestHandleListPrompts_ForbiddenWithoutWorkspaceView(t *testing.T) {}
func TestHandleDeleteWorkspace_ForbiddenWithoutManage(t *testing.T) {}
func TestCreateRun_ForbiddenWithoutRunAgents(t *testing.T) {}
```

- [ ] **Step 2: Run the affected packages and confirm failure**

Run:

```bash
go test ./internal/documents ./internal/prompts ./internal/collab ./internal/agents ./internal/usage -count=1
```

Expected:

- at least one handler still returns success or wrong status because it has no authorization gate or uses the old direct user check

- [ ] **Step 3: Replace direct `checker.Check()` calls with the shared helper**

In each handler package:

- read `auth.PrincipalFromContext()`
- resolve workspace or resource ID early
- call `authz.RequirePermission(...)`
- stop building raw `SubjectType: "user"` tuples in handlers

Concrete examples:

```go
if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
	ResourceType: "workspace",
	ResourceID: workspaceID.String(),
	Permission: "use_documents",
	RequiredScope: "documents:write",
}); err != nil {
	api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
	return
}
```

- [ ] **Step 4: Re-run the affected package tests**

Run:

```bash
go test ./internal/documents ./internal/prompts ./internal/collab ./internal/agents ./internal/usage -count=1
```

Expected:

```text
ok  	github.com/redhat/chatplatform/internal/documents
ok  	github.com/redhat/chatplatform/internal/prompts
ok  	github.com/redhat/chatplatform/internal/collab
ok  	github.com/redhat/chatplatform/internal/agents
ok  	github.com/redhat/chatplatform/internal/usage
```

- [ ] **Step 5: Smoke-test the full backend suite**

Run:

```bash
go test ./... -count=1
```

Expected:

- full Go suite passes with the new authorization helper in place

- [ ] **Step 6: Commit the handler rollout**

Run:

```bash
git add internal/documents internal/prompts internal/collab internal/agents internal/usage
git commit -m "feat: standardize workspace authorization checks"
```

## Task 5: Standardize Audit And Usage Attribution

**Files:**
- Modify: `internal/audit/middleware.go`
- Modify: `internal/audit/types.go`
- Modify: `internal/audit/middleware_test.go`
- Modify: `internal/usage/store.go`
- Modify: `internal/usage/store_test.go`
- Create: `internal/platform/db/migrations/0000xx_extend_audit_and_usage_actor_metadata.up.sql`
- Create: `internal/platform/db/migrations/0000xx_extend_audit_and_usage_actor_metadata.down.sql`

- [ ] **Step 0: Determine migration number**

Run `ls -1 internal/platform/db/migrations/*.up.sql | tail -1` to find the highest existing migration number. Increment by 1 and use that number for the new migration files in this task, replacing the `0000xx` placeholder.

- [ ] **Step 1: Write failing tests for actor metadata persistence**

Add tests covering:

```go
func TestLogEventWithPrincipalDetail(t *testing.T) {}
func TestRecordUsage_PersistsActorAndBillingMetadata(t *testing.T) {}
```

Audit detail should include:

- `principal_type`
- `principal_id`
- `auth_method`
- `workspace_id`
- `permission_checked`

Usage persistence should include:

- actor principal type/id
- auth method
- billing workspace snapshot

- [ ] **Step 2: Run audit and usage tests and confirm failure**

Run:

```bash
go test ./internal/audit ./internal/usage -count=1
```

Expected:

- missing columns, missing fields, or mismatched SQL expectations

- [ ] **Step 3: Extend schema and write-paths**

Create a migration that adds:

- `actor_principal_type` and `actor_principal_id` to `token_usage`
- `auth_method` to `token_usage`

Do **not** add duplicate actor columns to `audit_log`; that table already has `actor_type` and `actor_id`. Instead, standardize the event detail payload so handlers do not invent their own field names.

In `internal/usage/store.go`, change `Record` to accept or derive:

```go
type ActorMetadata struct {
	PrincipalType string
	PrincipalID   string
	AuthMethod    string
}
```

- [ ] **Step 4: Add a principal-aware audit helper**

In `internal/audit/middleware.go`, add:

```go
func PrincipalDetail(ctx context.Context, extra map[string]any) map[string]any
```

Use it from handlers when logging mutations so audit detail uses one field vocabulary.

- [ ] **Step 5: Run audit and usage tests**

Run:

```bash
go test ./internal/audit ./internal/usage -count=1
```

Expected:

```text
ok  	github.com/redhat/chatplatform/internal/audit
ok  	github.com/redhat/chatplatform/internal/usage
```

- [ ] **Step 6: Commit the audit/accounting envelope**

Run:

```bash
git add internal/audit internal/usage internal/platform/db/migrations
git commit -m "feat: capture principal metadata in audit and usage records"
```

## Task 6: Add First-Class Service Account Authentication

**Files:**
- Create: `internal/auth/service_account.go`
- Create: `internal/auth/service_account_test.go`
- Modify: `internal/auth/provider.go`
- Modify: `internal/auth/oidc.go`
- Modify: `internal/auth/middleware.go`
- Modify: `internal/auth/middleware_test.go`
- Modify: `deploy/dev/spicedb/schema.zed`

- [ ] **Step 1: Write failing tests for client-credentials bearer tokens**

Add tests covering:

```go
func TestMiddleware_StoresServiceAccountPrincipalForClientCredentials(t *testing.T) {}
func TestRequirePermission_ServiceAccountCanAuthorizeAgainstWorkspace(t *testing.T) {}
```

The middleware test should assert:

- no local user lookup is required for the principal to exist
- `PrincipalType == PrincipalServiceAccount`
- `AuthMethod == AuthMethodClientCredential`

- [ ] **Step 2: Run auth tests and confirm failure**

Run:

```bash
go test ./internal/auth ./internal/authz -count=1
```

Expected:

- bearer validation path cannot yet distinguish a user token from a client-credentials token

- [ ] **Step 3: Extend the provider contract to expose token subject type**

Modify `internal/auth/provider.go` and `internal/auth/oidc.go` so bearer validation returns enough normalized identity info to distinguish:

- human user subject
- service-account client principal

The provider-facing result should look like:

```go
type BearerIdentity struct {
	SubjectType PrincipalType
	Subject     string
	Email       string
	DisplayName string
	ClientID    string
	Groups      []string
}
```

- [ ] **Step 4: Add service-account principal mapping in middleware**

In `internal/auth/middleware.go`:

- when `BearerIdentity.SubjectType == PrincipalServiceAccount`, skip `users.UpsertFromOIDC`
- store `PrincipalContext` with `KeycloakClientID`
- leave `UserFromContext` empty for pure service-account requests

This keeps human and machine identities distinct.

- [ ] **Step 4b: Define service account workspace assignment path**

Service accounts need SpiceDB relationships to pass authorization checks. When a service account authenticates against a workspace endpoint for the first time, the handler or an onboarding flow must write the appropriate SpiceDB relationship (e.g., `workspace:<id>#viewer@service_account:<client_id>`). For now, document in `internal/auth/service_account.go` that workspace assignment is an administrative action — a workspace admin grants a service account access via the existing member management API (Task 4 handlers). Add a test verifying that `RequirePermission` returns forbidden for a service account with no workspace relationship.

- [ ] **Step 5: Re-run auth, authz, and MCP tests**

Run:

```bash
go test ./internal/auth ./internal/authz ./internal/mcpctrl ./internal/mcp -count=1
```

Expected:

```text
ok  	github.com/redhat/chatplatform/internal/auth
ok  	github.com/redhat/chatplatform/internal/authz
ok  	github.com/redhat/chatplatform/internal/mcpctrl
ok  	github.com/redhat/chatplatform/internal/mcp
```

- [ ] **Step 6: Commit service-account support**

Run:

```bash
git add internal/auth internal/authz deploy/dev/spicedb/schema.zed
git commit -m "feat: add service account principal support"
```

## Task 7: Document The Operational Contract For Web, CLI, PAT, And Automation

**Files:**
- Modify: `docs/guides/standard-deployment.md`
- Modify: `docs/guides/scaled-deployment.md`
- Modify: `docs/guides/local-mode.md`
- Modify: `docs/user-stories.md` only if auth stories need clarification
- Modify: `internal/platform/openapi/spec.go` if new protected endpoints or error shapes need updates

- [ ] **Step 1: Write documentation assertions as checklist items**

Document these exact runtime behaviors:

- web session requests authenticate as `user`
- CLI PKCE requests authenticate as `user`
- PAT requests authenticate as delegated `user`
- client-credentials requests authenticate as `service_account`
- workspace-scoped endpoints always require a permission check
- `/mcp/tools` requires `workspace:use_tools`

- [ ] **Step 2: Update the deployment and operator docs**

In `docs/guides/standard-deployment.md` and `docs/guides/scaled-deployment.md`, add:

- Keycloak confidential client requirements for automation
- the expectation that SpiceDB schema includes workspace capability permissions
- the distinction between actor identity and billing workspace

In `docs/guides/local-mode.md`, state explicitly that local mode uses a different auth provider and owner-all authorization, so service-account support is not part of LOCAL mode.

- [ ] **Step 3: Run lightweight verification**

Run:

```bash
go test ./internal/platform/openapi -count=1
```

Expected:

```text
ok  	github.com/redhat/chatplatform/internal/platform/openapi
```

- [ ] **Step 4: Commit the docs**

Run:

```bash
git add docs/guides docs/user-stories.md internal/platform/openapi/spec.go
git commit -m "docs: describe normalized authorization model"
```

## Verification Gaps

Manual review identified 4 critical issues requiring fixes:

| Gap | Type | Severity | Affected Files | Fix Description |
|-----|------|----------|----------------|-----------------|
| Service account misclassification | Security | High | internal/auth/oidc.go | Fix ValidateBearerTokenExtended: heuristic `clientID == azp` incorrectly marks regular user tokens as service accounts. Change to: service account ONLY when email is empty AND clientID present. Add regression test. |
| Member API cannot create service account relationships | Functional | High | internal/collab/handler.go, internal/collab/member_handler.go | Add SubjectType field to AddMemberRequest, support "service_account" in HandleAddMember and HandleRemoveMember. Add test verifying service account workspace assignment. |
| Incomplete handler migration for agents | Functional | High | internal/agents/handler_runs.go, handler_schedules.go, handler_interfaces.go | Replace remaining direct checker.Check calls with authz.RequirePermission. Update all UserFromContext checks to allow service accounts. |
| Audit logging hardcodes "user" instead of principal | Data Quality | High | internal/agents/handler_*.go, internal/collab/handler.go | Replace hardcoded audit.LogEvent calls with auth.ActorInfo helper to use principal metadata. |

## Task 8: Fix Service Account Detection And Complete Handler Migration

**Files:**
- Modify: `internal/auth/oidc.go`
- Test: `internal/auth/oidc_test.go`
- Modify: `internal/agents/handler_runs.go`
- Modify: `internal/agents/handler_schedules.go`
- Modify: `internal/agents/handler_interfaces.go`
- Modify: `internal/collab/handler.go`
- Test: `internal/collab/handler_test.go`
- Modify: `internal/auth/audit_helper.go`
- Test: `internal/auth/audit_helper_test.go`

- [ ] **Step 1: Fix service account detection heuristic**

In `internal/auth/oidc.go`, line 226: change condition from `(claims.Email == "" && clientID != "") || (clientID != "" && clientID == claims.Azp)` to `claims.Email == "" && clientID != ""`. This prevents regular user tokens with azp claim from being misclassified as service accounts.

Add test in `internal/auth/oidc_test.go`:
- `TestDetectServiceAccount_UserTokenWithAzp` - verifies user token with azp stays a user
- `TestDetectServiceAccount_ClientCredentialsToken` - verifies client credentials without email is service account

- [ ] **Step 2: Replace remaining direct checker.Check calls in agents handlers**

In `internal/agents/handler_runs.go`, `handler_schedules.go`, `handler_interfaces.go`:
- Replace all `checker.Check(r.Context(), rebac.CheckRequest{...})` with `authz.RequirePermission(r.Context(), h.checker, authz.Target{...})`
- Remove hardcoded `SubjectType: "user"` and `SubjectID: user.ID.String()`

- [ ] **Step 3: Update all audit calls to use principal metadata**

Replace all `audit.LogEvent(r.Context(), user.ID.String(), "user", ...)` with:
```go
actorType, actorID := auth.ActorInfo(r.Context())
audit.LogEvent(r.Context(), actorID, actorType, ...)
```

Affected files: `internal/agents/handler_runs.go`, `handler_schedules.go`, `handler_interfaces.go`, `internal/collab/handler.go`

- [ ] **Step 4: Add service account workspace assignment test**

In `internal/collab/handler_test.go`, add:
```go
func TestAddMember_ServiceAccountAssignment(t *testing.T) {}
```

Verify that POST /workspaces/{id}/members with `subject_type: "service_account"` creates the correct SpiceDB relationship.

- [ ] **Step 5: Run full test suite**

```bash
go test ./... -count=1
```

Expected: all tests pass

- [ ] **Step 6: Commit the fixes**

```bash
git add internal/auth internal/agents internal/collab
git commit -m "fix: complete handler migration and service account detection"
```

## Verification Matrix

Before closing the work, run all of these:

```bash
go test ./internal/auth ./internal/authz ./internal/rebac ./internal/mcpctrl ./internal/mcp ./internal/documents ./internal/prompts ./internal/collab ./internal/agents ./internal/usage ./internal/audit -count=1
go test ./... -count=1
```

Manual checks:

1. Log in through the web UI and call a workspace-scoped endpoint; confirm it succeeds only when the user has the workspace permission.
2. Use the CLI login flow to obtain a bearer token, call `GET /mcp/tools?workspace_id=<id>` with `Authorization: Bearer <token>`. Verify: (a) `PrincipalContext.AuthMethod == oidc_bearer`, (b) authorization passes/fails identically to the web session request, (c) audit log records `auth_method=oidc_bearer`.
3. Use a PAT lacking the required scope against a permitted workspace; confirm the request is denied before the checker is invoked.
4. Use a service-account token against `/mcp/tools?workspace_id=...`; confirm the request is authorized only when the service account has `workspace:use_tools`.
5. Trigger a usage-producing action and confirm audit and usage rows capture actor principal and billing workspace correctly.

## Rollout Notes

- Land Tasks 1 through 4 before Task 6 if you need to reduce blast radius. That sequence fixes the current user-facing security gaps without blocking on service-account support.
- Keep `auth.UserFromContext()` available until all handlers are migrated. Deleting it early will create broad churn and no security value.
- Do not ship the schema change without the handler checks. Adding `use_tools` to SpiceDB but leaving `/mcp/tools` unauthenticated creates false confidence.
- Keep LOCAL-mode semantics from the deployment-mode plan intact. The `Checker` interface remains stable; only the provider implementation changes by runtime mode.

## Self-Review

Spec coverage check:

- unified principal contract: covered by Task 1
- shared authorization helper and PAT limiting: covered by Task 2
- SpiceDB capability schema: covered by Task 3
- handler-by-handler authorization rollout: covered by Task 4
- audit/accounting standardization: covered by Task 5
- service-account support for automation: covered by Task 6
- operator/runtime documentation: covered by Task 7

Placeholder scan:

- no `TODO`, `TBD`, or “implement later” markers remain
- each task includes exact files and verification commands

Type consistency:

- `PrincipalContext`, `PrincipalType`, `AuthMethod`, and `workspace:use_tools` naming is consistent across tasks
- PATs remain delegated users in all tasks

## Progress Tracking

- [x] Task 1: Normalize Principal Context In Auth Middleware
- [x] Task 2: Add A Shared Authorization Helper And PAT Scope Limiting
- [x] Task 3: Expand The SpiceDB Schema To Workspace Capability Permissions
- [x] Task 4: Convert Workspace-Scoped Handlers To The Shared Authorization Contract
- [x] Task 5: Standardize Audit And Usage Attribution
- [x] Task 6: Add First-Class Service Account Authentication
- [x] Task 7: Document The Operational Contract For Web, CLI, PAT, And Automation
- [x] Task 8: Fix Service Account Detection And Complete Handler Migration

**Total Tasks:** 8 | **Completed:** 8 | **Remaining:** 0
