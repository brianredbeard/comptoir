package main

import (
	"net/http"

	"github.com/redhat/chatplatform/internal/authz/routeauthz"
)

// RoutePolicyEntry declares one route's authorization policy. Justify is required
// (non-empty) for Authenticated and HandlerEnforced entries — a one-line reason
// the route is safe with only-a-principal / handler-enforced authorization. This
// slice is the SINGLE source of truth: both the dispatcher's registry and the
// manifest test's expectation are built from it (TM-027, Component D).
type RoutePolicyEntry struct {
	Method  string
	Pattern string
	Policy  routeauthz.Policy
	Justify string
}

// infraPublicPatterns are method-agnostic public infrastructure catch-alls
// registered via r.Handle (all HTTP methods): the SPA fallback, static uploads,
// and the Prometheus endpoint. They are Public at the dispatcher — /metrics
// carries its own TM-010 token/network gate inside its handler, and the SPA/
// uploads serve static assets. Treating them by pattern avoids a per-method
// (GET/POST/HEAD/PATCH/CONNECT/TRACE/…) entry explosion in routePolicies.
var infraPublicPatterns = map[string]bool{
	"/*":                true,
	"/public/uploads/*": true,
	"/metrics":          true,
}

// infraMethods is the HTTP method set chi registers for an r.Handle catch-all.
var infraMethods = []string{
	http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
	http.MethodPatch, http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace,
}

// routePolicies declares the authorization policy for every NON-infra route
// buildRouter mounts. Populated in Task 2, driven to completeness by the
// manifest test. Infra catch-alls (infraPublicPatterns) are added as Public by
// buildRegistry and skipped by the manifest.
var routePolicies = []RoutePolicyEntry{}

// buildRegistry builds a routeauthz.Registry from routePolicies plus the Public
// infra catch-alls (expanded across methods).
func buildRegistry() *routeauthz.Registry {
	reg := routeauthz.NewRegistry()
	for _, e := range routePolicies {
		reg.Set(e.Method, e.Pattern, e.Policy)
	}
	for pattern := range infraPublicPatterns {
		for _, m := range infraMethods {
			reg.Set(m, pattern, routeauthz.Policy{Authz: routeauthz.Public})
		}
	}
	return reg
}
