# Authz Hardening Phase 2a: routeauthz Core (Registry + Dispatcher) — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a self-contained `internal/authz/routeauthz` package — a route-authorization Policy/Registry plus a pre-handler enforcement Dispatcher — unit-tested in isolation, not yet wired into the server.

**Architecture:** A `Registry` maps `(method, routePattern) → Policy`. A `Dispatcher` (http.Handler) wraps the app mux: per request it matches the route into a **private** chi context (never attached to the dispatched request), looks up the policy, runs the injected authentication middleware, evaluates the policy against the authenticated principal, and only then delegates to the mux (which builds its own routing context). Authentication runs before authorization; unregistered routes are governed by a deny|log toggle that never affects registered-policy denials. Error rendering is injected (a renderer per `ErrorStyle`) so the package does not import `openaicompat`.

**Tech Stack:** Go 1.26, go-chi/v5 (`Mux.Match`, `Context.URLParam`/`RoutePattern`, `RouteCtxKey`), internal/auth, internal/authz, internal/rebac, testify.

**Spec:** `docs/superpowers/specs/2026-08-24-authz-hardening-tm004-tm027-design.md` (Component C; the Registry half of Component D). Wiring into `main.go`, `buildRouter` extraction, the manifest test, and admin-route migration are **Phase 2b** — out of scope here.

## Global Constraints

- Go 1.26; run `gofmt -w` on every changed file before committing (repo is gofmt-clean).
- Every task ends green: `go build ./...`, `go vet ./...`, `go test ./internal/authz/...`.
- Fail-closed: registered-policy denials (auth, ReBAC, scope, gateway-key) ALWAYS deny; the deny|log toggle applies ONLY to the unregistered-route (no policy entry) case.
- Two-context rule: the private match context is used only for policy lookup + URL-param reads; it is NEVER attached to the request handed to the mux (chi reuses an existing `RouteCtxKey` and would double-populate).
- Authentication before authorization: the injected auth middleware runs before policy evaluation so the principal is present.
- No import of `internal/openaicompat` or `pkg/aigateway/...` from `routeauthz` — error rendering is injected.
- Commit messages end with: `Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>`.
- Work on branch `security/authz-hardening-phase2` (already created off `main`). Do not push.

## File Structure

- `internal/authz/routeauthz/policy.go` — `Authz` enum, `Policy`, `Registry`, `Denial`, `RouteKey`.
- `internal/authz/routeauthz/policy_test.go` — registry tests.
- `internal/authz/routeauthz/evaluate.go` — `Evaluate` (pure decision function).
- `internal/authz/routeauthz/evaluate_test.go` — decision table tests.
- `internal/authz/routeauthz/dispatcher.go` — `Matcher`, `ErrorRenderer`, `Dispatcher`, `NewDispatcher`.
- `internal/authz/routeauthz/dispatcher_test.go` — HTTP tests over a real chi mux.

---

## Task 1: Policy model + Registry

**Files:**
- Create: `internal/authz/routeauthz/policy.go`
- Test: `internal/authz/routeauthz/policy_test.go`

**Interfaces:**
- Produces:
  - `type Authz int` with consts `Public, Authenticated, PlatformAdmin, Permission, HandlerEnforced` (in that iota order).
  - `type Policy struct { Authz Authz; Scopes []string; ResourceType, Perm, IDParam string; StepUp, AllowGatewayKey bool; ErrorStyle string }`.
  - `type Denial struct { Status int; Code, Msg string }`.
  - `type RouteKey struct { Method, Pattern string }`.
  - `type Registry` with `NewRegistry() *Registry`, `(*Registry).Set(method, pattern string, p Policy)`, `(*Registry).Lookup(method, pattern string) (Policy, bool)`, `(*Registry).Routes() []RouteKey` (sorted, for the Phase 2b manifest test).

- [ ] **Step 1: Write the failing test**

Create `internal/authz/routeauthz/policy_test.go`:

