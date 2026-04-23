# Deployment Modes And Runtime Architecture Implementation Plan

Created: 2026-04-23
Status: VERIFIED
Approved: Yes
Iterations: 3
Worktree: No
Type: Feature

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

## Summary

**Goal:** Refactor the application so the same codebase can run intentionally in `LOCAL`, `STANDARD`, and `SCALED` deployment modes instead of assuming one enterprise-shaped runtime.

**Architecture:** Introduce explicit runtime modes plus pluggable providers for identity, authorization, storage, and optional services. Preserve the current enterprise behavior as the `STANDARD` baseline while adding a smaller `LOCAL` stack and making externalized `SCALED` deployments a packaging concern rather than a source-code fork.

**Tech Stack:** Go, React, PatternFly, Postgres, SQLite, SpiceDB, OIDC/Keycloak, Podman Quadlet, Helm/Kubernetes/OpenShift

---

## Why This Plan Exists

The current application startup path assumes a single runtime shape:

- Postgres is required and most stores are coupled directly to `pgxpool`.
- OIDC and Keycloak are the only first-class browser login path.
- SpiceDB is the intended authorization system, with only partial owner-only fallback.
- Deployment assets exist for Quadlet and Helm, but the runtime contract is implicit in code rather than explicit in configuration and capability boundaries.

That inhibits both ends of the target spectrum:

- `LOCAL` mode cannot be cleanly embedded because auth, authz, and storage are not providerized.
- Quadlet and Kubernetes/OpenShift deployments remain fragile because external URL handling, dependency optionality, and service boundaries are not modeled deliberately.

## Target Runtime Matrix

### Mode 1: `LOCAL`

- Single host
- Embedded SQLite
- Local account auth
- Local authorization service implemented in-process
- RAG optional and explicitly disableable
- No Keycloak, no SpiceDB, no Postgres requirement

### Mode 2: `STANDARD`

- Small team / self-hosted server
- Postgres
- Keycloak / OIDC
- SpiceDB
- AI sidecar
- Best fit for Podman Quadlet or a small VM install

### Mode 3: `SCALED`

- Kubernetes or OpenShift
- Same behavior contract as `STANDARD`
- Externalized Postgres / Keycloak / SpiceDB / sidecars
- Ingress controller or OpenShift router
- Horizontal scaling and optional caches added at packaging layer

## Non-Goals

- Replacing the current enterprise feature set with a lowest-common-denominator implementation
- Making `LOCAL` and `STANDARD` identical in every feature if that increases complexity without user value
- Introducing distributed caches before runtime boundaries are stable
- Rewriting the whole data layer in one pass

## Design Principles

- Preserve one product, not separate forks
- Separate product capabilities from runtime providers
- Make deployment mode explicit and validated at startup
- Keep `STANDARD` and `SCALED` behaviorally aligned
- Allow `LOCAL` to be intentionally smaller where necessary
- Prefer additive interfaces over global rewrites
- Preserve current routes and API behavior where possible

## Current Inhibitors

### 1. No first-class deployment mode

`cmd/server/main.go` directly wires database, OIDC, SpiceDB, Vault, and RAG clients with no explicit runtime profile.

### 2. Domain model uses infrastructure names

`pkg/models/user.go` stores `KeycloakSub`, which hard-codes one identity provider into the core model.

### 3. Auth is OIDC-shaped end to end

`internal/auth/handler.go`, `internal/auth/oidc.go`, and `internal/auth/middleware.go` assume browser login via Keycloak/OIDC and do not provide a peer local implementation.

### 4. Authorization is only partially abstracted

`internal/rebac/client.go` defines a good `Checker` interface, but handlers across chat, collab, sharing, documents, prompts, and MCP still assume SpiceDB-style relationships and only partially degrade.

### 5. Storage is strongly Postgres-specific

`internal/platform/db/db.go` plus most `internal/*/store.go` packages depend on `pgxpool`, Postgres SQL, and Postgres migrations.

### 6. Deployment URL handling is under-specified

Server startup derives redirect URLs from `ListenAddr` and localhost assumptions rather than a canonical external base URL.

### 7. Packaging contracts are incomplete

Quadlet and Helm assets describe containers and env vars, but not a clear support matrix for embedded vs external services, readiness semantics, or mode-specific behavior.

### 8. UX copy assumes enterprise dependencies

Frontend help text, auth pages, health banners, and admin assumptions explicitly mention Keycloak and SpiceDB degradation rather than deployment-aware capabilities.

## Planned Runtime Architecture

### A. Explicit runtime mode and capability model

Add a top-level runtime mode to configuration:

- `CHATPLATFORM_MODE=local|standard|scaled`

