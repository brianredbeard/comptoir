package routeauthz

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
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

func newDispatcher(mux *chi.Mux, reg *Registry, principal *auth.PrincipalContext, enforce bool) http.Handler {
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
	rr := do(newDispatcher(mux, reg, userPrincipal(), true), "GET", "/api/v1/ping")
	assert.Equal(t, 403, rr.Code)
	assert.Empty(t, seen, "handler must not run when unregistered route denied")

	// log mode → allowed through
	seen = ""
	rr = do(newDispatcher(mux, reg, userPrincipal(), false), "GET", "/api/v1/ping")
	assert.Equal(t, 200, rr.Code)
	assert.Equal(t, "ping", seen)
}

func TestDispatcher_PublicAndAuthenticated(t *testing.T) {
	var seen string
	mux := newMux(&seen, new(string))
	reg := NewRegistry()
	reg.Set("GET", "/api/v1/ping", Policy{Authz: Public})

	rr := do(newDispatcher(mux, reg, nil, true), "GET", "/api/v1/ping")
	assert.Equal(t, 200, rr.Code)

	// Authenticated with no principal → 401, handler skipped
	seen = ""
	reg.Set("GET", "/api/v1/ping", Policy{Authz: Authenticated})
	rr = do(newDispatcher(mux, reg, nil, true), "GET", "/api/v1/ping")
	assert.Equal(t, 401, rr.Code)
	assert.Empty(t, seen)
}

func TestDispatcher_PermissionUsesURLParam_And_CleanDispatchContext(t *testing.T) {
	var seen, gotID string
	mux := newMux(&seen, &gotID)
	reg := NewRegistry()
	reg.Set("GET", "/api/v1/ws/{id}", Policy{Authz: Permission, ResourceType: "workspace", Perm: "view", IDParam: "id"})

	rr := do(newDispatcher(mux, reg, userPrincipal(), true), "GET", "/api/v1/ws/ws-42")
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
	rr := do(newDispatcher(mux, reg, userPrincipal(), true), "GET", "/api/v1/does-not-exist")
	assert.Equal(t, 404, rr.Code, "unmatched path → chi 404, not a policy 403")
}

func TestDispatcher_RegisteredDenialIgnoresLogMode(t *testing.T) {
	var seen string
	mux := newMux(&seen, new(string))
	reg := NewRegistry()
	reg.Set("GET", "/api/v1/ping", Policy{Authz: Authenticated})

	// log mode with nil principal: registered Authenticated policy still fails closed (401)
	rr := do(newDispatcher(mux, reg, nil, false), "GET", "/api/v1/ping")
	assert.Equal(t, 401, rr.Code, "registered denial must fail closed even in log mode")
	assert.Empty(t, seen, "handler must not run for registered denial")
}

// writingAuthMW simulates production auth middleware: on failure it writes the
// response itself and returns WITHOUT calling next.
func writingAuthMW(status int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "no credentials", status)
		})
	}
}

// TM-027 (spec round-5 #1): an authentication failure that the auth middleware
// writes itself (never reaching the dispatcher's continuation) must still be
// re-shaped for the route's ErrorStyle via the injected AuthErrorWrapper.
func TestDispatcher_AuthFailureWrappedByErrorStyle(t *testing.T) {
	mux := newMux(new(string), new(string))
	reg := NewRegistry()
	reg.Set("GET", "/api/v1/ping", Policy{Authz: Authenticated, ErrorStyle: "openai"})

	var wrapped bool
	openaiWrap := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			wrapped = true
			w.Header().Set("X-OpenAI-Wrapped", "1")
			next.ServeHTTP(w, r)
		})
	}
	h := New(Config{
		Mux: mux, Matcher: mux, Registry: reg,
		AuthMiddleware:      writingAuthMW(401), // writes 401 and returns; never calls next
		Checker:             stubChecker{},
		Renderers:           map[string]ErrorRenderer{"": jsonRenderer},
		AuthErrorWrappers:   map[string]func(http.Handler) http.Handler{"openai": openaiWrap},
		EnforceUnregistered: true,
	})
	rr := do(h, "GET", "/api/v1/ping")
	assert.Equal(t, 401, rr.Code)
	assert.True(t, wrapped, "openai auth-error wrapper must wrap auth failures the middleware writes itself")
	assert.Equal(t, "1", rr.Header().Get("X-OpenAI-Wrapped"))
}

func TestDispatcher_AuthErrorWrapperOnlyForMatchingStyle(t *testing.T) {
	mux := newMux(new(string), new(string))
	reg := NewRegistry()
	reg.Set("GET", "/api/v1/ping", Policy{Authz: Authenticated}) // default ErrorStyle ""

	var wrapped bool
	openaiWrap := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { wrapped = true; next.ServeHTTP(w, r) })
	}
	h := New(Config{
		Mux: mux, Matcher: mux, Registry: reg,
		AuthMiddleware:      writingAuthMW(401),
		Checker:             stubChecker{},
		Renderers:           map[string]ErrorRenderer{"": jsonRenderer},
		AuthErrorWrappers:   map[string]func(http.Handler) http.Handler{"openai": openaiWrap},
		EnforceUnregistered: true,
	})
	rr := do(h, "GET", "/api/v1/ping")
	assert.Equal(t, 401, rr.Code)
	assert.False(t, wrapped, "openai wrapper must not apply to non-openai routes")
}