```go
package routeauthz

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRegistrySetLookup(t *testing.T) {
	r := NewRegistry()
	r.Set("GET", "/api/v1/admin/users", Policy{Authz: PlatformAdmin})
	r.Set("POST", "/api/v1/admin/users", Policy{Authz: PlatformAdmin, StepUp: true})

	got, ok := r.Lookup("GET", "/api/v1/admin/users")
	assert.True(t, ok)
	assert.Equal(t, PlatformAdmin, got.Authz)
	assert.False(t, got.StepUp)

	got, ok = r.Lookup("POST", "/api/v1/admin/users")
	assert.True(t, ok)
	assert.True(t, got.StepUp)

	_, ok = r.Lookup("DELETE", "/api/v1/admin/users")
	assert.False(t, ok, "unregistered method must miss")

	_, ok = r.Lookup("GET", "/api/v1/nope")
	assert.False(t, ok)
}

func TestRegistryRoutesSorted(t *testing.T) {
	r := NewRegistry()
	r.Set("POST", "/b", Policy{Authz: Public})
	r.Set("GET", "/a", Policy{Authz: Public})
	routes := r.Routes()
	assert.Equal(t, []RouteKey{{"GET", "/a"}, {"POST", "/b"}}, routes)
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/authz/routeauthz/ -run TestRegistry -v`
Expected: FAIL — package/types undefined.

- [ ] **Step 3: Write the implementation**

Create `internal/authz/routeauthz/policy.go`:

```go
// Package routeauthz declares per-route authorization policy and a pre-handler
// dispatcher that enforces it before the matched handler runs (TM-027).
package routeauthz

import "sort"

// Authz is the authorization requirement axis for a route.
type Authz int

const (
	Public          Authz = iota // no authentication or authorization
	Authenticated                // any authenticated principal (own-principal/non-sensitive-global only)
	PlatformAdmin                // platform:system#administer
	Permission                   // checker.Check(ResourceType, URLParam(IDParam), Perm)
	HandlerEnforced              // dispatcher requires a principal; the handler performs the resource check
)

// Policy is the declarative authorization contract for one route.
type Policy struct {
	Authz           Authz
	Scopes          []string // credential-constraint layer for PAT/gateway-key creds (ANDed); "" for none
	ResourceType    string   // for Authz==Permission
	Perm            string   // for Authz==Permission
	IDParam         string   // chi URL param holding the resource ID (for Authz==Permission)
	StepUp          bool     // sensitive admin mutation (Phase 3 consumes)
	AllowGatewayKey bool     // gateway-key principals allowed (only /openai/v1 sets true)
	ErrorStyle      string   // "" = default renderer; "openai" = OpenAI error shape
}

// Denial is a rejected authorization decision.
type Denial struct {
	Status int
	Code   string
	Msg    string
}

// RouteKey identifies a route in the registry.
type RouteKey struct {
	Method  string
	Pattern string
}

// Registry maps (method, route pattern) to its Policy. It is the single source of
// truth the dispatcher enforces and the manifest test reads.
type Registry struct {
	m map[RouteKey]Policy
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{m: make(map[RouteKey]Policy)} }

// Set records the policy for (method, pattern), overwriting any prior entry.
func (r *Registry) Set(method, pattern string, p Policy) {
	r.m[RouteKey{Method: method, Pattern: pattern}] = p
}

// Lookup returns the policy for (method, pattern).
func (r *Registry) Lookup(method, pattern string) (Policy, bool) {
	p, ok := r.m[RouteKey{Method: method, Pattern: pattern}]
	return p, ok
}

// Routes returns all registered keys sorted by method then pattern (stable for
// the manifest test).
func (r *Registry) Routes() []RouteKey {
	out := make([]RouteKey, 0, len(r.m))
	for k := range r.m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Method != out[j].Method {
			return out[i].Method < out[j].Method
		}
		return out[i].Pattern < out[j].Pattern
	})
	return out
}
```

- [ ] **Step 4: Run the test to verify it passes**

Run: `gofmt -w internal/authz/routeauthz/ && go test ./internal/authz/routeauthz/ -run TestRegistry -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/authz/routeauthz/policy.go internal/authz/routeauthz/policy_test.go
git commit -m "feat(routeauthz): route authorization Policy + Registry (TM-027)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>"
```

---

## Task 2: Policy evaluation (pure decision function)

