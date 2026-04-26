# LOCAL Mode Deprecation Implementation Plan

Created: 2026-04-25
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 1
Worktree: No
Type: Feature

## Summary

**Goal:** Remove LOCAL as a product/runtime mode — delete all LOCAL-specific codepaths, SQLite storage, local auth/authz bypass providers, and frontend conditionals. After this change, only STANDARD and SCALED modes exist.

**Architecture:** Remove the `ModeLocal` constant and all code gated on it. Delete the entire `internal/localstore/` package (8 SQLite store files), `internal/platform/db/sqlite.go`, `internal/auth/local_provider.go` + `local_store.go`, `internal/rebac/local_checker.go`, and the `LoginPage` local login form. Simplify `cmd/server/main.go` by removing all `rt.DB.SQLite != nil` branches. Remove `RegisterUnavailableRoutes` from openaicompat. Update frontend to remove `isLocalMode` conditionals.

**Tech Stack:** Go, TypeScript/React, chi router

## Scope

### In Scope

- Remove `ModeLocal` constant, `AuthProviderLocal`, `AuthzProviderLocal`, `DBProviderSQLite`, `SessionProviderMemory` from `runtime/mode.go`
- Remove `IsValidMode` LOCAL branch
- Remove `GetCapabilities` LOCAL case
- Remove entire `internal/localstore/` package (8 files)
- Remove `internal/platform/db/sqlite.go` and `migrations_sqlite/` directory (LOCAL-specific SQLite schema)
- Remove `internal/auth/local_provider.go`, `local_store.go`, `local_provider_test.go`
- Remove `internal/rebac/local_checker.go`, `local_checker_test.go`
- Remove `internal/openaicompat/local_mode_test.go`
- Remove `openaicompat.RegisterUnavailableRoutes`
- Remove `DBConnection.SQLite` field and all `rt.DB.SQLite` branches in bootstrap.go and main.go
- Remove `runSQLiteMigrations` from bootstrap.go
- Remove `HandleLocalLogin` handler and `/auth/local/login` route
- Remove local login form from `LoginPage.tsx`
- Remove `isLocalMode` conditionals from `App.tsx`, `Layout.tsx`, `HealthBanner.tsx`, `HelpPage.tsx`
- Update all affected test files
- Remove `docs/guides/local-mode.md`

### Out of Scope

- Containerized dev bootstrap (podman compose) — separate plan
- Deprecation warnings (Phase 1) — skipped per user decision
- SQLite migration docs for existing LOCAL users
- `SessionProviderMemory` is only used in LOCAL-related tests — safe to remove entirely

## Approach

**Chosen:** Full removal — delete all LOCAL codepaths, constants, and files in one pass.

**Why:** Clean break with no zombie code, at the cost of a large diff (~35 files touched). The code is well-isolated: `localstore/` is self-contained, auth/authz providers implement interfaces, and frontend conditionals use a single `isLocalMode` pattern. The blast radius is large in file count but narrow in coupling.

**Alternatives considered:**
- **Gradual removal** (deprecation warnings first, then remove over 2-3 PRs) — Rejected: user chose Phase 3 only. The code paths are dead regardless.
- **Keep constants, remove implementations** — Rejected: user chose full removal. Dead symbols are confusing.

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:**
  - `internal/platform/runtime/mode.go` — constants that define valid modes, auth/db providers
  - `internal/platform/runtime/bootstrap.go` — switches on provider config to wire services
  - `cmd/server/main.go` — top-level wiring, uses `rt.DB.SQLite != nil` checks throughout
  - Frontend: `isLocalMode = capabilities?.Collaboration === false` is the universal LOCAL detection pattern