Add capability/provider selections:

- auth provider: `local`, `oidc`
- authz provider: `local`, `spicedb`
- session provider: `memory`, `postgres`
- db provider: `sqlite`, `postgres`
- rag provider: `disabled`, `sidecar`

Mode is the top-level operator-facing choice. Provider selections are the internal contract, with mode-driven defaults and validation.

Mode-driven defaults:

| Provider | LOCAL | STANDARD | SCALED |
|----------|-------|----------|--------|
| auth | `local` | `oidc` | `oidc` |
| authz | `local` | `spicedb` | `spicedb` |
| session | `memory` | `postgres` | `postgres` |
| db | `sqlite` | `postgres` | `postgres` |
| rag | `disabled` | `sidecar` | `sidecar` |

### B. Provider boundaries

Create or formalize interfaces for:

- identity provider
- session store (memory for LOCAL, postgres for STANDARD/SCALED)
- session/login flows
- user repository
- authorization provider
- database/repository factory
- capability registry (what features are available in this mode)
- runtime health reporting

The session provider boundary is critical for SCALED: sessions must survive replica changes and rolling deploys. In-memory sessions are only acceptable for LOCAL (single-process). STANDARD and SCALED must use postgres-backed sessions so horizontal scaling is a real property, not a load-balancer fiction.

The point is not to abstract every SQL statement immediately. The point is to stop application startup and handlers from knowing which infrastructure implementation they received.

### C. Rename infrastructure-specific domain fields

Replace `KeycloakSub` with a provider-neutral identity field, for example:

- `Subject`
- or `ExternalSubject`

Keep backward compatibility in migrations and JSON shape where needed during transition, but the code should stop using provider names in core types.

### D. Two authorization implementations

Keep:

- `spicedb` authorization for `STANDARD` and `SCALED`

Add:

- `local` authorization for `LOCAL`

LOCAL is single-user, so the local `Checker` implements owner-all semantics: the single authenticated user is implicitly the owner of all resources. There is no role matrix, no workspace membership evaluation, and no collaboration/member-management. Those features are STANDARD/SCALED only.

The `Checker` interface remains the same across implementations — handlers call the same methods regardless of mode. The local implementation simply grants all permissions to the authenticated user.

### D.1 Capability matrix

Features available per mode:

| Feature | LOCAL | STANDARD | SCALED |
|---------|-------|----------|--------|
| Conversations + messages | Yes | Yes | Yes |
| Prompts | Yes | Yes | Yes |
| Personal workspace | Yes | Yes | Yes |
| Basic sharing (unauthenticated links) | Yes | Yes | Yes |
| PATs | Yes | Yes | Yes |
| Settings | Yes | Yes | Yes |
| Workspace collaboration / members | No | Yes | Yes |
| Admin console | No | Yes | Yes |
| Documents / RAG | No | Yes | Yes |
| Multi-user workspaces | No | Yes | Yes |
| MCP governance | No | Yes | Yes |
| Usage analytics / budgets | No | Yes | Yes |
| Moderation | No | Yes | Yes |

**Gating contract:**

- **UI visibility:** No nav items for unsupported features in LOCAL. No frontend routes for unsupported pages.
- **Route registration:** Backend does not register API routes for unsupported features in LOCAL.
- **Direct requests:** If a request reaches a gated endpoint (e.g., via direct URL), return 404 — not "feature unavailable."
- **Health / help / docs:** May describe what is intentionally excluded and what modes include which features.

### E. Two storage implementations

Keep:

- Postgres repositories for `STANDARD` and `SCALED`

Add:

- SQLite repositories for `LOCAL`

This should be phased:

- first: auth/users, workspaces, conversations, messages, shares, prompts, settings (sessions are in-memory for LOCAL — intentionally ephemeral)
- later: admin analytics, moderation, budgets, MCP caches, and other advanced features if they matter in `LOCAL`

**Transaction coupling note:** Several Postgres stores use explicit transactions (`pgx.Tx`), `FOR UPDATE` row locking, and `pgxpool`-specific patterns (e.g., `prompts/store.go`, `chat/attachment_store.go`). SQLite repositories for LOCAL must implement equivalent transactional semantics using `database/sql` transactions. This means the repository abstraction needs a unit-of-work boundary — not just swapping the connection pool, but providing a transaction-safe interface that both Postgres and SQLite implementations can satisfy.

### F. Packaging as a separate layer

Once runtime boundaries are explicit:

- `LOCAL` can be one process or one container
- `STANDARD` can be Quadlet with multiple containers
- `SCALED` can be Helm/Kubernetes/OpenShift using the same runtime contract as `STANDARD`