**Files:**
- Create: `internal/authz/routeauthz/evaluate.go`
- Test: `internal/authz/routeauthz/evaluate_test.go`

**Interfaces:**
- Consumes: `Policy`, `Denial` (Task 1); `auth.PrincipalContext`, `auth.AuthMethodPAT`, `auth.AuthMethodGatewayKey`, `auth.PrincipalFromContext` (internal/auth); `authz.RequirePlatformAdmin`, `authz.RequirePermission`, `authz.Target` (internal/authz); `rebac.Checker` (internal/rebac).
- Produces: `func Evaluate(ctx context.Context, p Policy, principal *auth.PrincipalContext, urlParam func(string) string, checker rebac.Checker) *Denial` — returns nil to allow, or a `*Denial`.

Decision order (first failing check wins):
1. Gateway-key confinement: principal is a gateway key AND `!p.AllowGatewayKey` → `403 GATEWAY_KEY_NOT_ALLOWED`.
2. Scopes (credential-constraint): for a scope-limited principal (PAT or gateway key), every scope in `p.Scopes` must be present → else `403 SCOPE_INSUFFICIENT`. Non-scope-limited principals skip this.
3. Authz axis:
   - `Public` → allow (nil).
   - `Authenticated` / `HandlerEnforced` → principal == nil → `401 UNAUTHORIZED`; else allow.
   - `PlatformAdmin` → principal == nil → 401; else `RequirePlatformAdmin` err → `403 FORBIDDEN`.
   - `Permission` → principal == nil → 401; else `RequirePermission` with `ResourceID = urlParam(IDParam)` err → `404 NOT_FOUND` (404-on-deny convention to avoid resource enumeration).

- [ ] **Step 1: Write the failing test**

Create `internal/authz/routeauthz/evaluate_test.go`:

