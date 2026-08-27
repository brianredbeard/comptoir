# Authz Hardening Phase 2b-1: Decouple Construction from Routing (`buildRouter`) — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax. NOTE: this is an atomic, lifecycle-entangled refactor of `cmd/server/main.go` — **inline execution is recommended over subagents** (moving code with `defer`-based lifetimes needs the whole file in context).

**Goal:** Separate service/handler construction (which owns `defer` lifecycles) from route registration, so the entire router is assembled by a single testable `buildRouter(r chi.Router, deps RouterDeps)` — with **zero behavior change**.

**Architecture:** Today `run()` interleaves service construction (stores, the AI-gateway runtime, the agent engine with `agentEngine.Start(ctx)`/`defer agentEngine.Stop()`) *inside* the `/api/v1` route closures. This refactor hoists ALL construction and its `defer`s up into `run()`, collects the built handlers into a `RouterDeps` struct, and moves the pure route-registration block into `buildRouter`. `run()` then: builds services (defers stay here) → fills `RouterDeps` → `buildRouter(r, deps)` → starts the server. No dispatcher, registry, or policy yet — that is Phase 2b-2/2b-3.

**Tech Stack:** Go 1.26, go-chi/v5, the existing `cmd/server` packages.

**Spec:** `docs/superpowers/specs/2026-08-24-authz-hardening-tm004-tm027-design.md` (Component D: "extract router assembly into a testable buildRouter"). This phase does the extraction only; the manifest test + registry are Phase 2b-2.

## Global Constraints