## File And Responsibility Map

### Core runtime and configuration

- Modify: `cmd/server/main.go`
  - stop wiring concrete dependencies inline
  - consume a runtime bootstrap/factory layer
- Modify: `internal/platform/config/config.go`
  - add mode, provider, DSN/path, external URL, and validation
- Create: `internal/platform/runtime/bootstrap.go`
  - construct providers and repositories from config
- Create: `internal/platform/runtime/mode.go`
  - define mode enums/defaults/validation
- Create: `internal/platform/runtime/health.go`
  - report health/capabilities in a mode-aware way
- Create: `internal/platform/runtime/capabilities.go`
  - capability registry defining what features are available per mode

### Session store

- Modify: `internal/auth/session.go`
  - extract session store interface from current in-memory implementation
- Create: `internal/auth/session_postgres.go`
  - postgres-backed session store for STANDARD/SCALED
  - sessions survive replica restarts and rolling deploys

### Identity and auth

- Modify: `pkg/models/user.go`
  - remove infrastructure-specific naming from identity fields
- Modify: `internal/auth/handler.go`
  - route through provider-neutral login/session flows
- Modify: `internal/auth/middleware.go`
  - accept local and OIDC identities
- Modify: `internal/auth/user.go`
  - stop assuming OIDC-only upsert path
- Create: `internal/auth/provider.go`
  - auth provider interface
- Create: `internal/auth/local_provider.go`
  - local username/password and bootstrap admin behavior
- Modify: `internal/auth/oidc.go`
  - adapt to provider interface

### Authorization

- Modify: `internal/rebac/types.go`
  - confirm provider-neutral request/response contract
- Modify: `internal/rebac/client.go`
  - keep SpiceDB implementation under the same interface
- Create: `internal/rebac/local_checker.go`
  - owner-all in-process authorization for single-user LOCAL
- Modify: `internal/chat/handler.go`
- Modify: `internal/chat/workspace.go`
- Modify: `internal/chat/message_handler.go`
- Modify: `internal/chat/attachment_handler.go`
- Modify: `internal/sharing/handler.go`
  - replace `if h.checker != nil` with unconditional checker calls (LOCAL-registered handlers only)
- Note: `internal/collab/handler.go`, `internal/collab/member_handler.go`, `internal/documents/handler.go`, `internal/mcpctrl/handler.go` are STANDARD/SCALED only — their routes are not registered in LOCAL mode (see capability gating). Nil-checker guards remain in those handlers until separately refactored.

### Storage

- Modify: `internal/platform/db/db.go`
  - split Postgres-specific code from generic runtime selection
- Create: `internal/platform/db/provider.go`
  - storage provider selection
- Create: `internal/platform/db/sqlite.go`
  - SQLite connection/bootstrap
- Create: `internal/platform/db/migrations_sqlite/`
  - SQLite schema/bootstrap SQL or equivalent migration path
- Create: `internal/localstore/`
  - SQLite-backed repository implementations for the minimum local feature set

### Deployment and packaging

- Modify: `deploy/quadlet/chatplatform-api.container`
  - parameterize by mode/provider env vars and external URL
- Modify: `deploy/quadlet/chatplatform-sidecar.container`
  - make optional when `rag=disabled`
- Modify: `deploy/quadlet/chatplatform-postgres.container`
- Modify: `deploy/quadlet/chatplatform-keycloak.container`
- Modify: `deploy/quadlet/chatplatform-spicedb.container`
  - document these as `STANDARD` assets, not universal assumptions
- Modify: `deploy/helm/chatplatform/values.yaml`
  - add provider/mode values and external URL settings
- Modify: `deploy/helm/chatplatform/templates/*`
  - ensure chart matches `STANDARD`/`SCALED` runtime contract

### Frontend and docs

- Modify: `web/src/pages/LoginPage.tsx`
  - support local login copy and enterprise login copy
- Modify: `web/src/components/HealthBanner.tsx`
  - show mode-aware capability messaging rather than “permission service degraded”
- Modify: `web/src/pages/HelpPage.tsx`
  - remove Keycloak-specific wording where mode-specific wording is needed
- Modify: `README.md`
  - document all three deployment targets
- Create: `docs/guides/local-mode.md`
  - operator guide for `LOCAL`
- Create: `docs/guides/standard-deployment.md`
  - operator guide for Quadlet / small self-hosted
- Create: `docs/guides/scaled-deployment.md`
  - operator guide for Kubernetes/OpenShift

## Delivery Strategy

The work must be phased so that each phase leaves the system in a runnable state.

### Phase 0: Runtime contract and naming cleanup

**Outcome:** The code can describe what mode it is in and what providers it expects, without changing default enterprise behavior.

