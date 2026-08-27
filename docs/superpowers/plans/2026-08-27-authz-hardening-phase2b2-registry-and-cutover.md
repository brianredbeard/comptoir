# Authz Hardening Phase 2b-2+3: Policy Registry + Dispatcher Cutover — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax. The dispatcher cutover (Tasks 3-4) touches every request's auth path — **inline execution recommended**.

**Goal:** Give every route a declarative authorization `Policy` in one central registry (validated by a manifest test), then wire the `routeauthz` dispatcher as the pre-handler enforcement boundary in **log mode**, removing the per-group auth/`RejectGatewayKey`/OpenAI-rewriter middleware and the `AdminOnly`/inline `platform-admins` checks it supersedes.

**Architecture:** A single `routePolicies` table (`cmd/server/routepolicies.go`) declares `(method, pattern) → routeauthz.Policy` for every route `buildRouter` mounts. A manifest test walks a maximally-configured `buildRouter` output and asserts the mounted route set equals the table (and the table is internally consistent). `run()` builds the registry from that table and wraps the mux: `infra → routeauthz.New(dispatcher cfg) → mux`. The dispatcher authenticates (via the existing `auth.Middleware`, now injected once), evaluates the policy, and dispatches. The old per-group `authMiddleware`/`RejectGatewayKey`/`OpenAIErrorRewriterMiddleware` and `admin.AdminOnly`/inline `platform-admins` checks are removed because the dispatcher now performs those jobs. Ships with `CHATPLATFORM_AUTHZ_UNREGISTERED_ROUTE=log` (default) — a separate later step flips to `deny` after a soak.

**Tech Stack:** Go 1.26, go-chi/v5, `internal/authz/routeauthz` (Phase 2a), `internal/auth`, testify.

**Spec:** `docs/superpowers/specs/2026-08-24-authz-hardening-tm004-tm027-design.md` (Components B, C, D). The `log→deny` flip is Phase 2b-4 (time-gated, out of scope here).

## Global Constraints