```go
package routeauthz

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/stretchr/testify/assert"
)

// stubChecker returns a fixed Check result; other methods are no-ops.
type stubChecker struct {
	allow bool
	err   error
}

func (s stubChecker) Check(context.Context, rebac.CheckRequest) (bool, error) {
	return s.allow, s.err
}
func (stubChecker) CheckBulk(context.Context, []rebac.CheckRequest) ([]bool, error) { return nil, nil }
func (stubChecker) LookupResources(context.Context, rebac.LookupRequest) (*rebac.LookupResult, error) {
	return nil, nil
}
func (stubChecker) LookupSubjects(context.Context, rebac.LookupRequest) ([]string, error) {
	return nil, nil
}
func (stubChecker) WriteRelationships(context.Context, []rebac.RelationshipUpdate) error { return nil }
func (stubChecker) ReadRelationships(context.Context, rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

func userPrincipal() *auth.PrincipalContext {
	id := uuid.New()
	return &auth.PrincipalContext{PrincipalType: auth.PrincipalUser, UserID: &id, PrincipalID: id.String()}
}

func patPrincipal(scopes ...string) *auth.PrincipalContext {
	p := userPrincipal()
	p.AuthMethod = auth.AuthMethodPAT
	p.Scopes = scopes
	return p
}

func gkPrincipal() *auth.PrincipalContext {
	p := userPrincipal()
	p.AuthMethod = auth.AuthMethodGatewayKey
	return p
}

func noParam(string) string { return "" }

func TestEvaluate(t *testing.T) {
	ctxWith := func(p *auth.PrincipalContext) context.Context {
		return auth.WithPrincipal(context.Background(), p)
	}

	t.Run("public allows anyone", func(t *testing.T) {
		assert.Nil(t, Evaluate(context.Background(), Policy{Authz: Public}, nil, noParam, nil))
	})

	t.Run("authenticated requires a principal", func(t *testing.T) {
		d := Evaluate(context.Background(), Policy{Authz: Authenticated}, nil, noParam, nil)
		assert.Equal(t, 401, d.Status)
		assert.Nil(t, Evaluate(context.Background(), Policy{Authz: Authenticated}, userPrincipal(), noParam, nil))
	})

	t.Run("platform admin allow/deny", func(t *testing.T) {
		p := userPrincipal()
		assert.Nil(t, Evaluate(ctxWith(p), Policy{Authz: PlatformAdmin}, p, noParam, stubChecker{allow: true}))
		d := Evaluate(ctxWith(p), Policy{Authz: PlatformAdmin}, p, noParam, stubChecker{allow: false})
		assert.Equal(t, 403, d.Status)
	})

	t.Run("platform admin fails closed on checker error", func(t *testing.T) {
		p := userPrincipal()
		d := Evaluate(ctxWith(p), Policy{Authz: PlatformAdmin}, p, noParam, stubChecker{err: errors.New("down")})
		assert.Equal(t, 403, d.Status)
	})

	t.Run("permission uses url param and 404s on deny", func(t *testing.T) {
		p := userPrincipal()
		pol := Policy{Authz: Permission, ResourceType: "workspace", Perm: "manage", IDParam: "id"}
		param := func(k string) string {
			if k == "id" {
				return "ws-1"
			}
			return ""
		}
		assert.Nil(t, Evaluate(ctxWith(p), pol, p, param, stubChecker{allow: true}))
		d := Evaluate(ctxWith(p), pol, p, param, stubChecker{allow: false})
		assert.Equal(t, 404, d.Status)
	})

	t.Run("gateway key rejected unless allowed", func(t *testing.T) {
		gk := gkPrincipal()
		d := Evaluate(ctxWith(gk), Policy{Authz: Authenticated}, gk, noParam, nil)
		assert.Equal(t, 403, d.Status)
		assert.Equal(t, "GATEWAY_KEY_NOT_ALLOWED", d.Code)
		assert.Nil(t, Evaluate(ctxWith(gk), Policy{Authz: Authenticated, AllowGatewayKey: true}, gk, noParam, nil))
	})

	t.Run("scopes enforced only for scope-limited creds", func(t *testing.T) {
		pol := Policy{Authz: Authenticated, Scopes: []string{"chat:write"}}
		// PAT missing the scope → denied
		d := Evaluate(ctxWith(patPrincipal()), pol, patPrincipal(), noParam, nil)
		assert.Equal(t, 403, d.Status)
		assert.Equal(t, "SCOPE_INSUFFICIENT", d.Code)
		// PAT with the scope → allowed
		ok := patPrincipal("chat:write")
		assert.Nil(t, Evaluate(ctxWith(ok), pol, ok, noParam, nil))
		// session user (not scope-limited) → scope not required
		u := userPrincipal()
		assert.Nil(t, Evaluate(ctxWith(u), pol, u, noParam, nil))
	})

	t.Run("handler-enforced requires a principal then passes", func(t *testing.T) {
		assert.Equal(t, 401, Evaluate(context.Background(), Policy{Authz: HandlerEnforced}, nil, noParam, nil).Status)
		assert.Nil(t, Evaluate(context.Background(), Policy{Authz: HandlerEnforced}, userPrincipal(), noParam, nil))
	})
}
```

- [ ] **Step 2: Verify auth field/const names before implementing**

Run: `grep -n 'AuthMethodPAT\|AuthMethodGatewayKey\|Scopes \|AuthMethod ' internal/auth/oidc.go internal/auth/scopes.go`
Confirm `auth.AuthMethodPAT`, `auth.AuthMethodGatewayKey`, and `PrincipalContext.AuthMethod`/`.Scopes` exist with those names. Use the real names; do not invent.

- [ ] **Step 3: Run the test to verify it fails**

Run: `go test ./internal/authz/routeauthz/ -run TestEvaluate -v`
Expected: FAIL — `Evaluate` undefined.

- [ ] **Step 4: Write the implementation**

Create `internal/authz/routeauthz/evaluate.go`:

```go
package routeauthz

import (
	"context"

	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz"
	"github.com/redhat/chatplatform/internal/rebac"
)

// Evaluate applies a Policy to an authenticated principal and returns nil to
// allow or a *Denial. urlParam resolves a matched chi URL param (for Permission).
// checker may be nil for policies that don't consult ReBAC.
func Evaluate(ctx context.Context, p Policy, principal *auth.PrincipalContext, urlParam func(string) string, checker rebac.Checker) *Denial {
	// 1. Gateway keys are confined to routes that opt in (replaces RejectGatewayKey).
	if principal != nil && principal.AuthMethod == auth.AuthMethodGatewayKey && !p.AllowGatewayKey {
		return &Denial{Status: 403, Code: "GATEWAY_KEY_NOT_ALLOWED", Msg: "gateway keys may only be used on the /openai/v1 endpoints"}
	}

	// 2. Scope constraint applies only to scope-limited credentials (PAT, gk).
	if principal != nil && isScopeLimited(principal.AuthMethod) {
		for _, want := range p.Scopes {
			if !hasScope(principal.Scopes, want) {
				return &Denial{Status: 403, Code: "SCOPE_INSUFFICIENT", Msg: "credential does not have required scope: " + want}
			}
		}
	}

	// 3. Authorization axis.
	switch p.Authz {
	case Public:
		return nil
	case Authenticated, HandlerEnforced:
		if principal == nil {
			return unauthenticated()
		}
		return nil
	case PlatformAdmin:
		if principal == nil {
			return unauthenticated()
		}
		if err := authz.RequirePlatformAdmin(ctx, checker); err != nil {
			return &Denial{Status: 403, Code: "FORBIDDEN", Msg: "platform admin required"}
		}
		return nil
	case Permission:
		if principal == nil {
			return unauthenticated()
		}
		err := authz.RequirePermission(ctx, checker, authz.Target{
			ResourceType: p.ResourceType,
			ResourceID:   urlParam(p.IDParam),
			Permission:   p.Perm,
		})
		if err != nil {
			// 404-on-deny: do not disclose resource existence to unauthorized callers.
			return &Denial{Status: 404, Code: "NOT_FOUND", Msg: "not found"}
		}
		return nil
	default:
		// Unknown axis fails closed.
		return &Denial{Status: 403, Code: "FORBIDDEN", Msg: "authorization policy error"}
	}
}

func unauthenticated() *Denial {
	return &Denial{Status: 401, Code: "UNAUTHORIZED", Msg: "not authenticated"}
}

func isScopeLimited(m auth.AuthMethod) bool {
	return m == auth.AuthMethodPAT || m == auth.AuthMethodGatewayKey
}

func hasScope(scopes []string, want string) bool {
	for _, s := range scopes {
		if s == want {
			return true
		}
	}
	return false
}
```

- [ ] **Step 5: Run the test to verify it passes**

Run: `gofmt -w internal/authz/routeauthz/ && go test ./internal/authz/routeauthz/ -run TestEvaluate -v`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/authz/routeauthz/evaluate.go internal/authz/routeauthz/evaluate_test.go
git commit -m "feat(routeauthz): policy evaluation decision function (TM-027)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>"
```

---

## Task 3: Dispatcher (pre-handler enforcement)

**Files:**
- Create: `internal/authz/routeauthz/dispatcher.go`
- Test: `internal/authz/routeauthz/dispatcher_test.go`

**Interfaces:**
- Consumes: `Registry`, `Policy`, `Denial`, `Evaluate` (Tasks 1-2); `chi.NewRouteContext`, `chi.Context.Match`/`RoutePattern`/`URLParam` (go-chi/v5); `auth.PrincipalFromContext`; `rebac.Checker`.
- Produces:
  - `type Matcher interface { Match(rctx *chi.Context, method, path string) bool }` (satisfied by `*chi.Mux`).
  - `type ErrorRenderer func(w http.ResponseWriter, status int, code, msg string)`.
  - `type Config struct { Mux http.Handler; Matcher Matcher; Registry *Registry; AuthMiddleware func(http.Handler) http.Handler; Checker rebac.Checker; EnforceUnregistered bool; Renderers map[string]ErrorRenderer; Logger *slog.Logger }`.
  - `func New(cfg Config) http.Handler` — the dispatcher.

Dispatcher.ServeHTTP algorithm:
1. `mc := chi.NewRouteContext(); if !Matcher.Match(mc, method, path)` → `Mux.ServeHTTP(w, r)` (chi 404/405); return. `mc` is never attached to `r`.
2. `policy, ok := Registry.Lookup(method, mc.RoutePattern())`. If `!ok`: `EnforceUnregistered` → render `403 FORBIDDEN` + log error; else log warn + `Mux.ServeHTTP`; return.
3. `Public` → `Mux.ServeHTTP`; return.
4. Else run `AuthMiddleware` around a continuation that: reads `auth.PrincipalFromContext(r.Context())`, calls `Evaluate(...)` with `urlParam = mc.URLParam`; on `*Denial` render in `policy.ErrorStyle`; on nil `Mux.ServeHTTP(w, r)` (r has no `RouteCtxKey`, so the mux builds its own).

- [ ] **Step 1: Write the failing test**

Create `internal/authz/routeauthz/dispatcher_test.go`:

```go
package routeauthz

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// jsonRenderer is the default test renderer.
func jsonRenderer(w http.ResponseWriter, status int, code, msg string) {
	w.WriteHeader(status)
	_, _ = io.WriteString(w, code+":"+msg)
}