### Phase 1: Providerized auth and authz

**Outcome:** The current OIDC and SpiceDB flows still work, but they now sit behind stable interfaces.

### Phase 2: `LOCAL` mode MVP

**Outcome:** Single-host deployment works with SQLite, local accounts, and in-process authorization for the core user journey.

### Phase 3: Quadlet hardening for `STANDARD`

**Outcome:** Quadlet becomes a supported packaging target for the enterprise-shaped runtime.

### Phase 4: Kubernetes/OpenShift hardening for `SCALED`

**Outcome:** Helm and runtime config support ingress/router, external URLs, readiness, and horizontal scaling assumptions.

### Phase 5: Advanced feature parity decisions

**Outcome:** Explicitly decide which advanced features are required in `LOCAL` and which remain `STANDARD`/`SCALED` only.

## Progress Tracking

- [x] Task 1: Define runtime modes, provider configuration, and capability registry
- [x] Task 2: Remove infrastructure-specific identity naming
- [x] Task 3: Introduce auth provider interface and keep OIDC behind it
- [x] Task 3b: Introduce session provider boundary (memory + postgres)
- [x] Task 4: Add local auth provider for LOCAL
- [x] Task 5: Replace implicit SpiceDB degradation with explicit local authorization
- [x] Task 5b: Capability gating — hide unsupported features in LOCAL
- [x] Task 6: Introduce SQLite-backed local repositories for core user journey
- [x] Task 7: Make URLs, health, and readiness deployment-safe
- [x] Task 8: Harden Quadlet as the supported STANDARD packaging target
- [x] Task 9: Harden Helm for Kubernetes and OpenShift SCALED
- [x] Task 10: Deliver LOCAL operator UX and documentation

**Total Tasks:** 12 | **Completed:** 12 | **Remaining:** 0

## Implementation Tasks

### Task 1: Define runtime modes and provider configuration

**Objective:** Add a first-class runtime contract so startup and health reporting can reason about `LOCAL`, `STANDARD`, and `SCALED`.

**Files:**

- Modify: `internal/platform/config/config.go`
- Modify: `internal/platform/config/config_test.go`
- Create: `internal/platform/runtime/mode.go`
- Create: `internal/platform/runtime/bootstrap.go`
- Create: `internal/platform/runtime/health.go`
- Create: `internal/platform/runtime/capabilities.go`
- Modify: `cmd/server/main.go`

**Steps:**

- [ ] Add `Mode`, provider selectors (auth, authz, session, db, rag), `ExternalURL`, SQLite path, and explicit validation rules to config.
- [ ] Keep current behavior as the default `STANDARD` mode so existing development flow does not break on introduction.
- [ ] Create capability registry that maps mode → available features (see capability matrix in Section D.1).
- [ ] Move service construction from `cmd/server/main.go` into a runtime bootstrap package.
- [ ] Update `/readyz` payload to report configured providers and capabilities, not only raw service names.
- [ ] Add unit tests covering valid and invalid mode/provider combinations, and capability registry output per mode.

**Verify:**

- Run: `go test ./internal/platform/config ./internal/platform/runtime`
- Run: `go test ./cmd/server/...`
- Manual: start current dev stack and verify startup behavior is unchanged when mode is omitted.

### Task 2: Remove infrastructure-specific identity naming

**Objective:** Stop using `Keycloak` as a domain concept in core user types and stores.

**Files:**

- Modify: `pkg/models/user.go`
- Modify: `internal/auth/user.go`
- Modify: `internal/admin/user_store.go`
- Modify: tests that assert `KeycloakSub`
- Modify: database migrations strategy docs if compatibility shims are needed

**Steps:**

- [ ] Rename the user identity field in Go types to a provider-neutral name.
- [ ] Add transitional DB mapping logic so old schema/data can continue to load.
- [ ] Update JSON and API behavior only where necessary to avoid needless client churn.
- [ ] Update tests to assert neutral naming and compatibility behavior.

**Verify:**

- Run: `go test ./pkg/models ./internal/auth ./internal/admin`

### Task 3: Introduce auth provider interface and keep OIDC behind it

**Objective:** Preserve existing OIDC behavior while making room for a local auth implementation.

**Files:**

- Create: `internal/auth/provider.go`
- Modify: `internal/auth/handler.go`
- Modify: `internal/auth/middleware.go`
- Modify: `internal/auth/routes.go`
- Modify: `internal/auth/oidc.go`
- Modify: `internal/auth/auth_test.go`
- Modify: `internal/auth/middleware_test.go`

**Steps:**

