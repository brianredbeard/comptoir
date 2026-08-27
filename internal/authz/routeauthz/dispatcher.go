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