- **Key files (by removal order):**
  - `internal/localstore/*.go` (8 files) — SQLite store implementations
  - `internal/platform/db/sqlite.go` — SQLite connection
  - `internal/auth/local_provider.go`, `local_store.go`, `local_provider_test.go` — local username/password auth
  - `internal/rebac/local_checker.go`, `local_checker_test.go` — owner-all authz bypass
  - `internal/platform/runtime/mode.go` — `ModeLocal` and provider constants
  - `internal/platform/runtime/bootstrap.go` — SQLite init, local auth/authz init, SQLite migrations
  - `internal/platform/runtime/capabilities.go` — LOCAL capabilities case
  - `internal/openaicompat/routes.go` — `RegisterUnavailableRoutes`
  - `cmd/server/main.go` — all `rt.DB.SQLite != nil` branches
  - `internal/auth/handler.go` — `HandleLocalLogin`, login comment fixes
  - `internal/auth/routes.go` — `/auth/local/login` route
  - Frontend files — LoginPage, App, Layout, HealthBanner, HelpPage

- **Gotchas:**
  - `internal/chat/handler.go:199` has a comment about LOCAL mode for empty LookupResources results. The behavior (empty = no filtering) remains correct for STANDARD mode when SpiceDB returns empty, but the comment should be updated.
  - `internal/chat/attachment_handler_test.go:26` uses a mock checker described as "simulates LOCAL mode" — update comment, keep the mock (it's useful for tests independent of LOCAL).
  - `internal/auth/handler.go:56` has an error message referencing `local/login` — update to just say "login not available in this mode"
  - `LoginPage.tsx` — after removing local login form, the page should only show the OIDC redirect button
  - `App.tsx:38` — `isAdmin` falls back to `isLocalMode || user?.groups?.includes(...)` — remove the `isLocalMode ||` part
  - `cmd/server/main.go:29` — remove `localstore` import
  - `internal/platform/runtime/bootstrap.go:8` — remove `database/sql` import if no longer needed

- **Domain context:** LOCAL mode was a single-user deployment that bypassed Keycloak (OIDC) and SpiceDB (ReBAC) by using SQLite + password auth + an owner-all authz checker. Removing it means every deployment requires Keycloak + SpiceDB + Postgres.

## Runtime Environment

- **Start command:** `go run ./cmd/server/`
- **Port:** 8080
- **Health check:** `GET /readyz`
- **Frontend dev:** `cd web && npm run dev` (Vite on :5173, proxies to :8080)

## Feature Inventory

This is a migration/refactoring task. Every file being removed or modified is mapped to a task.

### Files to DELETE (entire files removed)

| File | Purpose | Task |
|------|---------|------|
| `internal/localstore/provider_store.go` | SQLite admin.ProviderStoreInterface | Task 4 |
| `internal/localstore/model_store.go` | SQLite admin.ModelStoreInterface | Task 4 |
| `internal/localstore/conversation_store.go` | SQLite chat store | Task 4 |
| `internal/localstore/message_store.go` | SQLite message store | Task 4 |
| `internal/localstore/share_store.go` | SQLite sharing store | Task 4 |
| `internal/localstore/prompt_store.go` | SQLite prompt store | Task 4 |
| `internal/localstore/workspace_store.go` | SQLite workspace store | Task 4 |
| `internal/localstore/integration_test.go` | SQLite integration test | Task 4 |
| `internal/platform/db/sqlite.go` | SQLite connection/health | Task 4 |
| `internal/platform/db/migrations_sqlite/000001_local_users.sql` | LOCAL mode SQLite schema | Task 4 |
| `internal/platform/db/migrations_sqlite/000002_core_tables.sql` | LOCAL mode SQLite schema | Task 4 |
| `internal/auth/local_provider.go` | Local auth provider | Task 3 |
| `internal/auth/local_store.go` | Local user SQLite store | Task 3 |
| `internal/auth/local_provider_test.go` | Local auth tests | Task 3 |
| `internal/rebac/local_checker.go` | Owner-all authz bypass | Task 1 |
| `internal/rebac/local_checker_test.go` | Local checker tests | Task 1 |
| `internal/openaicompat/local_mode_test.go` | LOCAL mode OpenAI tests | Task 2 |
| `docs/guides/local-mode.md` | LOCAL mode documentation | Task 7 |

### Files to MODIFY

| File | Change | Task |
|------|--------|------|
| `internal/platform/runtime/mode.go` | Remove `ModeLocal`, `AuthProviderLocal`, `AuthzProviderLocal`, `DBProviderSQLite`, `SessionProviderMemory`; remove LOCAL from `IsValidMode` | Task 1 |
| `internal/platform/runtime/bootstrap.go` | Remove SQLite init, local auth init, local authz init, `runSQLiteMigrations`, `DBConnection.SQLite` field; remove `database/sql` import | Task 1 |
| `internal/platform/runtime/capabilities.go` | Remove `ModeLocal` case from `GetCapabilities` | Task 1 |
| `internal/platform/config/config.go` | Remove `SQLitePath` field, `"local"` from `validateMode`, `"local"` case from `defaultProviders`, SQLite path env var | Task 1 |
| `cmd/server/main.go` | Remove `localstore` import, all `rt.DB.SQLite != nil` branches, `RegisterUnavailableRoutes` call, `RegisterProviderRoutes` call | Task 2 |
| `internal/openaicompat/routes.go` | Remove `RegisterUnavailableRoutes` function | Task 2 |
| `internal/admin/handler.go` | Remove `RegisterProviderRoutes` function (dead code after main.go cleanup) | Task 2 |
| `internal/auth/handler.go` | Remove `HandleLocalLogin`, update error message at line 56 | Task 3 |
| `internal/auth/routes.go` | Remove `/auth/local/login` route | Task 3 |
| `internal/chat/handler.go` | Update comment at line 199 | Task 2 |
| `internal/chat/attachment_handler_test.go` | Update comment at line 26 | Task 2 |
| `web/src/pages/LoginPage.tsx` | Remove local login form, keep only OIDC redirect | Task 5 |
| `web/src/pages/HelpPage.tsx` | Remove `isLocalMode` conditional and LOCAL label | Task 5 |
| `web/src/App.tsx` | Remove `isLocalMode` from `isAdmin` check | Task 5 |
| `web/src/components/Layout.tsx` | Remove `isLocalMode` conditional | Task 5 |
| `web/src/components/HealthBanner.tsx` | Remove `isLocalMode` conditional, always check SpiceDB | Task 5 |
| `internal/platform/runtime/mode_test.go` | Remove LOCAL constant assertions | Task 6 |
| `internal/platform/runtime/capabilities_test.go` | Remove LOCAL capabilities test | Task 6 |
| `internal/platform/runtime/health_test.go` | Remove LOCAL health report test | Task 6 |
| `internal/platform/runtime/handler_test.go` | Remove LOCAL capabilities handler test | Task 6 |
| `internal/platform/runtime/bootstrap_test.go` | Remove LOCAL bootstrap test | Task 6 |
| `internal/platform/config/config_test.go` | Remove LOCAL mode test, provider override LOCAL tests, SQLitePath test | Task 6 |
| `cmd/server/capabilities_test.go` | Remove LOCAL capabilities test | Task 6 |
| `web/src/contexts/CapabilitiesProvider.test.tsx` | Remove LOCAL capabilities test | Task 6 |
| `web/src/components/HealthBanner.test.tsx` | Remove LOCAL mode banner test | Task 6 |
| `web/src/components/Layout.test.tsx` | Remove LOCAL mode layout test | Task 6 |
| `web/src/pages/LoginPage.test.tsx` | Review — component interface changes after local login removal | Task 6 |
| `docs/user-stories.md` | Remove LOCAL user stories | Task 7 |
| `docs/guides/ramalama-provider-setup.md` | Remove LOCAL references | Task 7 |

## Assumptions

- `SessionProviderMemory` is only used in LOCAL-related test code and LOCAL bootstrap wiring — verified by grep across all test files. Safe to remove entirely. Tasks 1, 6 depend on this.
- `internal/chat/handler.go:199` empty LookupResources result is a valid STANDARD/SCALED behavior (SpiceDB can return empty for users with no resources) — supported by the comment "use DB owner_id query". Task 4 depends on this (comment update only, no logic change).
- `LoginPage.tsx` has no other auth flows besides local login form and OIDC redirect — supported by the grep showing only `handleLocalLogin` and the OIDC flow. Task 5 depends on this.
- **Product decision, not operational validation:** LOCAL mode is being removed as an unsupported product mode per the portfolio triage decision (2026-04-25). This plan does not validate whether existing deployments use LOCAL mode — that validation is out of scope. If LOCAL mode is in use somewhere, those deployments will break on upgrade. Operators should be notified via release notes/breaking change announcements before this change ships. This is a **product-support removal**, not a zero-impact cleanup. Tasks 1-7 all depend on accepting this as a breaking change.
- `go.mod` may still depend on `modernc.org/sqlite` or `mattn/go-sqlite3` — after removal, run `go mod tidy` to drop unused deps. Task 4 depends on this.

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Missed conditional branch referencing LOCAL | Medium | Low | Grep verification in Task 4 catches remaining references; full test suite validates |
| SQLite dependency lingers in go.mod | Low | Low | `go mod tidy` in Task 1 removes unused deps |
| Test mocks that relied on LOCAL behavior break | Medium | Medium | Each task runs full test suite; Task 6 specifically updates all test files |
| LoginPage loses functionality needed for dev | Low | Medium | OIDC-only is the decision; dev setup uses Keycloak container (separate plan) |

## Goal Verification

### Truths

1. `grep -r "ModeLocal\|DeploymentModeLocal\|local.*mode\|isLocalMode" internal/ web/src/ cmd/ --include='*.go' --include='*.ts' --include='*.tsx'` returns zero results (excluding plan/doc files)
2. `grep -rn '"local"\|"sqlite"\|SQLitePath' internal/ cmd/ --include='*.go'` returns zero results (catches config string literals)
3. `go build ./cmd/server/` succeeds with no LOCAL imports
4. `go test ./...` passes with zero failures
5. `cd web && npx vitest run` passes with zero failures
6. `internal/localstore/` directory does not exist
7. `internal/platform/db/sqlite.go` does not exist
8. `internal/platform/db/migrations_sqlite/` does not exist
9. The server binary has no SQLite dependency (`go mod tidy` removed it)

### Artifacts

1. Modified `internal/platform/runtime/mode.go` — only STANDARD and SCALED modes
2. Simplified `internal/platform/runtime/bootstrap.go` — Postgres-only DB init
3. Simplified `cmd/server/main.go` — no SQLite branches
4. OIDC-only `LoginPage.tsx`
5. Simplified frontend — no `isLocalMode` conditionals

## Progress Tracking

- [x] Task 1: Remove LOCAL mode constants, config, bootstrap paths, and authz bypass
- [x] Task 2: Clean server wiring and remaining backend references
- [x] Task 3: Remove local auth provider and login handler
- [x] Task 4: Delete localstore/ package and SQLite layer
- [x] Task 5: Remove LOCAL conditionals from frontend
- [x] Task 6: Update all test files
- [x] Task 7: Update documentation

**Total Tasks:** 7 | **Completed:** 7 | **Remaining:** 0

## Implementation Tasks

**⚠️ Task ordering keeps the build green.** Tasks 1-2 remove references before Task 4 deletes files. The build compiles after each task.

### Task 1: Remove LOCAL Mode Constants, Config, Bootstrap Paths, and Authz Bypass

**Objective:** Remove the `ModeLocal` constant, all LOCAL-specific provider constants, LOCAL config validation/defaults, LOCAL bootstrap branches, the `DBConnection.SQLite` field, and the local authz checker.

**Dependencies:** None

**Files:**

- Delete: `internal/rebac/local_checker.go`
- Delete: `internal/rebac/local_checker_test.go`
- Modify: `internal/platform/runtime/mode.go` — remove `ModeLocal`, `AuthProviderLocal`, `AuthzProviderLocal`, `DBProviderSQLite`, `SessionProviderMemory` constants; remove LOCAL from `IsValidMode`
- Modify: `internal/platform/runtime/bootstrap.go` — remove `DBConnection.SQLite` field, `initDB` SQLite case, `initSessionStore` memory case, `initAuthProvider` local case, `initAuthzChecker` local case, `runSQLiteMigrations` function; remove `database/sql` import; update error message to "must be standard or scaled"
- Modify: `internal/platform/runtime/capabilities.go` — remove `ModeLocal` case from `GetCapabilities`
- Modify: `internal/platform/config/config.go` — remove `SQLitePath` field from `Config` struct, remove `"local"` from `validateMode()` switch (line 156), remove `"local"` case from `defaultProviders()` (lines 165-172), remove `CHATPLATFORM_SQLITE_PATH` env var read (line 114), update `ProvidersConfig` comments to remove `local`/`sqlite`/`memory` options

**Key Decisions / Notes:**

- `mode.go`: Remove these constants entirely: `ModeLocal`, `AuthProviderLocal`, `AuthzProviderLocal`, `DBProviderSQLite`, `SessionProviderMemory`. Keep `ModeStandard`, `ModeScaled`, `AuthProviderOIDC`, `AuthzProviderSpiceDB`, `SessionProviderPostgres`, `DBProviderPostgres`, `RAGProviderDisabled`, `RAGProviderSidecar`
- `config.go` is the entry point for mode validation — if it still accepts `"local"`, users can configure LOCAL mode after all implementations are removed, causing a runtime panic in bootstrap.go. Must be updated here.
- `bootstrap.go`: `DBConnection` struct loses its `SQLite` field. All `init*` functions only have their STANDARD path. `runSQLiteMigrations` is deleted.
- `capabilities.go:26-36` `ModeLocal` case is deleted. Default case already falls through to STANDARD.
- `rebac/local_checker.go` implements `rebac.Checker` interface with owner-all semantics — delete entirely.
- `SessionProviderMemory` is only used in LOCAL-related test code — verified by grep. Safe to remove.

**Definition of Done:**

- [ ] `ModeLocal` does not exist in production code
- [ ] `internal/rebac/local_checker.go` does not exist
- [ ] `DBConnection` struct has no `SQLite` field
- [ ] `config.go` rejects `"local"` as a mode value
- [ ] `go vet ./internal/platform/... ./internal/rebac/...` passes

**Verify:**

- `grep -r "ModeLocal\|AuthProviderLocal\|AuthzProviderLocal\|DBProviderSQLite\|SessionProviderMemory" internal/platform/runtime/` → no results
- `grep -r "LocalChecker\|local_checker" internal/rebac/` → no results
- `grep -rn '"local"\|SQLitePath\|"sqlite"' internal/platform/config/config.go` → no results

### Task 2: Clean Server Wiring and Remaining Backend References

**Objective:** Update `cmd/server/main.go` to remove all LOCAL branches, delete `RegisterUnavailableRoutes` and `RegisterProviderRoutes`, and clean remaining comments.

**Dependencies:** Task 1

**Files:**

- Modify: `cmd/server/main.go` — remove `localstore` import, all `rt.DB.SQLite != nil` branches (lines 103-104, 176-182, 246, 275-276, 350-354, 369-370, 410-411, 487-488, 517-520), `RegisterUnavailableRoutes` call, `RegisterProviderRoutes` call
- Modify: `internal/openaicompat/routes.go` — remove `RegisterUnavailableRoutes` function (lines 116-126)
- Delete: `internal/openaicompat/local_mode_test.go`
- Modify: `internal/admin/handler.go` — remove `RegisterProviderRoutes` function (lines 579-590, dead code after SQLite branch removal in main.go)
- Modify: `internal/chat/handler.go` — update comment at line 199 from "LOCAL mode" to "no authz filtering"
- Modify: `internal/chat/attachment_handler_test.go` — update comment at line 26

**Key Decisions / Notes:**

- `cmd/server/main.go` has ~12 `rt.DB.SQLite != nil` branches. After removal, each section keeps only the Postgres path. Where the pattern is `if rt.DB.Pool != nil { ... } else if rt.DB.SQLite != nil { ... }`, collapse to just the Pool path.
- `main.go:523` calls `adminHandler.RegisterProviderRoutes(r)` in the SQLite branch. After removing that branch, `RegisterProviderRoutes` in `admin/handler.go` has zero callers — delete it.
- `main.go:410-411` — remove the `else` branch that calls `RegisterUnavailableRoutes`. OpenAI-compatible routes always registered.
- **Note:** `if rt.DB.Pool != nil` guards become always-true after this change. Flattening them is a follow-up — not in scope for this plan (would expand the diff significantly).
- After this task, `go build ./cmd/server/` should succeed (the localstore import is removed, and localstore/ files still exist but are no longer imported).

**Definition of Done:**

- [ ] `go build ./cmd/server/` succeeds
- [ ] No `localstore` import in main.go
- [ ] No `rt.DB.SQLite` references in main.go
- [ ] `RegisterUnavailableRoutes` does not exist
- [ ] `RegisterProviderRoutes` does not exist
- [ ] `grep -r "LOCAL" cmd/server/main.go` → no results

**Verify:**

- `go build ./cmd/server/` → success
- `grep -rn "SQLite\|localstore\|RegisterUnavailable\|RegisterProviderRoutes\|LOCAL" cmd/server/main.go internal/admin/handler.go internal/openaicompat/routes.go` → no results

### Task 3: Remove Local Auth Provider and Login Handler

**Objective:** Delete the local auth provider, local user store, and the `/auth/local/login` route handler.

**Dependencies:** Task 1 (AuthProviderLocal removed from bootstrap)

**Files:**

- Delete: `internal/auth/local_provider.go`
- Delete: `internal/auth/local_store.go`
- Delete: `internal/auth/local_provider_test.go`
- Modify: `internal/auth/handler.go` — remove `HandleLocalLogin` (line 311+), update error message at line 56
- Modify: `internal/auth/routes.go` — remove `/auth/local/login` route (line 14)

**Key Decisions / Notes:**

- `HandleLocalLogin` (handler.go:311-390) checks `h.provider.(*LocalAuthProvider)` type assertion — remove entire function
- `handler.go:56` error message says "use /auth/local/login" — change to "login not available in this mode"
- `routes.go:14` registers `r.Post("/auth/local/login", h.HandleLocalLogin)` — remove this line
- `local_store.go` defines `LocalStore` interface and `SQLiteLocalStore` — delete entire file
- Build should remain green since Task 1 already removed the bootstrap wiring for `AuthProviderLocal`

**Definition of Done:**

- [ ] No `local_provider.go`, `local_store.go`, or `local_provider_test.go` in `internal/auth/`
- [ ] `HandleLocalLogin` function does not exist in handler.go
- [ ] `/auth/local/login` route does not exist in routes.go
- [ ] `go build ./cmd/server/` still succeeds
- [ ] `go test ./internal/auth/...` passes

**Verify:**

- `grep -r "HandleLocalLogin\|local/login\|LocalAuthProvider\|LocalStore\|SQLiteLocalStore" internal/auth/` → no results

### Task 4: Delete localstore/ Package and SQLite Layer

**Objective:** Remove the entire `internal/localstore/` package (8 files) and `internal/platform/db/sqlite.go`. Run `go mod tidy` to drop SQLite dependency.

**Dependencies:** Task 2 (main.go no longer imports localstore)

**Files:**

- Delete: `internal/localstore/provider_store.go`
- Delete: `internal/localstore/model_store.go`
- Delete: `internal/localstore/conversation_store.go`
- Delete: `internal/localstore/message_store.go`
- Delete: `internal/localstore/share_store.go`
- Delete: `internal/localstore/prompt_store.go`
- Delete: `internal/localstore/workspace_store.go`
- Delete: `internal/localstore/integration_test.go`
- Delete: `internal/platform/db/sqlite.go`
- Delete: `internal/platform/db/migrations_sqlite/` (entire directory — LOCAL-specific SQLite schema)

**Key Decisions / Notes:**

- Safe to delete because Task 2 already removed all imports and references from main.go
- `internal/platform/db/sqlite.go` contains `SQLiteDB` struct, `NewSQLiteDB`, and `HealthCheck` — delete entirely
- `internal/platform/db/migrations_sqlite/` contains LOCAL-specific SQLite schema scripts (`000001_local_users.sql`, `000002_core_tables.sql`) — delete entire directory since `runSQLiteMigrations` is removed in Task 1
- Run `go mod tidy` after deletion to remove SQLite dependency from go.mod/go.sum
- Build should remain green — no remaining references to deleted code

**Definition of Done:**

- [ ] `internal/localstore/` directory does not exist
- [ ] `internal/platform/db/sqlite.go` does not exist
- [ ] `go build ./cmd/server/` succeeds
- [ ] `go mod tidy` completes without error
- [ ] No SQLite import in go.mod (verify with `grep sqlite go.mod`)

**Verify:**

- `ls internal/localstore/ 2>&1` → "No such file or directory"
- `ls internal/platform/db/sqlite.go 2>&1` → "No such file or directory"
- `ls internal/platform/db/migrations_sqlite/ 2>&1` → "No such file or directory"
- `go build ./cmd/server/` → success
- `grep -i sqlite go.mod` → no results

### Task 5: Remove LOCAL Conditionals from Frontend

**Objective:** Remove all `isLocalMode` detection and conditional rendering from the frontend. LoginPage becomes OIDC-only.

**Dependencies:** None (can run in parallel with backend tasks)

**Files:**

- Modify: `web/src/pages/LoginPage.tsx` — remove local login form (`handleLocalLogin`, username/password inputs), keep only OIDC redirect
- Modify: `web/src/pages/HelpPage.tsx` — remove `isLocalMode` check (line 18), LOCAL label (line 66-67), conditional text (lines 71-72, 84)
- Modify: `web/src/App.tsx` — line 37-38: remove `isLocalMode` variable, change `isAdmin` to just `user?.groups?.includes('platform-admins')`
- Modify: `web/src/components/Layout.tsx` — line 33-34: remove `isLocalMode` variable, change `isAdmin` to just `user?.groups?.includes('platform-admins')`
- Modify: `web/src/components/HealthBanner.tsx` — line 13-14: remove `isLocalMode` detection. Line 17: remove `isLocalMode ||` from health check. Line 35: remove `!isLocalMode &&` gate — always show SpiceDB warnings.

**Key Decisions / Notes:**

- `LoginPage.tsx` currently has two auth modes: local form + OIDC redirect. After this change, the page should auto-redirect to OIDC login (Keycloak) if not authenticated. Remove the `handleLocalLogin` function, the username/password form elements, and all local login state.
- `isLocalMode` is detected via `capabilities?.Collaboration === false`. After removal, all capabilities are STANDARD (Collaboration=true), so the check would always be false. Remove the variable entirely.
- `App.tsx:38` and `Layout.tsx:34` both use `isLocalMode || user?.groups?.includes('platform-admins')` for admin detection — simplify to just the groups check.
- `HealthBanner.tsx:17` — SpiceDB should always be checked for health. Remove the LOCAL bypass.

**Definition of Done:**

- [ ] No `isLocalMode` variable in any frontend file
- [ ] LoginPage only shows OIDC redirect (no username/password form)
- [ ] `cd web && npx tsc --noEmit` passes
- [ ] `cd web && npx vitest run src/pages/LoginPage.test.tsx src/pages/HelpPage.test.tsx src/App.test.tsx` passes (if tests exist)

**Verify:**

- `grep -r "isLocalMode\|localMode\|LOCAL" web/src/ --include='*.tsx' --include='*.ts'` → no results (excluding test files updated in Task 6)

### Task 6: Update All Test Files

**Objective:** Remove or update all test cases that reference LOCAL mode, `ModeLocal`, `isLocalMode`, or LOCAL-specific behavior.

**Dependencies:** Task 1, 2, 3, 4, 5

**Files:**

- Modify: `internal/platform/runtime/mode_test.go` — remove `ModeLocal`, `AuthProviderLocal`, `AuthzProviderLocal`, `SessionProviderMemory` assertions (lines 11, 30, 37, 41, 45)
- Modify: `internal/platform/runtime/capabilities_test.go` — remove LOCAL capabilities test (lines 11, 82)
- Modify: `internal/platform/runtime/health_test.go` — remove LOCAL health report tests (lines 12-24, 46)
- Modify: `internal/platform/runtime/handler_test.go` — remove LOCAL capabilities handler test (lines 15-16)
- Modify: `internal/platform/runtime/bootstrap_test.go` — remove LOCAL bootstrap test (lines 27-42)
- Modify: `internal/platform/config/config_test.go` — remove LOCAL mode test (line 96), provider override LOCAL tests (lines 134-152), `defaultProviders` LOCAL test (line 169), `TestSQLitePath` (line 201)
- Modify: `cmd/server/capabilities_test.go` — remove LOCAL capabilities test (line 13)
- Modify: `web/src/contexts/CapabilitiesProvider.test.tsx` — remove LOCAL capabilities test (lines 29-40)
- Modify: `web/src/components/HealthBanner.test.tsx` — remove LOCAL mode banner test (line 40)
- Modify: `web/src/components/Layout.test.tsx` — remove LOCAL mode layout test (line 72)
- Modify: `web/src/pages/LoginPage.test.tsx` — review and update if component interface changed (local login form removal may affect test props)
- Modify: `internal/chat/attachment_handler_test.go` — update comment only (line 26)

**Key Decisions / Notes:**

- Most test files have isolated LOCAL test cases that can be deleted without affecting other tests
- `mode_test.go`: remove `assert.True(t, IsValidMode("local"))` and constant equality assertions for LOCAL constants
- `capabilities_test.go`: remove the entire LOCAL capabilities test case, keep STANDARD/SCALED tests
- `bootstrap_test.go`: remove the entire LOCAL bootstrap test case
- `config_test.go`: remove 4 test functions/sections: LOCAL mode load, provider override with `"local"` values, default providers for LOCAL, and SQLitePath test
- `LoginPage.test.tsx`: after Task 5 removes local login form, verify test still passes — component no longer has local auth state/props
- Frontend test files: remove individual `it()` or `describe()` blocks for LOCAL behavior

**Definition of Done:**

- [ ] `go test ./...` passes with 0 failures
- [ ] `cd web && npx vitest run` passes with 0 failures
- [ ] No test references `ModeLocal`, `isLocalMode`, or "LOCAL mode"

**Verify:**

- `go test ./... -count=1` → all pass
- `cd web && npx vitest run` → all pass
- `grep -r "ModeLocal\|isLocalMode\|LOCAL.*mode" internal/ cmd/ web/src/ --include='*.go' --include='*.ts' --include='*.tsx' --include='*.test.*'` → no results

### Task 7: Update Documentation

**Objective:** Remove LOCAL mode documentation and references from guides and user stories.

**Dependencies:** None (can run in parallel)

**Files:**

- Delete: `docs/guides/local-mode.md`
- Modify: `docs/user-stories.md` — remove LOCAL user stories
- Modify: `docs/guides/ramalama-provider-setup.md` — remove LOCAL mode references

**Key Decisions / Notes:**

- `local-mode.md` is the dedicated LOCAL mode guide — delete entirely
- `user-stories.md` likely has LOCAL-specific stories — search and remove
- `ramalama-provider-setup.md` may reference LOCAL as a deployment option — update to reference STANDARD only
- Other plan/spec docs in `docs/plans/` and `docs/superpowers/` that mention LOCAL are historical records — leave them as-is (they describe past decisions, not active guidance)

**Definition of Done:**

- [ ] `docs/guides/local-mode.md` does not exist
- [ ] No active guide or user story references LOCAL as a supported deployment mode
- [ ] `ramalama-provider-setup.md` references STANDARD mode only

**Verify:**

- `grep -r "LOCAL.*mode\|local.*mode" docs/guides/ docs/user-stories.md` → no results (excluding historical plan files)