- [ ] Define provider-neutral auth entry points for browser login, callback/logout behavior, and bearer/session identity extraction.
- [ ] Wrap current OIDC logic behind that interface without changing `STANDARD` behavior.
- [ ] Ensure PAT auth remains compatible regardless of auth provider.
- [ ] Add tests proving OIDC mode still behaves identically for login, `/auth/me`, and logout.

**Verify:**

- Run: `go test ./internal/auth`
- Manual: current Keycloak login flow still works in dev.

### Task 3b: Introduce session provider boundary (memory + postgres)

**Objective:** Replace the in-memory-only session store with a provider interface so SCALED mode sessions survive replica changes and rolling deploys.

**Dependencies:** Task 3 (auth provider interface)

**Files:**

- Modify: `internal/auth/session.go`
- Create: `internal/auth/session_store.go` (interface)
- Create: `internal/auth/session_postgres.go`
- Create: `internal/platform/db/migrations/000034_sessions_table.up.sql`
- Create: `internal/platform/db/migrations/000034_sessions_table.down.sql`
- Modify: `internal/auth/middleware.go` (consume interface, not concrete type)
- Modify: `cmd/server/main.go` or runtime bootstrap

**Key Decisions / Notes:**

- LOCAL uses in-memory sessions (single process, no persistence needed).
- STANDARD and SCALED use postgres-backed sessions.
- SCALED sessions MUST survive replica restarts and rolling deploys — this is what makes horizontal scaling real, not a load-balancer fiction.
- Session table: `id`, `user_id`, `data` (JSON), `created_at`, `expires_at`.
- Existing `SessionStore` becomes `MemorySessionStore` implementing the new interface.

**Steps:**

- [ ] Extract a `SessionStoreInterface` from current `SessionStore` with `Create`, `Get`, `Delete`, and cleanup methods.
- [ ] Rename current in-memory implementation to `MemorySessionStore`.
- [ ] Implement `PostgresSessionStore` backed by a sessions table.
- [ ] Add migration for sessions table.
- [ ] Wire session provider selection in runtime bootstrap: `memory` for LOCAL, `postgres` for STANDARD/SCALED.
- [ ] Add tests for both implementations: create/get/delete/expiry.

**Verify:**

- Run: `go test ./internal/auth`
- Manual: login, restart server process, verify session persists in STANDARD mode and is lost in LOCAL mode.

### Task 4: Add local auth provider for `LOCAL`

**Objective:** Provide a self-contained login path with bootstrap local admin support.

**Files:**

- Create: `internal/auth/local_provider.go`
- Create: `internal/auth/local_store.go`
- Create: `internal/platform/db/migrations_sqlite/000001_local_users.sql` or equivalent bootstrap
- Modify: `web/src/pages/LoginPage.tsx`
- Modify: `web/src/auth/AuthProvider.tsx`
- Modify: `web/src/pages/HelpPage.tsx`

**Key Decisions / Notes:**

- LOCAL is single-user: no registration flow needed, just bootstrap admin creation on first startup.
- Password hashing via `golang.org/x/crypto/bcrypt`.
- Use `SessionStoreInterface` from Task 3b — frontend sees no difference after login.

**Steps:**

- [ ] Add local credential storage and password hashing.
- [ ] Support bootstrap creation of the single admin account in `LOCAL` (first-run setup).
- [ ] Keep cookie-session semantics so the frontend can reuse current authenticated flow.
- [ ] Update login UI text to render mode-aware login options (local username/password vs OIDC redirect).
- [ ] Add tests for local login success, bad credentials, and first-user bootstrap constraints.

**Verify:**

- Run: `go test ./internal/auth`
- Run: `cd web && npx vitest run src/pages/LoginPage.test.tsx src/auth/AuthProvider.test.tsx`
- Manual: `LOCAL` mode allows browser login without Keycloak.

### Task 5: Replace implicit SpiceDB degradation with explicit local authorization

**Objective:** Add an in-process authz implementation and stop relying on `nil` checker behavior.

**Dependencies:** Task 1 (capabilities registry)

**Files:**

- Create: `internal/rebac/local_checker.go`
- Modify: `internal/rebac/types.go`
- Modify: `internal/chat/handler.go`
- Modify: `internal/chat/workspace.go`
- Modify: `internal/chat/message_handler.go`
- Modify: `internal/chat/attachment_handler.go`
- Modify: `internal/sharing/handler.go`
- Modify: relevant handler tests

**Key Decisions / Notes:**

