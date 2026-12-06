// Package routeauthz declares per-route authorization policy and a pre-handler
// dispatcher that enforces it before the matched handler runs (TM-027).
package routeauthz

import (
	"sort"
	"strings"
)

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
	Detail map[string]string // optional structured fields (e.g. step_up_url)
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
	if ok {
		return p, true
	}
	// chi's Context.RoutePattern() trims a trailing slash, while r.Route(...)
	// patterns retain it. Accept either spelling so a correctly declared policy
	// is not silently treated as unregistered at runtime.
	if pattern != "/" {
		alt := strings.TrimSuffix(pattern, "/")
		if alt == pattern {
			alt = pattern + "/"
		}
		if p, ok = r.m[RouteKey{Method: method, Pattern: alt}]; ok {
			return p, true
		}
	}
	return Policy{}, false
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