// Spec: policy lookup depends on chi.Mux.Match output, so nested mounts,
// wildcards, HEAD, and method-not-allowed are security-boundary cases.
func TestDispatcher_RoutingEdgeCases(t *testing.T) {
	t.Run("nested mount resolves pattern and url param", func(t *testing.T) {
		var gotID string
		mux := chi.NewRouter()
		mux.Route("/api/v1/ws", func(r chi.Router) {
			r.Get("/{id}/members", func(w http.ResponseWriter, r *http.Request) {
				gotID = chi.URLParam(r, "id")
				w.WriteHeader(200)
			})
		})
		reg := NewRegistry()
		reg.Set("GET", "/api/v1/ws/{id}/members", Policy{Authz: Permission, ResourceType: "workspace", Perm: "view", IDParam: "id"})

		rr := do(newDispatcher(mux, reg, userPrincipal(), true), "GET", "/api/v1/ws/ws-7/members")
		require.Equal(t, 200, rr.Code)
		assert.Equal(t, "ws-7", gotID, "nested-mount pattern + param must resolve through the mux's own context")
	})

	t.Run("wildcard route enforced", func(t *testing.T) {
		var seen bool
		mux := chi.NewRouter()
		mux.Get("/files/*", func(w http.ResponseWriter, r *http.Request) { seen = true; w.WriteHeader(200) })
		reg := NewRegistry()
		reg.Set("GET", "/files/*", Policy{Authz: Authenticated})

		rr := do(newDispatcher(mux, reg, userPrincipal(), true), "GET", "/files/a/b/c")
		assert.Equal(t, 200, rr.Code)
		assert.True(t, seen)

		seen = false
		rr = do(newDispatcher(mux, reg, nil, true), "GET", "/files/a/b/c")
		assert.Equal(t, 401, rr.Code, "wildcard route must still enforce its policy")
		assert.False(t, seen)
	})

	t.Run("method not allowed skips policy and handler", func(t *testing.T) {
		var seen bool
		mux := chi.NewRouter()
		mux.Get("/x", func(w http.ResponseWriter, r *http.Request) { seen = true; w.WriteHeader(200) })
		reg := NewRegistry() // empty: a POST reaching policy eval would 403; the 405 path must skip it

		rr := do(newDispatcher(mux, reg, userPrincipal(), true), "POST", "/x")
		assert.Equal(t, 404, rr.Code, "unmatched method must fail closed without reaching the mux")
		assert.False(t, seen, "handler must not run")
	})

	t.Run("HEAD with its own policy", func(t *testing.T) {
		var seen bool
		mux := chi.NewRouter()
		mux.Method("HEAD", "/y", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen = true; w.WriteHeader(200) }))
		reg := NewRegistry()
		reg.Set("HEAD", "/y", Policy{Authz: Authenticated})

		rr := do(newDispatcher(mux, reg, userPrincipal(), true), "HEAD", "/y")
		assert.Equal(t, 200, rr.Code)
		assert.True(t, seen)

		seen = false
		rr = do(newDispatcher(mux, reg, nil, true), "HEAD", "/y")
		assert.Equal(t, 401, rr.Code, "HEAD route must enforce its policy")
		assert.False(t, seen)
	})
}

// A path whose decoded form misses a protected pattern must not fall through to
// the public SPA catch-all while chi routes it to a protected handler.
func TestDispatcher_EncodedPathDoesNotBypassPolicy(t *testing.T) {
	seen := false
	mux := chi.NewRouter()
	mux.Get("/api/v1/admin/system/{key}", func(http.ResponseWriter, *http.Request) { seen = true })
	mux.Handle("/*", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))

	reg := NewRegistry()
	reg.Set("GET", "/api/v1/admin/system/{key}", Policy{Authz: PlatformAdmin})
	reg.Set("GET", "/*", Policy{Authz: Public})

	rr := do(newDispatcher(mux, reg, nil, true), "GET", "/api/v1/admin/system/foo%2fbar")
	assert.NotEqual(t, 200, rr.Code, "encoded path must not reach a protected handler unauthenticated")
	assert.False(t, seen)
}

func TestRegistry_LookupTrailingSlash(t *testing.T) {
	reg := NewRegistry()
	reg.Set("GET", "/api/v1/workspaces/{wsId}/blueprints/", Policy{Authz: Permission})
	if _, ok := reg.Lookup("GET", "/api/v1/workspaces/{wsId}/blueprints"); !ok {
		t.Fatal("runtime RoutePattern trims the slash; lookup must accept the trimmed form")
	}
}
