package main

import (
	"net/http"

	"github.com/redhat/chatplatform/internal/authz/routeauthz"
)

// RoutePolicyEntry declares one route's authorization policy.
//
// For Authenticated and HandlerEnforced entries both Justify (a one-line reason
// the route is safe with only-a-principal / handler-enforced authorization) AND
// Test (the name of an isolation/security test proving the handler enforces the
// claimed boundary) are REQUIRED — otherwise HandlerEnforced is an unverified
// escape hatch. This slice is the SINGLE source of truth: both the dispatcher's
// registry and the manifest test's expectation are built from it (TM-027, D).
type RoutePolicyEntry struct {
	Method  string
	Pattern string
	Policy  routeauthz.Policy
	Justify string
	Test    string // required for Authenticated/HandlerEnforced: the enforcement test
}

// infraRoutes are the catch-all routes registered via r.Handle (chi registers
// them for ALL HTTP methods). Each is classified individually — the SPA and
// static uploads are Public, but /metrics is HandlerEnforced (it gates itself via
// observabilityAllowed in non-dev). buildRegistry expands each across methods so
// the dispatcher resolves any method; the manifest validates these entries too.
var infraRoutes = []RoutePolicyEntry{
	{Method: "*", Pattern: "/*", Policy: routeauthz.Policy{Authz: routeauthz.Public},
		Justify: "SPA static-asset fallback; serves no principal data"},
	{Method: "*", Pattern: "/metrics", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced},
		Justify: "TM-010: handler gates via observabilityAllowed (metrics-token or loopback/RFC1918) in non-dev",
		Test:    "TestObservabilityAllowed"},
}

// infraMethods is the HTTP method set chi registers for an r.Handle catch-all.
var infraMethods = []string{
	http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
	http.MethodPatch, http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace,
}

// isInfraPattern reports whether a mounted pattern is a method-agnostic infra
// catch-all covered by infraRoutes (so the manifest checks it there, not in
// routePolicies).
func isInfraPattern(pattern string) bool {
	for _, e := range infraRoutes {
		if e.Pattern == pattern {
			return true
		}
	}
	return false
}