// principalInjector fakes auth middleware by putting a fixed principal in ctx.
func principalInjector(p *auth.PrincipalContext) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if p != nil {
				r = r.WithContext(auth.WithPrincipal(r.Context(), p))
			}
			next.ServeHTTP(w, r)
		})
	}
}

func buildTestServer(t *testing.T, reg *Registry, authMW func(http.Handler) http.Handler, checker interface {
	Check(context.Context, chiCheckReq) (bool, error)
}) http.Handler {
	t.Helper()
	return nil // replaced below; see note
}

func newMux(seen *string, gotID *string) *chi.Mux {
	mux := chi.NewRouter()
	mux.Get("/api/v1/ping", func(w http.ResponseWriter, r *http.Request) {
		*seen = "ping"
		w.WriteHeader(200)
	})
	mux.Get("/api/v1/ws/{id}", func(w http.ResponseWriter, r *http.Request) {
		*gotID = chi.URLParam(r, "id")
		w.WriteHeader(200)
	})
	return mux
}

func dispatcher(mux *chi.Mux, reg *Registry, principal *auth.PrincipalContext, enforce bool) http.Handler {
	return New(Config{
		Mux:                 mux,
		Matcher:             mux,
		Registry:            reg,
		AuthMiddleware:      principalInjector(principal),
		Checker:             stubChecker{allow: true},
		EnforceUnregistered: enforce,
		Renderers:           map[string]ErrorRenderer{"": jsonRenderer},
	})
}

func do(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(method, path, nil))
	return rr
}

func TestDispatcher_UnregisteredRoute(t *testing.T) {
	var seen string
	mux := newMux(&seen, new(string))
	reg := NewRegistry() // no policy for /api/v1/ping

	// enforce mode → 403, handler never runs
	rr := do(dispatcher(mux, reg, userPrincipal(), true), "GET", "/api/v1/ping")
	assert.Equal(t, 403, rr.Code)
	assert.Empty(t, seen, "handler must not run when unregistered route denied")

	// log mode → allowed through
	seen = ""
	rr = do(dispatcher(mux, reg, userPrincipal(), false), "GET", "/api/v1/ping")
	assert.Equal(t, 200, rr.Code)
	assert.Equal(t, "ping", seen)
}

func TestDispatcher_PublicAndAuthenticated(t *testing.T) {
	var seen string
	mux := newMux(&seen, new(string))
	reg := NewRegistry()
	reg.Set("GET", "/api/v1/ping", Policy{Authz: Public})

	rr := do(dispatcher(mux, reg, nil, true), "GET", "/api/v1/ping")
	assert.Equal(t, 200, rr.Code)

	// Authenticated with no principal → 401, handler skipped
	seen = ""
	reg.Set("GET", "/api/v1/ping", Policy{Authz: Authenticated})
	rr = do(dispatcher(mux, reg, nil, true), "GET", "/api/v1/ping")
	assert.Equal(t, 401, rr.Code)
	assert.Empty(t, seen)
}