- `LocalChecker` implements owner-all semantics: the single authenticated user is owner of everything. `Check()` always returns `true` for the authenticated user. `LookupResources()` returns all resources. `WriteRelationships()` is a no-op.
- Collaboration (`internal/collab/handler.go`, `internal/collab/member_handler.go`) and documents (`internal/documents/handler.go`) are STANDARD/SCALED only — their routes are not registered in LOCAL mode (see Task 5b). These handlers are NOT modified here.
- MCP governance (`internal/mcpctrl/handler.go`) is also STANDARD/SCALED only.
- All 33 `if h.checker != nil` sites in LOCAL-registered handlers must be replaced with unconditional checker calls (the `LocalChecker` is always present, never nil).

**Steps:**

- [ ] Implement `LocalChecker` with owner-all semantics for the single local user.
- [ ] Replace all `if h.checker != nil` guards in LOCAL-eligible handlers with unconditional checker calls.
- [ ] Keep `if h.checker != nil` guards in STANDARD-only handlers (collab, documents, mcpctrl) until those handlers are refactored separately — they won't be called in LOCAL.
- [ ] Document that LOCAL authz is owner-all since it's single-user; multi-user roles require STANDARD mode.
- [ ] Add unit tests for `LocalChecker`: authenticated user gets owner access, unauthenticated denied, all operations succeed.

**Verify:**

- Run: `go test ./internal/rebac ./internal/chat ./internal/sharing`

### Task 5b: Capability gating — hide unsupported features in LOCAL

**Objective:** Ensure LOCAL mode exposes only supported features. No dead nav items, no dead routes, no misleading API endpoints.

**Dependencies:** Task 1 (capability registry), Task 5 (local checker)

**Files:**

- Modify: `cmd/server/main.go` or runtime bootstrap (conditional route registration)
- Modify: `internal/collab/handler.go` (route registration gated)
- Modify: `internal/collab/member_handler.go` (route registration gated)
- Modify: `internal/documents/handler.go` (route registration gated)
- Modify: `internal/mcpctrl/handler.go` (route registration gated)
- Modify: `internal/admin/handler.go` (route registration gated)
- Modify: `web/src/app.tsx` (conditional nav items and routes)
- Modify: `web/src/components/Sidebar.tsx` or equivalent nav component

**Key Decisions / Notes:**

- Backend: route groups for STANDARD-only features are not registered when mode is LOCAL. Direct requests to gated endpoints return 404.
- Frontend: the API returns a `/api/capabilities` or `/api/config` response that includes available features. Frontend conditionally renders nav items and routes based on that response.
- Features gated in LOCAL: workspace collaboration/members, admin console, documents/RAG, MCP governance, usage analytics/budgets, moderation.
- Health/help pages may still describe what is excluded and what modes include which features.

**Steps:**

- [ ] Add a capabilities API endpoint that returns available features for the current mode.
- [ ] Gate STANDARD-only route groups in server bootstrap — only register when capability is present.
- [ ] Update frontend to fetch capabilities and conditionally render nav items and routes.
- [ ] Verify direct API requests to gated endpoints return 404 in LOCAL mode.
- [ ] Add tests: LOCAL mode returns 404 for collab/documents/admin endpoints; STANDARD mode registers all routes.

**Verify:**

- Run: `go test ./cmd/server/...` (route registration tests)
- Run: `cd web && npx vitest run` (frontend capability gating tests)
- Manual: start in LOCAL mode, verify no admin/documents/collab nav items visible, direct URL returns 404.

### Task 6: Introduce SQLite-backed local repositories for the core user journey

**Objective:** Make `LOCAL` mode runnable without Postgres for the essential product path.

**Files:**

- Create: `internal/platform/db/provider.go`
- Create: `internal/platform/db/sqlite.go`
- Create: `internal/platform/db/migrations_sqlite/`
- Create: `internal/localstore/`
- Modify: repository construction in `cmd/server/main.go` or runtime bootstrap

**Minimum local repository scope:**

- users
- workspaces
- conversations
- messages
- shares
- prompt templates
- basic system config

**Dependencies:** Task 1 (runtime bootstrap), Task 3b (session provider)

**Key Decisions / Notes:**

- Single-user LOCAL means no concurrent user contention, but goroutines (API handlers) still run concurrently.
- SQLite must use WAL mode and `busy_timeout` (e.g., 5s) to avoid `database is locked` errors under concurrent API load.
- Use `modernc.org/sqlite` (pure Go, no CGO) or `mattn/go-sqlite3` (CGO, faster). Pure Go preferred for simpler cross-compilation.
- **Transaction coupling:** Postgres stores use `pgx.Tx`, `FOR UPDATE` locking, and pgxpool-specific patterns. SQLite repos must implement equivalent transactional semantics using `database/sql` transactions. Define a `TxBeginner` interface that both `pgxpool.Pool` and `sql.DB` can satisfy, so repository implementations can acquire transactions without knowing the underlying driver. `FOR UPDATE` is a no-op in SQLite (WAL mode handles isolation) but the interface must not break.