// routePolicies declares the authorization policy for every NON-infra route
// buildRouter mounts. It is driven to completeness by TestRoutePolicies_Manifest:
// a mounted route with no entry here (or an entry with no mounted route) fails
// CI. Infra catch-alls (infraRoutes) are expanded across methods by buildRegistry
// and validated separately by the manifest.
//
// Axis rules (spec Component C):
//   - Public          — no principal.
//   - Authenticated   — principal only; no per-resource decision (global reads,
//     own-principal self-scoped routes, resource CREATE).
//   - Permission      — the dispatcher runs checker.Check(ResourceType, URLParam(IDParam), Perm);
//     used whenever a single URL param directly names the ReBAC resource.
//   - HandlerEnforced — the handler enforces a boundary the dispatcher cannot
//     (derived/looked-up resource, owner-SQL, permission-filtered
//     list); REQUIRES a named isolation test (see the Test field).
//   - PlatformAdmin   — platform:system#administer (spec route table); StepUp marks
//     sensitive mutations (Phase 3 enforces).
//
// Scopes preserve the credential-constraint layer each route already applied via
// auth.RequireScope (chat:read/chat:write) so PAT/gateway-key confinement is
// unchanged after the dispatcher cutover.
var routePolicies = []RoutePolicyEntry{
	// ---- Public (no authentication) ----
	{Method: "GET", Pattern: "/healthz", Policy: routeauthz.Policy{Authz: routeauthz.Public},
		Justify: "liveness probe; returns a static status with no principal data"},
	// /readyz is Public so orchestrators can probe readiness unauthenticated; the
	// handler returns only an aggregate ready/not-ready to such callers and gates
	// the detailed mode/providers/dependency report behind observabilityAllowed.
	{Method: "GET", Pattern: "/readyz", Policy: routeauthz.Policy{Authz: routeauthz.Public},
		Justify: "aggregate readiness is public; detailed report gated in-handler via observabilityAllowed (TM-010)",
		Test:    "TestObservabilityAllowed"},
	{Method: "GET", Pattern: "/api/v1/openapi.json", Policy: routeauthz.Policy{Authz: routeauthz.Public}},
	{Method: "GET", Pattern: "/api/v1/capabilities", Policy: routeauthz.Policy{Authz: routeauthz.Public}},
	{Method: "GET", Pattern: "/api/v1/auth/login", Policy: routeauthz.Policy{Authz: routeauthz.Public}},
	{Method: "GET", Pattern: "/api/v1/auth/callback", Policy: routeauthz.Policy{Authz: routeauthz.Public}},
	{Method: "GET", Pattern: "/api/v1/auth/logout", Policy: routeauthz.Policy{Authz: routeauthz.Public}},
	{Method: "POST", Pattern: "/api/v1/auth/logout", Policy: routeauthz.Policy{Authz: routeauthz.Public}},
	{Method: "GET", Pattern: "/public/conversations/{token}", Policy: routeauthz.Policy{Authz: routeauthz.Public}},
	{Method: "GET", Pattern: "/.well-known/agent-card.json", Policy: routeauthz.Policy{Authz: routeauthz.Public}},

	// ---- Authenticated (principal only; no per-resource decision) ----
	{Method: "GET", Pattern: "/api/v1/auth/me", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated},
		Justify: "returns only the caller's own session identity"},
	{Method: "GET", Pattern: "/api/v1/auth/step-up", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated},
		Justify: "step-up initiation: session principal starts an OIDC re-auth; own-session only"},
	{Method: "GET", Pattern: "/api/v1/auth/tokens", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated, Scopes: []string{"tokens:read"}},
		Justify: "lists only the caller's own PATs (store keyed by user.ID)"},
	{Method: "POST", Pattern: "/api/v1/auth/tokens", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated, Scopes: []string{"tokens:write"}},
		Justify: "mints a PAT owned by the caller; no pre-existing resource"},
	{Method: "PATCH", Pattern: "/api/v1/users/me", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated, Scopes: []string{"profile:write"}},
		Justify: "updates only the caller's own profile"},
	{Method: "GET", Pattern: "/api/v1/saved-queries", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated, Scopes: []string{"chat:read"}},
		Justify: "lists only the caller's own saved queries (store keyed by user.ID)"},
	{Method: "POST", Pattern: "/api/v1/saved-queries", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated, Scopes: []string{"chat:write"}},
		Justify: "creates a saved query owned by the caller; no pre-existing resource"},
	{Method: "GET", Pattern: "/api/v1/models", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated, Scopes: []string{"chat:read"}},
		Justify: "global enabled-model catalog; identical for every principal"},
	{Method: "POST", Pattern: "/api/v1/conversations", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated, Scopes: []string{"chat:write"}},
		Justify: "creates a conversation owned by the caller; no pre-existing resource"},
	{Method: "POST", Pattern: "/api/v1/workspaces", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated, Scopes: []string{"workspace:write"}},
		Justify: "creates a workspace owned by the caller; no pre-existing resource"},
	{Method: "GET", Pattern: "/api/v1/shared/{token}", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated, Scopes: []string{"chat:read"}},
		Justify: "authenticated share view: serves links whose visibility is 'authenticated' (any logged-in user) or 'public'; MUST require a principal (public-only links use /public/conversations/{token})"},
	{Method: "GET", Pattern: "/api/v1/directory/blueprints/", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated, Scopes: []string{"agents:read"}},
		Justify: "published-blueprint directory; excludes private blueprints, identical for every principal"},
	{Method: "GET", Pattern: "/api/v1/directory/blueprints/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated, Scopes: []string{"agents:read"}},
		Justify: "single published-directory entry; private blueprints excluded by the store"},

	// ---- OpenAI-compatible (gateway-key allowed; OpenAI error shape; per-route scope) ----
	{Method: "GET", Pattern: "/api/v1/openai/v1/models", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated, AllowGatewayKey: true, ErrorStyle: "openai", Scopes: []string{"chat:read"}},
		Justify: "model listing; read scope; gateway keys confined here via AllowGatewayKey"},
	{Method: "GET", Pattern: "/api/v1/openai/v1/models/*", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated, AllowGatewayKey: true, ErrorStyle: "openai", Scopes: []string{"chat:read"}},
		Justify: "model retrieve; read scope; gateway keys confined here via AllowGatewayKey"},
	{Method: "POST", Pattern: "/api/v1/openai/v1/chat/completions", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated, AllowGatewayKey: true, ErrorStyle: "openai", Scopes: []string{"chat:write"}},
		Justify: "completions mutation; write scope; gateway keys confined here via AllowGatewayKey"},
	{Method: "POST", Pattern: "/api/v1/openai/v1/responses", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated, AllowGatewayKey: true, ErrorStyle: "openai", Scopes: []string{"chat:write"}},
		Justify: "responses mutation; write scope; gateway keys confined here via AllowGatewayKey"},

	// ---- Permission: conversation (dispatcher checks conversation perm via {id}) ----
	{Method: "GET", Pattern: "/api/v1/conversations/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "view", IDParam: "id", Scopes: []string{"chat:read"}}},
	{Method: "DELETE", Pattern: "/api/v1/conversations/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "manage", IDParam: "id", Scopes: []string{"chat:write"}}},
	{Method: "PATCH", Pattern: "/api/v1/conversations/{id}/title", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "edit", IDParam: "id", Scopes: []string{"chat:write"}}},
	{Method: "PATCH", Pattern: "/api/v1/conversations/{id}/model", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "edit", IDParam: "id", Scopes: []string{"chat:write"}}},
	{Method: "PUT", Pattern: "/api/v1/conversations/{id}/workspace", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "manage", IDParam: "id", Scopes: []string{"chat:write"}}},
	{Method: "POST", Pattern: "/api/v1/conversations/{id}/fork", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "view", IDParam: "id", Scopes: []string{"chat:write"}}},
	{Method: "GET", Pattern: "/api/v1/conversations/{id}/export", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "view", IDParam: "id", Scopes: []string{"chat:read"}}},
	{Method: "GET", Pattern: "/api/v1/conversations/{id}/messages", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "view", IDParam: "id", Scopes: []string{"chat:read"}}},
	{Method: "POST", Pattern: "/api/v1/conversations/{id}/messages", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "edit", IDParam: "id", Scopes: []string{"chat:write"}}},
	{Method: "POST", Pattern: "/api/v1/conversations/{id}/messages/insert", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "edit", IDParam: "id", Scopes: []string{"chat:write"}}},
	{Method: "POST", Pattern: "/api/v1/conversations/{id}/messages/regenerate", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "edit", IDParam: "id", Scopes: []string{"chat:write"}}},
	{Method: "DELETE", Pattern: "/api/v1/conversations/{id}/messages/{messageId}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "edit", IDParam: "id", Scopes: []string{"chat:write"}}},
	{Method: "POST", Pattern: "/api/v1/conversations/{id}/attachments", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "edit", IDParam: "id", Scopes: []string{"chat:write"}}},
	{Method: "DELETE", Pattern: "/api/v1/conversations/{id}/attachments/{attachmentId}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "edit", IDParam: "id", Scopes: []string{"chat:write"}}},
	{Method: "PATCH", Pattern: "/api/v1/conversations/{id}/attachments/{attachmentId}/mode", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "edit", IDParam: "id", Scopes: []string{"chat:write"}}},
	{Method: "GET", Pattern: "/api/v1/conversations/{id}/attachments/{attachmentId}/download", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "view", IDParam: "id", Scopes: []string{"chat:read"}}},
	{Method: "GET", Pattern: "/api/v1/conversations/{id}/usage", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "view", IDParam: "id", Scopes: []string{"chat:read"}}},
	{Method: "POST", Pattern: "/api/v1/conversations/{id}/share", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "edit", IDParam: "id", Scopes: []string{"chat:write"}}},
	{Method: "GET", Pattern: "/api/v1/conversations/{id}/shares", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "conversation", Perm: "view", IDParam: "id", Scopes: []string{"chat:read"}}},

	// ---- Permission: workspace (dispatcher checks workspace perm via {id}) ----
	{Method: "GET", Pattern: "/api/v1/workspaces/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "view", IDParam: "id", Scopes: []string{"workspace:read"}}},
	{Method: "PUT", Pattern: "/api/v1/workspaces/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "id", Scopes: []string{"workspace:write"}}},
	{Method: "DELETE", Pattern: "/api/v1/workspaces/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "id", Scopes: []string{"workspace:write"}}},
	{Method: "GET", Pattern: "/api/v1/workspaces/{id}/members", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "view", IDParam: "id", Scopes: []string{"workspace:read"}}},
	{Method: "POST", Pattern: "/api/v1/workspaces/{id}/members", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "id", Scopes: []string{"workspace:write"}}},
	{Method: "DELETE", Pattern: "/api/v1/workspaces/{id}/members/{userId}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "id", Scopes: []string{"workspace:write"}}},

	// ---- Permission: workspace sub-collections (IDParam = wsId) ----
	{Method: "GET", Pattern: "/api/v1/workspaces/{wsId}/blueprints/", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "view", IDParam: "wsId", Scopes: []string{"agents:read"}}},
	{Method: "POST", Pattern: "/api/v1/workspaces/{wsId}/blueprints/", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "GET", Pattern: "/api/v1/workspaces/{wsId}/blueprints/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "view", IDParam: "wsId", Scopes: []string{"agents:read"}}},
	{Method: "PUT", Pattern: "/api/v1/workspaces/{wsId}/blueprints/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "DELETE", Pattern: "/api/v1/workspaces/{wsId}/blueprints/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "GET", Pattern: "/api/v1/workspaces/{wsId}/blueprints/{id}/versions", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "view", IDParam: "wsId", Scopes: []string{"agents:read"}}},
	{Method: "POST", Pattern: "/api/v1/workspaces/{wsId}/blueprints/{id}/versions", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "GET", Pattern: "/api/v1/workspaces/{wsId}/installs/", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "view", IDParam: "wsId", Scopes: []string{"agents:read"}}},
	{Method: "POST", Pattern: "/api/v1/workspaces/{wsId}/installs/", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "GET", Pattern: "/api/v1/workspaces/{wsId}/installs/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "view", IDParam: "wsId", Scopes: []string{"agents:read"}}},
	{Method: "PUT", Pattern: "/api/v1/workspaces/{wsId}/installs/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "PUT", Pattern: "/api/v1/workspaces/{wsId}/installs/{id}/version", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "DELETE", Pattern: "/api/v1/workspaces/{wsId}/installs/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "GET", Pattern: "/api/v1/workspaces/{wsId}/interfaces/", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "view", IDParam: "wsId", Scopes: []string{"agents:read"}}},
	{Method: "POST", Pattern: "/api/v1/workspaces/{wsId}/interfaces/", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "GET", Pattern: "/api/v1/workspaces/{wsId}/interfaces/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "view", IDParam: "wsId", Scopes: []string{"agents:read"}}},
	{Method: "PUT", Pattern: "/api/v1/workspaces/{wsId}/interfaces/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "DELETE", Pattern: "/api/v1/workspaces/{wsId}/interfaces/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "GET", Pattern: "/api/v1/workspaces/{wsId}/runs/", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "view", IDParam: "wsId", Scopes: []string{"agents:read"}}},
	{Method: "POST", Pattern: "/api/v1/workspaces/{wsId}/runs/", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "run_agents", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "GET", Pattern: "/api/v1/workspaces/{wsId}/runs/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "view", IDParam: "wsId", Scopes: []string{"agents:read"}}},
	{Method: "POST", Pattern: "/api/v1/workspaces/{wsId}/runs/{id}/start", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "POST", Pattern: "/api/v1/workspaces/{wsId}/runs/{id}/complete", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "POST", Pattern: "/api/v1/workspaces/{wsId}/runs/{id}/fail", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "POST", Pattern: "/api/v1/workspaces/{wsId}/runs/{id}/cancel", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "GET", Pattern: "/api/v1/workspaces/{wsId}/schedules/", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "view", IDParam: "wsId", Scopes: []string{"agents:read"}}},
	{Method: "POST", Pattern: "/api/v1/workspaces/{wsId}/schedules/", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "GET", Pattern: "/api/v1/workspaces/{wsId}/schedules/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "view", IDParam: "wsId", Scopes: []string{"agents:read"}}},
	{Method: "PUT", Pattern: "/api/v1/workspaces/{wsId}/schedules/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "DELETE", Pattern: "/api/v1/workspaces/{wsId}/schedules/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "POST", Pattern: "/api/v1/workspaces/{wsId}/schedules/{id}/enable", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},
	{Method: "POST", Pattern: "/api/v1/workspaces/{wsId}/schedules/{id}/disable", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "workspace", Perm: "manage", IDParam: "wsId", Scopes: []string{"agents:write"}}},

	// ---- Permission: mcp_server (dispatcher checks mcp_server perm via {id}) ----
	{Method: "GET", Pattern: "/api/v1/mcp/servers/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "mcp_server", Perm: "view", IDParam: "id", Scopes: []string{"workspace:read"}}},
	{Method: "DELETE", Pattern: "/api/v1/mcp/servers/{id}", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "mcp_server", Perm: "manage", IDParam: "id", Scopes: []string{"workspace:write"}}},
	{Method: "GET", Pattern: "/api/v1/mcp/servers/{id}/tools", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "mcp_server", Perm: "view", IDParam: "id", Scopes: []string{"workspace:read"}}},
	{Method: "POST", Pattern: "/api/v1/mcp/servers/{id}/invoke", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "mcp_server", Perm: "invoke", IDParam: "id", Scopes: []string{"chat:write"}}},
	{Method: "POST", Pattern: "/api/v1/mcp/servers/{id}/test", Policy: routeauthz.Policy{Authz: routeauthz.Permission, ResourceType: "mcp_server", Perm: "manage", IDParam: "id", Scopes: []string{"workspace:write"}}},

	// ---- HandlerEnforced (handler enforces a boundary the dispatcher cannot; each has a proving test) ----
	{Method: "GET", Pattern: "/api/v1/conversations", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:read"}},
		Justify: "ReBAC LookupResources-filtered list of the caller's conversations", Test: "TestHandleList_Full"},
	// Vote/flag + attachment listing kept HandlerEnforced (not Permission) so the
	// TM-024 conversation-access gate is enforced by the handler as a deliberate,
	// separately-tested change rather than silently via the dispatcher.
	{Method: "GET", Pattern: "/api/v1/conversations/{id}/attachments", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:read"}},
		Justify: "TM-024: handler checks conversation view before listing attachments", Test: "TestAttachmentHandler_List_ForbiddenWithoutView"},
	{Method: "POST", Pattern: "/api/v1/conversations/{id}/messages/{messageId}/flag", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:write"}},
		Justify: "TM-024: handler checks conversation view before flagging a message", Test: "TestHandler_FlagMessage_ForbiddenWithoutConversationView"},
	{Method: "POST", Pattern: "/api/v1/conversations/{id}/messages/{messageId}/vote", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:write"}},
		Justify: "TM-024: handler checks conversation view before casting a vote", Test: "TestHandler_CastVote_ForbiddenWithoutConversationView"},
	{Method: "GET", Pattern: "/api/v1/conversations/{id}/messages/{messageId}/vote", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:read"}},
		Justify: "TM-024: handler checks conversation view before returning a vote", Test: "TestHandler_GetVote_ForbiddenWithoutConversationView"},
	{Method: "DELETE", Pattern: "/api/v1/conversations/{id}/messages/{messageId}/vote", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:write"}},
		Justify: "TM-024: handler checks conversation view before removing a vote", Test: "TestHandler_RemoveVote_ForbiddenWithoutConversationView"},
	{Method: "GET", Pattern: "/api/v1/workspaces", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"workspace:read"}},
		Justify: "ReBAC LookupResources-filtered list of the caller's workspaces", Test: "TestHandleList"},
	{Method: "POST", Pattern: "/api/v1/documents", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"documents:write"}},
		Justify: "workspace use_documents check keyed on workspace_id from the multipart form", Test: "TestUploadDocument_ForbiddenWithoutWorkspaceUseDocuments"},
	{Method: "GET", Pattern: "/api/v1/documents", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"documents:read"}},
		Justify: "workspace view check keyed on workspace_id from the query string", Test: "TestHandleList_ForbiddenWithoutWorkspaceView"},
	{Method: "GET", Pattern: "/api/v1/documents/{id}", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"documents:read"}},
		Justify: "workspace view check on the document's derived workspace (DB lookup)", Test: "TestHandleGet_ForbiddenWithoutWorkspaceView"},
	{Method: "DELETE", Pattern: "/api/v1/documents/{id}", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"documents:write"}},
		Justify: "workspace edit check on the document's derived workspace (DB lookup)", Test: "TestHandleDelete_ForbiddenWithoutWorkspaceEdit"},
	{Method: "GET", Pattern: "/api/v1/prompts", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:read"}},
		Justify: "workspace view check keyed on workspace_id from the query string", Test: "TestHandleListPrompts_ForbiddenWithoutWorkspaceView"},
	{Method: "GET", Pattern: "/api/v1/prompts/commands", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:read"}},
		Justify: "workspace view check keyed on workspace_id from the query string", Test: "TestHandleListCommands"},
	{Method: "POST", Pattern: "/api/v1/prompts", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:write"}},
		Justify: "workspace use_prompts check keyed on workspace_id from the body", Test: "TestHandleCreate"},
	{Method: "GET", Pattern: "/api/v1/prompts/{id}", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:read"}},
		Justify: "workspace view check on the prompt's derived workspace (DB lookup)", Test: "TestHandleGet"},
	{Method: "PUT", Pattern: "/api/v1/prompts/{id}", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:write"}},
		Justify: "workspace edit check on the prompt's derived workspace (DB lookup)", Test: "TestHandleUpdate"},
	{Method: "DELETE", Pattern: "/api/v1/prompts/{id}", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:write"}},
		Justify: "workspace edit check on the prompt's derived workspace (DB lookup)", Test: "TestHandleDelete"},
	{Method: "PATCH", Pattern: "/api/v1/saved-queries/{id}", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:write"}},
		Justify: "owner-scoped mutation: store Update matches on (id, caller user.ID)", Test: "TestHandler_Update_ScopesToOwner"},
	{Method: "DELETE", Pattern: "/api/v1/saved-queries/{id}", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:write"}},
		Justify: "owner-scoped mutation: store Delete matches on (id, caller user.ID)", Test: "TestHandler_Delete_ScopesToOwner"},
	{Method: "DELETE", Pattern: "/api/v1/shares/{id}", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:write"}},
		Justify: "creator-or-conversation-edit check on the share link's derived conversation (DB lookup)", Test: "TestHandler_RevokeShare_Denied"},
	{Method: "POST", Pattern: "/api/v1/mcp/servers", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"workspace:write"}, StepUp: true},
		Justify: "workspace manage_integrations check keyed on workspace_id from the body (or platform-admin for global)", Test: "TestHandleCreate"},
	{Method: "GET", Pattern: "/api/v1/mcp/servers", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"workspace:read"}},
		Justify: "ReBAC-filtered list with secret redaction", Test: "TestHandleList_FiltersByPermissionAndRedacts"},
	{Method: "GET", Pattern: "/api/v1/mcp/tools", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"workspace:read"}},
		Justify: "workspace use_tools check keyed on workspace_id from the query string", Test: "TestHandleListAvailableTools_RequiresWorkspaceUseTools"},
	{Method: "GET", Pattern: "/api/v1/catalog/agents", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"agents:read"}},
		Justify: "catalog filtered to workspaces the caller can view (LookupResources)", Test: "TestHandler_Catalog_FiltersByWorkspaceView"},
	{Method: "GET", Pattern: "/api/v1/users/search", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"chat:read"}},
		Justify: "TM-003: exact-email lookup only (no substring enumeration), audited; result set is a single exact match", Test: "TestUserStore_FindActiveByEmail"},
	{Method: "DELETE", Pattern: "/api/v1/auth/tokens/{id}", Policy: routeauthz.Policy{Authz: routeauthz.HandlerEnforced, Scopes: []string{"tokens:write"}},
		Justify: "owner-scoped delete: store Delete matches on (id, caller user.ID) → 404 for non-owner", Test: "TestPATHandler_HandleDelete"},

	// ---- PlatformAdmin (spec route table; StepUp = sensitive mutation, Phase 3 enforces) ----
	{Method: "GET", Pattern: "/api/v1/admin/providers", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "POST", Pattern: "/api/v1/admin/providers", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "PUT", Pattern: "/api/v1/admin/providers/{id}", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "DELETE", Pattern: "/api/v1/admin/providers/{id}", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "POST", Pattern: "/api/v1/admin/providers/test", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "POST", Pattern: "/api/v1/admin/providers/{id}/refresh", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "PUT", Pattern: "/api/v1/admin/providers/{id}/enabled", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "GET", Pattern: "/api/v1/admin/providers/{id}/models", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "PUT", Pattern: "/api/v1/admin/providers/{id}/models/{modelId}", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "GET", Pattern: "/api/v1/admin/users", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "POST", Pattern: "/api/v1/admin/users/{id}/suspend", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "POST", Pattern: "/api/v1/admin/users/{id}/activate", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "DELETE", Pattern: "/api/v1/admin/users/{id}", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "PUT", Pattern: "/api/v1/admin/users/{userId}/profile", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "GET", Pattern: "/api/v1/admin/audit", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "GET", Pattern: "/api/v1/admin/system/{key}", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "PUT", Pattern: "/api/v1/admin/system/{key}", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "GET", Pattern: "/api/v1/admin/usage/by-user", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "GET", Pattern: "/api/v1/admin/usage/by-workspace", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "GET", Pattern: "/api/v1/admin/usage/by-cost-center", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "GET", Pattern: "/api/v1/admin/usage/by-model", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "GET", Pattern: "/api/v1/admin/usage/by-time", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "GET", Pattern: "/api/v1/admin/usage/export", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "GET", Pattern: "/api/v1/admin/budgets", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "PUT", Pattern: "/api/v1/admin/budgets/{userId}", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "POST", Pattern: "/api/v1/admin/budgets/{userId}/override", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "GET", Pattern: "/api/v1/admin/budgets/{userId}/overrides", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "GET", Pattern: "/api/v1/admin/budgets/scoped", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "PUT", Pattern: "/api/v1/admin/budgets/scoped", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "DELETE", Pattern: "/api/v1/admin/budgets/scoped/{budgetId}", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "GET", Pattern: "/api/v1/admin/budgets/scoped/{scopeType}/{scopeId}/spend", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "POST", Pattern: "/api/v1/admin/gateway-keys", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "GET", Pattern: "/api/v1/admin/gateway-keys", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "DELETE", Pattern: "/api/v1/admin/gateway-keys/{keyId}", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "POST", Pattern: "/api/v1/admin/guardrails", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "GET", Pattern: "/api/v1/admin/guardrails", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "PUT", Pattern: "/api/v1/admin/guardrails/{guardrailId}", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "DELETE", Pattern: "/api/v1/admin/guardrails/{guardrailId}", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "GET", Pattern: "/api/v1/admin/moderation", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "PATCH", Pattern: "/api/v1/admin/moderation/{id}", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
	{Method: "GET", Pattern: "/api/v1/mcp/config/allowed-hosts", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, Scopes: []string{"admin:read"}}},
	{Method: "PUT", Pattern: "/api/v1/mcp/config/allowed-hosts", Policy: routeauthz.Policy{Authz: routeauthz.PlatformAdmin, StepUp: true, Scopes: []string{"admin:write"}}},
}

// buildRegistry builds a routeauthz.Registry from routePolicies plus the infra
// catch-alls (expanded across methods).
func buildRegistry() *routeauthz.Registry {
	reg := routeauthz.NewRegistry()
	for _, e := range routePolicies {
		reg.Set(e.Method, e.Pattern, e.Policy)
	}
	for _, e := range infraRoutes {
		for _, m := range infraMethods {
			reg.Set(m, e.Pattern, e.Policy)
		}
	}
	return reg
}