func TestDispatcher_PermissionUsesURLParam_And_CleanDispatchContext(t *testing.T) {
	var seen, gotID string
	mux := newMux(&seen, &gotID)
	reg := NewRegistry()
	reg.Set("GET", "/api/v1/ws/{id}", Policy{Authz: Permission, ResourceType: "workspace", Perm: "view", IDParam: "id"})

	rr := do(dispatcher(mux, reg, userPrincipal(), true), "GET", "/api/v1/ws/ws-42")
	require.Equal(t, 200, rr.Code)
	// The handler, dispatched through the mux's OWN routing context, still resolves the param.
	assert.Equal(t, "ws-42", gotID)
}

func TestDispatcher_OpenAIErrorStyle(t *testing.T) {
	mux := newMux(new(string), new(string))
	reg := NewRegistry()
	reg.Set("GET", "/api/v1/ping", Policy{Authz: Authenticated, ErrorStyle: "openai"})

	var openaiCalled bool
	h := New(Config{
		Mux: mux, Matcher: mux, Registry: reg,
		AuthMiddleware: principalInjector(nil), // no principal → 401
		Checker:        stubChecker{},
		Renderers: map[string]ErrorRenderer{
			"":       jsonRenderer,
			"openai": func(w http.ResponseWriter, status int, code, msg string) { openaiCalled = true; w.WriteHeader(status) },
		},
		EnforceUnregistered: true,
	})
	rr := do(h, "GET", "/api/v1/ping")
	assert.Equal(t, 401, rr.Code)
	assert.True(t, openaiCalled, "openai ErrorStyle must use the injected openai renderer")
}

func TestDispatcher_NotFoundPassesToMux(t *testing.T) {
	mux := newMux(new(string), new(string))
	reg := NewRegistry()
	rr := do(dispatcher(mux, reg, userPrincipal(), true), "GET", "/api/v1/does-not-exist")
	assert.Equal(t, 404, rr.Code, "unmatched path → chi 404, not a policy 403")
}
```

Note: delete the placeholder `buildTestServer`/`chiCheckReq` stub above if present — it is illustrative; the real tests use `dispatcher(...)`. (If it does not compile, remove that function entirely; it is not called.)

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/authz/routeauthz/ -run TestDispatcher -v`
Expected: FAIL — `New`/`Config` undefined.

- [ ] **Step 3: Write the implementation**

Create `internal/authz/routeauthz/dispatcher.go`:

```go
package routeauthz

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
)

// Matcher resolves a request to a route pattern without executing the handler.
// *chi.Mux satisfies it.
type Matcher interface {
	Match(rctx *chi.Context, method, path string) bool
}

// ErrorRenderer writes an authorization denial in a surface-specific shape.
type ErrorRenderer func(w http.ResponseWriter, status int, code, msg string)

// Config wires the dispatcher's collaborators.
type Config struct {
	Mux                 http.Handler                    // the routed handlers
	Matcher             Matcher                         // usually the same *chi.Mux
	Registry            *Registry                       // policy source of truth
	AuthMiddleware      func(http.Handler) http.Handler // authenticates before policy eval
	Checker             rebac.Checker                   // ReBAC checks
	EnforceUnregistered bool                            // true=deny unregistered routes, false=log+allow
	Renderers           map[string]ErrorRenderer        // by Policy.ErrorStyle; "" is the default
	Logger              *slog.Logger                    // nil → slog.Default()
}

type dispatcher struct {
	cfg Config
	log *slog.Logger
}

// New returns the pre-handler enforcement dispatcher (TM-027). It matches the
// route, looks up its policy, authenticates, evaluates, then delegates to the mux.
func New(cfg Config) http.Handler {
	log := cfg.Logger
	if log == nil {
		log = slog.Default()
	}
	if cfg.Renderers == nil {
		cfg.Renderers = map[string]ErrorRenderer{}
	}
	return &dispatcher{cfg: cfg, log: log}
}

func (d *dispatcher) render(w http.ResponseWriter, style string, den *Denial) {
	r := d.cfg.Renderers[style]
	if r == nil {
		r = d.cfg.Renderers[""]
	}
	if r == nil {
		http.Error(w, den.Msg, den.Status)
		return
	}
	r(w, den.Status, den.Code, den.Msg)
}

func (d *dispatcher) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// 1. Match into a PRIVATE context — never attached to the dispatched request.
	mc := chi.NewRouteContext()
	if !d.cfg.Matcher.Match(mc, r.Method, r.URL.Path) {
		d.cfg.Mux.ServeHTTP(w, r) // chi renders 404 / 405
		return
	}
	pattern := mc.RoutePattern()

	// 2. Policy lookup; unregistered routes obey the deny|log toggle only.
	policy, ok := d.cfg.Registry.Lookup(r.Method, pattern)
	if !ok {
		if d.cfg.EnforceUnregistered {
			d.log.Error("unregistered route denied", "method", r.Method, "pattern", pattern)
			d.render(w, "", &Denial{Status: 403, Code: "FORBIDDEN", Msg: "no authorization policy for route"})
			return
		}
		d.log.Warn("unregistered route allowed (authz log mode)", "method", r.Method, "pattern", pattern)
		d.cfg.Mux.ServeHTTP(w, r)
		return
	}

	// 3. Public routes skip auth + policy.
	if policy.Authz == Public {
		d.cfg.Mux.ServeHTTP(w, r)
		return
	}

	// 4. Authenticate, then evaluate the policy, then dispatch.
	cont := http.HandlerFunc(func(w2 http.ResponseWriter, r2 *http.Request) {
		principal := auth.PrincipalFromContext(r2.Context())
		if den := Evaluate(r2.Context(), policy, principal, mc.URLParam, d.cfg.Checker); den != nil {
			d.render(w2, policy.ErrorStyle, den)
			return
		}
		// Allow: r2 carries the principal but no chi RouteCtxKey, so the mux
		// builds its own routing context (no double-population).
		d.cfg.Mux.ServeHTTP(w2, r2)
	})
	d.cfg.AuthMiddleware(cont).ServeHTTP(w, r)
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `gofmt -w internal/authz/routeauthz/ && go test ./internal/authz/routeauthz/ -v`
Expected: PASS (all Task 1-3 tests). If `stubChecker`/`userPrincipal`/`patPrincipal`/`gkPrincipal` are reported redefined, they live in `evaluate_test.go` (same package) — reuse them; do not redefine in `dispatcher_test.go`.

- [ ] **Step 5: Build + vet + commit**

Run: `go build ./... && go vet ./internal/authz/...`

```bash
git add internal/authz/routeauthz/dispatcher.go internal/authz/routeauthz/dispatcher_test.go
git commit -m "feat(routeauthz): pre-handler enforcement dispatcher (TM-027)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>"
```

---

## Self-Review (completed by plan author)

- **Spec coverage (Component C):** Policy model with the Authz axis + Scopes + AllowGatewayKey + ErrorStyle + StepUp field (Task 1); pre-handler enforcement with match→auth→evaluate→dispatch, two-context safety, unregistered deny|log toggle, registered-policy always-fail-closed, injected error renderers for the OpenAI shape (Tasks 2-3). Registry `Routes()` is provided for the Phase 2b manifest test. **Deferred to Phase 2b (noted):** `buildRouter` extraction, wiring the topology into `main.go` (infra→dispatcher→mux), migrating admin routes to `PlatformAdmin` policies + removing `AdminOnly`/inline checks, the manifest test, and the `Authenticated` allowlist registry. **Deferred to Phase 3:** step-up (`StepUp` is only a recorded field here).
- **Placeholder scan:** none. The one illustrative stub (`buildTestServer`) in the Task 3 test is explicitly flagged for deletion with instructions; the real tests use `dispatcher(...)`.
- **Type consistency:** `Policy`, `Denial`, `Registry`, `Evaluate(ctx, Policy, *auth.PrincipalContext, func(string)string, rebac.Checker) *Denial`, and `New(Config) http.Handler` are used identically across tasks; `stubChecker`/principal helpers are defined once in `evaluate_test.go` and reused in `dispatcher_test.go` (same package).
- **Import-cycle check:** `routeauthz` imports `internal/auth`, `internal/authz`, `internal/rebac`, `go-chi/v5` only. It does NOT import `internal/openaicompat` or `pkg/aigateway` — the OpenAI renderer is injected by `main` in Phase 2b. `internal/authz` already imports `internal/auth` + `internal/rebac`; `routeauthz` is a new leaf subpackage, so no cycle.