- Go 1.26; `gofmt -w` every changed file.
- Ends green: `go build ./...`, `go vet ./...`, `go test ./...` (0 failures).
- **Single source of truth:** the `routePolicies` table is BOTH the dispatcher's registry and the manifest's expectation. Never maintain a second list. The registry is built from the table via `routeauthz.Registry.Set`.
- **Minimal-risk cutover:** resource routes that today enforce authorization inside their handler keep doing so — classify them `HandlerEnforced` (the handler's existing ReBAC check remains). Only routes whose *only* gate was `AdminOnly`/inline `platform-admins` move to `PlatformAdmin`; only genuinely public routes are `Public`. Tightening `HandlerEnforced → Permission` is a later phase.
- **Manifest completeness:** the manifest test must fail if any mounted route lacks a table entry, or the table has an entry for an unmounted route, or a `Permission` entry is missing `ResourceType`/`Perm`/`IDParam`, or an `Authenticated`/`HandlerEnforced` entry lacks a justification, or two entries share a key.
- Fail-closed: registered-policy denials always deny regardless of the unregistered toggle.
- Commit trailer: `Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>`.
- Branch `security/authz-hardening-phase2b2` (created off `main`). Do not push.

## File Structure

- `cmd/server/routepolicies.go` — **create**: the `routePolicies` table (`[]RoutePolicyEntry`) + `buildRegistry()` + justification metadata.
- `cmd/server/routepolicies_test.go` — **create**: the manifest test (maximal router builder + consistency checks).
- `cmd/server/router.go` — **modify**: none for policy; but the metrics route uses `r.Handle` (all methods) — the manifest classifies it.
- `cmd/server/main.go` — **modify**: build the registry, wrap the mux with the dispatcher (log mode), inject renderers + AuthErrorWrappers; remove per-group `authMiddleware`/`RejectGatewayKey`/`OpenAIErrorRewriterMiddleware`.
- `internal/admin/handler.go`, `internal/usage/handler.go`, `internal/admin/profile_handler.go`, `internal/mcpctrl/handler.go`, `internal/feedback/handler.go`, `internal/chat/message_handler.go` — **modify**: remove `AdminOnly` wrappers / inline `platform-admins` checks superseded by `PlatformAdmin` policy (Task 4).

---

## Task 1: Manifest test harness + empty registry (the completeness oracle)

**Files:**
- Create: `cmd/server/routepolicies.go` (skeleton), `cmd/server/routepolicies_test.go`

**Interfaces:**
- Produces: `type RoutePolicyEntry struct { Method, Pattern string; Policy routeauthz.Policy; Justify string }`; `var routePolicies []RoutePolicyEntry`; `func buildRegistry() *routeauthz.Registry`; a test helper `maximalRouterDeps(t)` that builds every handler with nil/in-memory deps so `buildRouter` mounts the maximal route set.

- [ ] **Step 1: Write the skeleton + registry builder**

Create `cmd/server/routepolicies.go`:

```go
package main

import "github.com/redhat/chatplatform/internal/authz/routeauthz"

// RoutePolicyEntry declares one route's authorization policy. Justify is required
// (non-empty) for Authenticated and HandlerEnforced entries — a one-line reason
// the route is safe with only-a-principal / handler-enforced authorization.
type RoutePolicyEntry struct {
	Method  string
	Pattern string
	Policy  routeauthz.Policy
	Justify string
}

// routePolicies is the single source of truth: it is both the dispatcher's
// registry and the manifest test's expectation. One entry per mounted route.
var routePolicies = []RoutePolicyEntry{
	// filled in Task 2, driven by the manifest test
}

// buildRegistry builds the routeauthz.Registry from routePolicies.
func buildRegistry() *routeauthz.Registry {
	reg := routeauthz.NewRegistry()
	for _, e := range routePolicies {
		reg.Set(e.Method, e.Pattern, e.Policy)
	}
	return reg
}
```

- [ ] **Step 2: Write the maximal-router test helper**

In `cmd/server/routepolicies_test.go`, add `maximalRouterDeps(t *testing.T) RouterDeps` that constructs EVERY handler with nil/in-memory stores and a no-op `AuthMiddleware`, and enables optional sub-route surfaces (e.g. usage `WithGuardrailStore`/`WithGatewayKeyStore`) with harmless fakes so the maximal route set is mounted. Handler `RegisterRoutes` methods register via method values and do not deref at registration, so nil-store handlers register cleanly (proven by the Phase 2b-1 smoke test). Provide `MetricsHandler` non-nil and `Runtime: &runtime.Runtime{}`. (Where a specific handler's route set is gated by a non-nil store, pass a zero-value store so the routes mount; note each such case in a comment.)

- [ ] **Step 3: Write the failing manifest test**

```go
func TestRoutePolicies_Manifest(t *testing.T) {
	r := chi.NewRouter()
	mux := buildRouter(r, maximalRouterDeps(t))

	// Collect mounted routes.
	mounted := map[routeauthz.RouteKey]bool{}
	require.NoError(t, chi.Walk(mux, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		mounted[routeauthz.RouteKey{Method: method, Pattern: route}] = true
		return nil
	}))

	// Table keyed for lookup + duplicate detection.
	table := map[routeauthz.RouteKey]RoutePolicyEntry{}
	for _, e := range routePolicies {
		k := routeauthz.RouteKey{Method: e.Method, Pattern: e.Pattern}
		_, dup := table[k]
		assert.False(t, dup, "duplicate policy entry for %s %s", e.Method, e.Pattern)
		table[k] = e
	}

	// Every mounted route has a policy.
	for k := range mounted {
		_, ok := table[k]
		assert.True(t, ok, "mounted route %s %s has NO policy entry", k.Method, k.Pattern)
	}
	// Every policy entry maps to a mounted route.
	for k := range table {
		assert.True(t, mounted[k], "policy entry %s %s maps to NO mounted route", k.Method, k.Pattern)
	}
	// Per-entry consistency.
	for k, e := range table {
		switch e.Policy.Authz {
		case routeauthz.Permission:
			assert.NotEmpty(t, e.Policy.ResourceType, "%v: Permission needs ResourceType", k)
			assert.NotEmpty(t, e.Policy.Perm, "%v: Permission needs Perm", k)
			assert.NotEmpty(t, e.Policy.IDParam, "%v: Permission needs IDParam", k)
		case routeauthz.Authenticated, routeauthz.HandlerEnforced:
			assert.NotEmpty(t, e.Justify, "%v: Authenticated/HandlerEnforced needs a justification", k)
		}
	}
}
```

- [ ] **Step 4: Run — expect FAIL listing every mounted route without a policy**

Run: `go test ./cmd/server/ -run TestRoutePolicies_Manifest -v`
Expected: FAIL with one "mounted route ... has NO policy entry" line per route. This list IS the work-list for Task 2. If instead it panics building the router, fix `maximalRouterDeps` (a handler needing a non-nil store to register) before proceeding.

- [ ] **Step 5: Commit the harness**

```bash
git add cmd/server/routepolicies.go cmd/server/routepolicies_test.go
git commit -m "test(server): route-policy manifest harness (TM-027, Component D)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>"
```

---

## Task 2: Populate the policy table until the manifest is green

**Files:** Modify `cmd/server/routepolicies.go`.

Fill `routePolicies` using the manifest failure list from Task 1 Step 4 as the exact route inventory. Assign each route a policy by these rules (least-privilege, minimal-risk cutover):

- **Public** (no auth): `GET /healthz`, `GET /readyz`, `GET /api/v1/openapi.json`, `GET /api/v1/capabilities`, the SPA/asset/upload/public-share routes (`GET /*`, `GET /public/uploads/*`, `GET /public/conversations/{token}`, `GET /.well-known/agent-card.json`), and the public auth routes (login/callback). `GET /metrics` → `Public` (its own token/network gate lives in the handler, TM-010).
- **PlatformAdmin** (+ `StepUp`/`ErrorStyle` per the spec's route policy table): every route currently wrapped by `admin.AdminOnly` or an inline `platform-admins` check — all `/api/v1/admin/*` (providers/users/system/audit/usage/budgets/gateway-keys/guardrails), `/api/v1/admin/users/{userId}/profile`, `/api/v1/admin/moderation*`, and `PUT/GET /api/v1/mcp/config/allowed-hosts`. Copy the exact step-up flags from the spec's "Route policy table".
- **`/openai/v1/*`** → `Policy{Authz: Authenticated, AllowGatewayKey: true, ErrorStyle: "openai", Justify: "gateway runtime enforces model/tool/budget authz internally via its policy pipeline"}` (the AI-gateway runtime performs resource authz; the dispatcher only authenticates + confines credentials + shapes errors).
- **HandlerEnforced** (+ `Scopes` where the route had `RequireScope`, + `Justify` naming the handler's existing ReBAC check): the resource routes whose handler already authorizes — chat (`chat:read`/`chat:write` scopes), messages, attachments, mcp servers, documents, workspaces/collab, agents, prompts, feedback votes, sharing create/revoke, saved queries, PAT management. Each keeps its inline check this phase.
- **Authenticated** (+ `Justify`): only routes operating solely on the caller's own principal (e.g. `GET /api/v1/me` if present, PAT self-list). Justify each.

- [ ] **Step 1: Add entries** for every route from the failure list, per the rules. For the admin routes, transcribe method+path+StepUp+ErrorStyle from the spec's route table verbatim.

- [ ] **Step 2: Run the manifest test to green**

Run: `go test ./cmd/server/ -run TestRoutePolicies_Manifest -v`
Iterate until PASS: add missing entries, remove orphans, fix `Permission`/justification consistency. Every mounted route now has a validated policy.

- [ ] **Step 3: Commit the table**

```bash
git add cmd/server/routepolicies.go
git commit -m "feat(server): declare authorization policy for every route (TM-027)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>"
```

---

## Task 3: Wire the dispatcher in log mode

**Files:** Modify `cmd/server/main.go`.

**Interfaces:**
- Consumes: `routeauthz.New(routeauthz.Config{...})`, `buildRegistry()`, existing `authMiddleware`, `metricsHandler`, `oaiproto.WriteError`, `api.WriteError`, `openaicompat.OpenAIErrorRewriterMiddleware`.

- [ ] **Step 1: Build the dispatcher and wrap the mux.** After `buildRouter(r, ...)`, replace `srv.Handler = r` with a dispatcher wrapping `r`:

```go
	reg := buildRegistry()
	unregMode := os.Getenv("CHATPLATFORM_AUTHZ_UNREGISTERED_ROUTE") // "deny" | "log" (default log)
	serverHandler := routeauthz.New(routeauthz.Config{
		Mux:                 r,
		Matcher:             r,
		Registry:            reg,
		AuthMiddleware:      authMiddleware,
		Checker:             rt.AuthzChecker,
		EnforceUnregistered: unregMode == "deny",
		Renderers: map[string]routeauthz.ErrorRenderer{
			"":       func(w http.ResponseWriter, status int, code, msg string) { api.WriteError(w, status, code, msg) },
			"openai": func(w http.ResponseWriter, status int, _ , msg string) { oaiproto.WriteError(w, status, msg) },
		},
		AuthErrorWrappers: map[string]func(http.Handler) http.Handler{
			"openai": openaicompat.OpenAIErrorRewriterMiddleware,
		},
		Logger: logger,
	})
```

(Re-add the `pkg/api` and `oaiproto` and `openaicompat` imports to main.go.) Set `srv.Handler = serverHandler`. NOTE: the infra middleware is on `r` (the mux). The dispatcher wraps `r`, so infra runs *inside* `r.ServeHTTP` on the allow path — acceptable for this phase; a later refinement can move infra outside the dispatcher (spec's `infra → dispatcher → mux`). Document this as a known ordering nuance: **denials rendered by the dispatcher do NOT yet pass through infra middleware** (request-ID/security-headers) — a `log`-mode deployment does not emit registered-policy denials for currently-correct routes, so this is acceptable until 2b-3-refine/2b-4; add a ledger note.

- [ ] **Step 2: Build + vet + full suite.** `gofmt -w cmd/server/ && go build ./... && go vet ./... && go test ./...` → 0 failures. In log mode with the old gates still in place, behavior is unchanged (dispatcher authenticates + evaluates, old gates also run — double-auth is harmless for this step; Task 4 removes the old gates).

- [ ] **Step 3: Add an integration test** `cmd/server/dispatch_integration_test.go`: build `serverHandler` over a maximal router with a fake `AuthMiddleware` that injects a platform-admin principal and a fake checker that allows; assert a `PlatformAdmin` route returns non-401/403; then with a non-admin principal + denying checker, assert 403; and an unregistered raw route in `log` mode passes, in `deny` mode 403.

- [ ] **Step 4: Commit.**

```bash
git add cmd/server/main.go cmd/server/dispatch_integration_test.go
git commit -m "feat(server): enforce route policies via the pre-handler dispatcher (log mode) (TM-027)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>"
```

---

## Task 4: Remove the superseded gates

**Files:** Modify `cmd/server/router.go`, `cmd/server/main.go`, and the admin/usage/profile/mcpctrl/feedback/chat handlers.

Now that the dispatcher enforces authentication (`AuthMiddleware`), gateway-key confinement (`AllowGatewayKey`), OpenAI error shaping (`AuthErrorWrappers`+`ErrorStyle`), and platform-admin (`PlatformAdmin` policy), remove the redundant in-mux gates so there is one enforcement path.

- [ ] **Step 1: Remove per-group middleware in `buildRouter`** (`router.go`): drop `r.Use(authMiddleware)`, `r.Use(auth.RejectGatewayKey)`, and `r.Use(openaicompat.OpenAIErrorRewriterMiddleware)` from the route groups (the dispatcher now does authn, gateway-key confinement, and OpenAI error shaping). Keep `r.Use(audit.Middleware(auditLogger))`. The groups remain only for structural grouping.

- [ ] **Step 2: Remove `AdminOnly` / inline `platform-admins` checks** now covered by `PlatformAdmin` policy: `admin.AdminOnly` and its `r.With(AdminOnly)` usages (`internal/admin`, `internal/usage` ~30 routes, `internal/admin/profile_handler.go`, the chat `RegisterAdminMessageRoutes` `adminOnly` param); the inline `platform-admins` group checks in `internal/mcpctrl/handler.go` and `internal/feedback/handler.go`. Replace each `r.With(admin.AdminOnly).Method(...)` with plain `r.Method(...)`. Delete the now-unused `AdminOnly` function.

- [ ] **Step 3: Build + vet + full suite + manifest.** `gofmt -w ... && go build ./... && go vet ./... && go test ./...` → 0 failures; the manifest test still green (patterns unchanged; only middleware removed). Fix any handler/test that referenced `AdminOnly`.

- [ ] **Step 4: Manual smoke (recommend booting):** `! CHATPLATFORM_MODE=dev go run ./cmd/server` and hit `/healthz` (200), an admin route without admin (403 via dispatcher), `/openai/v1/models` unauthenticated (OpenAI-shaped 401). Note results.

- [ ] **Step 5: Commit.**

```bash
git add -A
git commit -m "refactor(server): remove per-group auth + AdminOnly gates superseded by the dispatcher (TM-027)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>"
```

## Self-Review (completed by plan author)

- **Spec coverage:** central registry (single source) + manifest test with the full consistency checklist (Task 1-2); dispatcher wired as pre-handler boundary with renderers + AuthErrorWrappers + log-mode toggle (Task 3, Components C); removal of `AdminOnly`/inline checks + per-group middleware, dispatcher as sole gate (Task 4, Component B). `Authenticated` justification enforced by the manifest test. `log→deny` flip = Phase 2b-4 (time-gated).
- **Known nuance (flagged):** this phase wraps the dispatcher AROUND the mux that carries infra middleware, so dispatcher-emitted denials don't traverse infra (request-ID/headers). Acceptable in `log` mode (no registered denials for correct routes); a refine step (or 2b-4) moves infra outside per the spec's `infra → dispatcher → mux`. Ledger this.
- **Minimal-risk cutover:** resource routes stay `HandlerEnforced` (keep proven inline ReBAC checks); only `AdminOnly`-gated routes move to `PlatformAdmin`. Tightening to `Permission` is a later phase. This bounds the blast radius.
- **Manifest feasibility:** confirmed handlers register via method values (no nil-deref); the panic seen in 2b-1 was a nil `AuthMiddleware`, avoided with a no-op in the harness.
- **Placeholder scan:** the exact per-route table is filled by the manifest-test-driven loop (Task 2) with concrete classification rules + the spec's admin table transcribed verbatim; no vague logic. Type names (`routeauthz.Policy/Registry/RouteKey/Config/ErrorRenderer`, `RoutePolicyEntry`, `buildRegistry`) are consistent across tasks.