**Steps:**

- [ ] Define a `TxBeginner` interface and repository factory that both Postgres and SQLite can satisfy.
- [ ] Define a local repository package (`internal/localstore/`) for the minimum feature set.
- [ ] Implement SQLite schema/bootstrap for the minimum tables.
- [ ] Configure SQLite with WAL mode, `busy_timeout=5000`, and `_journal_mode=WAL` pragmas on connection.
- [ ] Implement SQLite-backed repositories for: users, workspaces, conversations, messages, shares, prompts, settings. Sessions are in-memory for LOCAL (Task 3b) — not persisted to SQLite.
- [ ] Wire `LOCAL` mode to those repositories only.
- [ ] Defer advanced admin analytics, moderation, and budget reporting — those routes are gated in LOCAL (Task 5b).
- [ ] Add integration tests that boot `LOCAL` mode against SQLite and exercise a basic conversation flow.

**Verify:**

- Run: `go test ./internal/platform/db ./internal/localstore/...`
- Run: targeted integration tests for `LOCAL` mode conversation creation, message send, list, and share.

### Task 7: Make URLs, health, and readiness deployment-safe

**Objective:** Ensure browser redirects, health checks, and operator semantics work behind ingress/router and non-local front doors.

**Files:**

- Modify: `cmd/server/main.go`
- Modify: `internal/platform/config/config.go`
- Modify: health/readiness handlers
- Modify: Helm and Quadlet env wiring

**Steps:**

- [ ] Introduce `CHATPLATFORM_EXTERNAL_URL` and use it for auth redirects and user-facing links.
- [ ] Stop deriving auth callback URLs from `ListenAddr`.
- [ ] Make readiness depend on configured providers rather than hard-coded enterprise service names.
- [ ] Update health payloads so the UI can present truthful mode-aware status.

**Verify:**

- Run: `go test ./internal/platform/config ./cmd/server/...`
- Manual: OIDC redirect works when app is accessed via non-local hostname.

### Task 8: Harden Quadlet as the supported `STANDARD` packaging target

**Objective:** Align Quadlet packaging with the runtime contract rather than today’s implicit defaults.

**Files:**

- Modify: `deploy/quadlet/chatplatform-api.container`
- Modify: `deploy/quadlet/chatplatform-sidecar.container`
- Modify: `deploy/quadlet/chatplatform-postgres.container`
- Modify: `deploy/quadlet/chatplatform-keycloak.container`
- Modify: `deploy/quadlet/chatplatform-spicedb.container`
- Modify: `deploy/quadlet/chatplatform.network`
- Modify: `README.md`
- Create: `docs/guides/standard-deployment.md`

**Steps:**

- [ ] Mark Quadlet assets as `STANDARD` deployment artifacts.
- [ ] Pass explicit mode/provider/env configuration to the API container.
- [ ] Make sidecar optional when RAG is disabled.
- [ ] Document hostnames, secrets, volumes, ports, and upgrade assumptions clearly.
- [ ] Add a smoke-test checklist for Quadlet deployment and recovery.

**Verify:**

- Manual: boot the documented Quadlet stack and verify API, Keycloak, SpiceDB, Postgres, and optional sidecar readiness.

### Task 9: Harden Helm for Kubernetes and OpenShift `SCALED`

**Objective:** Make the chart express the runtime contract needed for ingress/router-based deployments.

**Files:**

- Modify: `deploy/helm/chatplatform/values.yaml`
- Modify: `deploy/helm/chatplatform/templates/*`
- Create: `docs/guides/scaled-deployment.md`

**Steps:**

- [ ] Add mode/provider and `externalURL` values.
- [ ] Support ingress controller and OpenShift router assumptions in docs and chart values.
- [ ] Ensure probes, service names, secrets, and TLS settings align with `STANDARD` behavior.
- [ ] Document which dependencies are in-chart, external, or operator-managed.

**Verify:**

- Run: `helm template deploy/helm/chatplatform`
- Manual: validate rendered manifests for both ingress and OpenShift route scenarios if route support is added.

### Task 10: Deliver `LOCAL` operator UX and documentation

**Objective:** Make `LOCAL` mode a supported product posture, not just a hidden engineering switch.

**Files:**

- Modify: `README.md`
- Create: `docs/guides/local-mode.md`
- Modify: `web/src/components/HealthBanner.tsx`
- Modify: `web/src/pages/HelpPage.tsx`

**Steps:**

