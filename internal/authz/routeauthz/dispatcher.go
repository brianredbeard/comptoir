package routeauthz

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"time"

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
	// AuthErrorWrappers wraps the AuthMiddleware invocation per Policy.ErrorStyle so
	// that authentication failures the middleware writes itself (missing/invalid
	// credentials — it writes and returns without calling next) are re-shaped to the
	// route's error surface. Required for /openai/v1, whose ErrorStyle="openai" must
	// keep the OpenAI error shape even for auth failures (TM-027 / spec round-5 #1).
	AuthErrorWrappers map[string]func(http.Handler) http.Handler
	Logger            *slog.Logger  // nil → slog.Default()
	StepUpMaxAge      time.Duration // max age for step-up session auth
	StepUpMinACR      string        // required ACR for step-up ("" disables the check)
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
	if len(den.Detail) > 0 && style == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(den.Status)
		payload := map[string]any{"error": map[string]any{"code": den.Code, "message": den.Msg}}
		for k, v := range den.Detail {
			payload["error"].(map[string]any)[k] = v
		}
		_ = json.NewEncoder(w).Encode(payload)
		return
	}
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
	// chi routes on URL.RawPath when it is set, so the authorization matcher MUST
	// use the same path. Matching on the decoded Path here lets an encoded path
	// resolve to the Public SPA catch-all while the mux dispatches a protected
	// handler. Fail closed when no policy-bearing route matches instead of
	// handing the request to the mux unauthenticated.
	routingPath := r.URL.Path
	if r.URL.RawPath != "" {
		routingPath = r.URL.RawPath
	}
	mc := chi.NewRouteContext()
	if !d.cfg.Matcher.Match(mc, r.Method, routingPath) {
		http.NotFound(w, r)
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
		if policy.StepUp {
			// Build a same-origin step-up URL that returns to the attempted path.
			// Note: Step-up routes are non-GET mutations, so this default return_to is a placeholder;
			// the SPA client should supply its own return_to if a different post-auth redirect is desired.
			su := "/api/v1/auth/step-up?return_to=" + url.QueryEscape(r2.URL.Path)
			if den := RequireStepUp(r2.Context(), principal, d.cfg.StepUpMaxAge, d.cfg.StepUpMinACR, su); den != nil {
				d.render(w2, policy.ErrorStyle, den)
				return
			}
		}
		// Allow: r2 carries the principal but no chi RouteCtxKey, so the mux
		// builds its own routing context (no double-population).
		d.cfg.Mux.ServeHTTP(w2, r2)
	})
	// Authentication runs around the continuation. For an ErrorStyle with a
	// registered auth-error wrapper (e.g. "openai"), wrap the whole auth+eval
	// chain so failures the auth middleware writes itself are re-shaped to the
	// route's surface — the dispatcher's own render() only covers post-auth
	// (authorization) denials.
	authHandler := d.cfg.AuthMiddleware(cont)
	if wrap := d.cfg.AuthErrorWrappers[policy.ErrorStyle]; wrap != nil {
		authHandler = wrap(authHandler)
	}
	authHandler.ServeHTTP(w, r)
}