- Go 1.26; `gofmt -w cmd/server/main.go` before committing.
- **Behavior-preserving:** every route registration must remain 1:1 — same method, pattern, handler, middleware, and capability/DB guard as before. The reviewer diff-checks this.
- Ends green: `go build ./...`, `go vet ./...`, `go test ./...` (0 failures) — the integration suite in `test/integration` is the primary behavior net.
- Lifecycle `defer`s (`agentEngine.Stop`, `vaultClient.Close`, `auditLogger.Close`, `ragClient.Close`, `rt.DB.Pool.Close`, `shutdownTracer`) MUST remain in `run()` (they bind `run()`'s lifetime). `buildRouter` never owns a `defer`.
- Commit trailer: `Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>`.
- Branch `security/authz-hardening-phase2b` (already created off `main`). Do not push.

## Target design

New file `cmd/server/router.go`:

```go
// RouterDeps carries everything buildRouter needs. A nil handler means its
// capability/DB precondition was not met and its routes are not mounted — the
// SAME conditions run() currently guards each block with.
type RouterDeps struct {
	Cfg          *config.Config
	Runtime      *runtime.Runtime          // rt
	Capabilities runtime.Capabilities
	NonDev       bool
	MetricsToken string
	MetricsHandler http.Handler            // promhttp.Handler()

	// Cross-cutting
	AuthMiddleware func(http.Handler) http.Handler
	AuditLogger    *audit.Logger
	ProviderRegistry *llm.ProviderRegistry
	RAGClient      *provider.RAGClient
	AdminUserStore *admin.UserStore
	AgentDiscoveryStore *agents.Store       // for /.well-known/agent-card.json (nil ⇒ skip)

	// Handlers (nil ⇒ not mounted)
	Auth     *auth.Handler
	PAT      *auth.PATHandler
	Chat     *chat.Handler
	Message  *chat.MessageHandler
	Attach   *chat.AttachmentHandler
	OpenAI   *openaicompat.Handler         // pre-built (gateway runtime constructed in run())
	MCP      *mcpctrl.Handler
	Docs     *documents.Handler
	Collab   *collab.Handler
	Agent    *agents.Handler
	Prompt   *prompts.Handler
	Feedback *feedback.Handler
	Admin    *admin.Handler
	Profile  *admin.ProfileHandler
	Usage    *usage.Handler
	Sharing  *sharing.Handler
	Saved    *saved.Handler
}

// buildRouter assembles the full server mux. It performs NO service construction
// and owns NO defer — all lifecycles live in run(). Pure routing.
func buildRouter(deps RouterDeps) *chi.Mux
```

`run()` after the refactor (shape):

```go
r := chi.NewRouter()
// infra middleware (RequestID, trustedRealIP, Logger, Recoverer, securityHeaders,
// rate-limit, otel, CORS) stays applied here via r.Use(...) — unchanged.
... construct every service/handler + register defers (moved up out of closures) ...
mux := buildRouter(RouterDeps{ ...built handlers... })
// but r already has the infra middleware; so buildRouter takes the pre-made *chi.Mux:
```

**Decision (execution):** `buildRouter(r *chi.Mux, deps RouterDeps)` takes the infra-configured router `r` and registers routes onto it (health/metrics/readyz/api/public/assets), returning `r`. Infra `r.Use(...)` stays in `run()` (it depends on `cfg`, `trustedProxies`, rate-limit config already local to `run()`), so buildRouter is pure route registration. Adjust the struct doc/signature accordingly.

## Task 1: Hoist the two hard constructions out of the route closures

**Files:** Modify `cmd/server/main.go`.

The `/openai/v1` group (lines ~556-724) and the agents block (~761-788) construct services inside route closures. Hoist them into `run()` BEFORE the `/api/v1` block, producing `openaiHandler *openaicompat.Handler`, `sharedGatewayRuntime *gwRuntime.Runtime`, and `agentHandler *agents.Handler` as locals. Keep `agentEngine.Start(ctx)` + `defer agentEngine.Stop()` in `run()`.

- [ ] **Step 1: Hoist the OpenAI gateway construction.** Move the entire gateway-runtime construction (the body of the `r.Group` at ~556-724 that builds `modelRouter`, adapters, `gatewayRuntime`, `gwReadOnlyPolicy`, `responseStore`, and selects the `openaicompat.NewHandler(...)` variant) into `run()` before the `/api/v1` block. The result is a single `openaiHandler *openaicompat.Handler` local (built with the same conditional logic: DB-present vs LOCAL-mode `gwRuntime.New()`; responseStore success/failure). Assign `sharedGatewayRuntime` in `run()` too (the agents engine needs it). Do NOT register routes here — only build the handler.

- [ ] **Step 2: Hoist the agent engine.** Move `agentStore`, `mcpStoreForEngine`, `mcpSessionFactory`, `modelStore`, `agentEngine := agents.NewEngine(...)`, `agentEngine.Start(ctx)`, `defer agentEngine.Stop()`, and `agentHandler := agents.NewHandler(...).WithCancelNotifier(agentEngine)` into `run()` (guarded by the same `rt.DB.Pool != nil`). Leave a nil `agentHandler` when the guard is false.

- [ ] **Step 3: Build + verify.** `gofmt -w cmd/server/main.go && go build ./... && go vet ./...`. The `/api/v1` closures now reference the hoisted `openaiHandler`/`agentHandler` locals instead of constructing them. Run `go test ./...`; expect 0 failures (behavior unchanged — construction merely moved earlier in the same function).

- [ ] **Step 4: Commit.**

```bash
git add cmd/server/main.go
git commit -m "refactor(server): hoist openai gateway + agent engine construction out of route closures (TM-027 prep)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>"
```

## Task 2: Hoist the remaining in-closure handler constructions

**Files:** Modify `cmd/server/main.go`.

The protected/admin groups still construct `mcpHandler`, `docHandler`, `adminUserStore`, `collabHandler`, `promptHandler`, `feedbackHandler`, `adminHandler`, `profileHandler`, `usageHandler`, `savedHandler` inline (lines ~731-864). Hoist each construction into `run()` (before the `/api/v1` block), preserving its exact capability/DB guard, producing a nil-able local per handler. The route closures will use these locals.

- [ ] **Step 1: Move each construction up**, one handler at a time, keeping the guard. E.g. `var mcpHandler *mcpctrl.Handler; if capabilities.MCPGovernance && rt.DB.Pool != nil { ...construct... }`. Do the same for docs, collab (+ `adminUserStore`, already partly hoisted), prompt, feedback, admin (+ its `WithGatewaySeeder` closure), profile, usage (+ all its `With*` chaining), saved. `adminUserStore` must be built once, before collab/admin/profile that share it.

- [ ] **Step 2: Build + vet + test.** `gofmt -w cmd/server/main.go && go build ./... && go vet ./... && go test ./...` → 0 failures.

- [ ] **Step 3: Commit.**

```bash
git add cmd/server/main.go
git commit -m "refactor(server): hoist remaining API handler construction out of route closures (TM-027 prep)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>"
```

## Task 3: Extract `buildRouter`

**Files:** Create `cmd/server/router.go`; modify `cmd/server/main.go`.

Now that all handlers are pre-built locals, the route-registration block (from `/healthz` at ~254 through the `r.Handle("/*", assets.Handler())` at ~884) references only those locals + `deps`. Move it into `buildRouter`.

- [ ] **Step 1: Create `cmd/server/router.go`** with `RouterDeps` (fields above) and `func buildRouter(r *chi.Mux, deps RouterDeps) *chi.Mux`. Move the route-registration block verbatim into `buildRouter`, replacing each local reference with `deps.<Field>` and each capability/DB guard with the equivalent `deps.<Handler> != nil` (or `deps.Capabilities.X && deps.Runtime.DB.Pool != nil` where the guard used those). The `EnsureGatewayTuples`/`EnsurePlatformAdmins` bootstrap calls at ~535-547 are NOT routing — leave them in `run()` (move them just before the buildRouter call).

- [ ] **Step 2: Update `run()`** to populate `RouterDeps{...}` from its locals and call `buildRouter(r, deps)`; use the returned mux for `srv.Handler`. Delete the now-moved inline block.

- [ ] **Step 3: Build + vet + full suite.** `gofmt -w cmd/server/ && go build ./... && go vet ./... && go test ./...` → 0 failures. Manually confirm (and note in the report) that every `RegisterRoutes`/`r.Get`/`r.Handle`/`r.Group`/`r.Route`/`r.Use` call from the original block is present in `buildRouter` with identical method+pattern+guard.

- [ ] **Step 4: Smoke test.** Create `cmd/server/router_test.go`: build a minimal `RouterDeps` (only the public bits: `Cfg`, `Capabilities`, a non-nil `MetricsHandler`, nil handlers) and assert via `chi.Walk` that public routes are mounted (`GET /healthz`, `GET /api/v1/capabilities`, `GET /api/v1/openapi.json`) and that a protected route whose handler is nil is absent. This proves buildRouter is callable in a test (the seam Phase 2b-2's manifest test builds on) and that nil-handler guards work.

```go
func TestBuildRouter_PublicRoutesMounted(t *testing.T) {
	r := chi.NewRouter()
	mux := buildRouter(r, RouterDeps{
		Cfg:            &config.Config{Mode: "standard"},
		Capabilities:   runtime.Capabilities{},
		MetricsHandler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}),
	})
	got := map[string]bool{}
	_ = chi.Walk(mux, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		got[method+" "+route] = true
		return nil
	})
	assert.True(t, got["GET /healthz"], "healthz must be mounted")
	assert.True(t, got["GET /api/v1/capabilities"], "capabilities must be mounted")
}
```

Adjust the exact asserted routes to those that mount with all-nil handlers (health/metrics/readyz/capabilities/openapi/assets). If `readyz`/`capabilities` require a non-nil dep to mount, either supply a stub or assert only the truly-unconditional routes — do not weaken the guard to make the test pass.

- [ ] **Step 5: Commit.**

```bash
git add cmd/server/router.go cmd/server/router_test.go cmd/server/main.go
git commit -m "refactor(server): extract buildRouter for a testable router assembly (TM-027, Component D)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>"
```

## Self-Review (completed by plan author)

- **Spec coverage:** Component D's "extract router assembly into a testable `buildRouter(deps)`" — Tasks 1-3. The manifest test, registry/policy table, dispatcher wiring, and enforce flip are explicitly **Phase 2b-2/2b-3/2b-4** and out of scope here.
- **Behavior preservation:** the refactor only moves code earlier within `run()` (construction) and into `buildRouter` (registration); no route/guard/middleware changes. The `defer`-lifetime constraint is called out (defers stay in `run()`), which is the one place a naive extraction breaks. Verification leans on the full `go test ./...` (integration suite) plus a reviewer 1:1 diff check and a buildRouter smoke test.
- **Placeholder scan:** the plan prescribes moving existing code by region + exact struct contract rather than transcribing ~380 lines; each task has concrete build/test/commit gates and the smoke test has real code. No "TBD"/vague-logic steps.
- **Type consistency:** `RouterDeps` fields use the exact handler types from `main.go` (`*auth.Handler`, `*chat.MessageHandler`, `*openaicompat.Handler`, etc.); `buildRouter(r *chi.Mux, deps RouterDeps) *chi.Mux` is used identically in Task 3's `run()` update and the smoke test.
- **Risk note:** this is the highest-integration-risk task of the whole authz effort. The `agentEngine` defer and the inline gateway-runtime construction are the two places to move most carefully; they are isolated into Task 1 so a reviewer can gate them before the bulk move.