- [ ] Document what `LOCAL` includes and what it intentionally excludes.
- [ ] Update health and help UX to talk about configured capabilities rather than missing enterprise services.
- [ ] Add startup examples for local binary and local container runs.
- [ ] Add troubleshooting for SQLite path, first-user bootstrap, and disabled RAG.

**Verify:**

- Manual: follow the local-mode guide from a clean machine state.

## Product Decisions (Resolved)

1. **LOCAL is single-user only.** One person, one login. Multi-user requires STANDARD mode. This simplifies local auth (no registration flow, no user management), local authz (owner-only, no workspace roles needed for other users), and storage (no concurrent write contention concerns with SQLite).

2. **LOCAL MVP feature set (Full MVP):**
   - local account login (bootstrap admin)
   - SQLite-backed persistence
   - conversations and messages
   - personal workspace
   - prompts
   - basic sharing (unauthenticated share links)
   - PATs (simple with local auth)
   - basic system config/settings

3. **Deferred from LOCAL (not needed for single-user):**
   - Keycloak group sync concepts
   - team-based enterprise authz semantics (no other users)
   - workspace sharing/collaboration (single user)
   - advanced moderation workflows
   - budget analytics parity
   - complex MCP governance
   - distributed cache integration
   - admin console (single user IS the admin)
   - documents/RAG (deferred — `rag=disabled` acceptable for first release)

4. **No parity needed** for usage analytics, moderation, or budgeting in LOCAL.

## Risks And Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Providerization stalls because too much code assumes `pgxpool` | High | High | Start with runtime bootstrap and minimum local repositories, not full DB abstraction. Define `TxBeginner` interface early (Task 6) |
| `LOCAL` mode becomes a second product | Medium | High | Define explicit feature envelope (capability matrix D.1) and accept intentional non-parity where needed |
| OIDC behavior regresses while abstracting auth | Medium | High | Preserve `STANDARD` as the default and add compatibility tests before adding local auth |
| In-memory sessions break SCALED horizontal scaling | High | High | Session provider boundary (Task 3b): postgres sessions for STANDARD/SCALED, sessions must survive rolling deploys |
| LOCAL exposes dead UI/API for deferred features | Medium | High | Capability gating (Task 5b): no route registration, no nav items, 404 for direct requests |
| SQLite WAL contention under concurrent goroutines | Low | Medium | WAL mode + busy_timeout=5000 + single-user constraint limits write contention |
| Helm/Quadlet remain misleading because runtime docs lag code | Medium | Medium | Treat deployment docs as part of the same delivery phases, not follow-up work |

## Definition Of Done

This plan is complete when all of the following are true:

- `LOCAL` mode runs intentionally with SQLite, local auth, and in-memory sessions as a single-user product
- `STANDARD` mode preserves current enterprise behavior with Postgres + Keycloak + SpiceDB + postgres sessions + optional sidecar
- `SCALED` deployment uses the same runtime contract as `STANDARD`, with sessions that survive replica changes and rolling deploys
- `cmd/server/main.go` no longer hardcodes enterprise wiring as the only meaningful boot path
- core domain types no longer use provider-specific naming like `KeycloakSub`
- LOCAL mode hides unsupported features entirely (no nav items, no routes, no dead API endpoints)
- health, login UX, and docs are mode-aware
- Quadlet and Helm artifacts are aligned with explicit supported modes

## Suggested Execution Order

1. Task 1 — Runtime modes, provider config, capability registry
2. Task 2 — Identity naming cleanup
3. Task 3 — Auth provider interface
4. Task 3b — Session provider boundary
5. Task 5 — Local authorization (owner-all)
6. Task 5b — Capability gating (hide unsupported features)
7. Task 4 — Local auth provider
8. Task 6 — SQLite local repositories
9. Task 7 — URLs, health, readiness
10. Task 8 — Quadlet hardening
11. Task 9 — Helm hardening
12. Task 10 — LOCAL operator UX and documentation

## Self-Review

### Spec coverage

- Deployment modes + capabilities: covered by Tasks 1, 5b, 7, 8, 9, 10
- Auth/provider separation: covered by Tasks 2, 3, 4
- Session portability: covered by Task 3b
- Authz/provider separation: covered by Task 5
- Capability gating: covered by Task 5b
- SQLite/local persistence: covered by Task 6
- Quadlet/Kubernetes/OpenShift path: covered by Tasks 8 and 9

### Placeholder scan

- No `TBD` or `TODO` placeholders remain.
- Advanced parity items are called out as explicit product decisions, not hidden implementation gaps.

### Consistency check

- Runtime contract uses three modes throughout: `LOCAL`, `STANDARD`, `SCALED`
- Provider vocabulary is consistent across config, startup, and packaging sections

