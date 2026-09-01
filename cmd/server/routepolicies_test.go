package main

import (
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/redhat/chatplatform/internal/admin"
	"github.com/redhat/chatplatform/internal/agents"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz/routeauthz"
	"github.com/redhat/chatplatform/internal/chat"
	"github.com/redhat/chatplatform/internal/collab"
	"github.com/redhat/chatplatform/internal/documents"
	"github.com/redhat/chatplatform/internal/feedback"
	"github.com/redhat/chatplatform/internal/mcpctrl"
	"github.com/redhat/chatplatform/internal/openaicompat"
	"github.com/redhat/chatplatform/internal/platform/config"
	"github.com/redhat/chatplatform/internal/platform/runtime"
	"github.com/redhat/chatplatform/internal/prompts"
	"github.com/redhat/chatplatform/internal/saved"
	"github.com/redhat/chatplatform/internal/sharing"
	"github.com/redhat/chatplatform/internal/usage"
	gwRuntime "github.com/redhat/chatplatform/pkg/aigateway/runtime"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// maximalRouterDeps builds every handler (with nil/in-memory deps and every
// optional sub-route surface enabled) plus a no-op auth middleware, so buildRouter
// mounts the MAXIMAL route set. Handler RegisterRoutes register via method values
// and do not deref at registration, so nil-store handlers register cleanly.
func maximalRouterDeps(t *testing.T) RouterDeps {
	t.Helper()
	noop := func(next http.Handler) http.Handler { return next }
	return RouterDeps{
		Cfg:            &config.Config{Mode: "standard", Upload: config.UploadConfig{Dir: t.TempDir()}},
		Capabilities:   runtime.Capabilities{Conversations: true, Collaboration: true, Admin: true, Documents: true, MCPGovernance: true},
		Runtime:        &runtime.Runtime{},
		AuthMiddleware: noop,
		MetricsHandler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),

		Auth:    auth.NewHandler(nil, nil, nil, nil, nil),
		Chat:    chat.NewHandler(nil, nil, nil, nil),
		Message: chat.NewMessageHandler(nil, nil, nil, nil, nil, nil),
		Attach:  chat.NewAttachmentHandler(nil, nil, ""),
		PAT:     auth.NewPATHandler(nil),
		OpenAI:  openaicompat.NewHandler(gwRuntime.New()),
		MCP:     mcpctrl.NewHandler(nil, nil).WithAllowedHosts(nil).WithConfigStore(nil),
		Docs:    documents.NewHandler(nil, nil, nil),
		Collab:  collab.NewHandler(nil, nil, nil),
		Agent:   agents.NewHandler(nil, nil),
		Prompt:  prompts.NewHandler(nil).WithChecker(nil),
		// FlagStore non-nil so moderation admin routes mount.
		Feedback: feedback.NewHandler(nil).WithFlagStore(feedback.NewFlagStore(nil)).WithChecker(nil),
		Admin:    admin.NewHandler(nil, nil, nil, nil, nil, admin.NewWizardHandler(nil), nil),
		Profile:  admin.NewProfileHandler(nil),
		// Guardrail + gateway-key stores non-nil so those admin routes mount.
		Usage: usage.NewHandlerWithChecker(nil, nil).
			WithGuardrailStore(usage.NewGuardrailStore(nil)).
			WithGatewayKeyStore(auth.NewGatewayKeyStore(nil, nil, []byte("test-hmac"))).
			WithServiceAccountStore(auth.NewServiceAccountStore(nil)),
		Sharing:        sharing.NewHandler(nil, nil).WithStores(nil, nil),
		Saved:          saved.NewHandler(nil),
		AdminUserStore: admin.NewUserStore(nil),
		AgentDiscovery: agents.NewStore(nil),
	}
}

// TM-027 (Component D): the routePolicies table is the single source of truth —
// it must exactly cover the routes buildRouter mounts, with no orphans, no
// duplicates, and internally consistent per-entry policies.
func TestRoutePolicies_Manifest(t *testing.T) {
	r := chi.NewRouter()
	mux := buildRouter(r, maximalRouterDeps(t))

	mounted := map[routeauthz.RouteKey]bool{}
	require.NoError(t, chi.Walk(mux, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		mounted[routeauthz.RouteKey{Method: method, Pattern: route}] = true
		return nil
	}))

	table := map[routeauthz.RouteKey]RoutePolicyEntry{}
	for _, e := range routePolicies {
		k := routeauthz.RouteKey{Method: e.Method, Pattern: e.Pattern}
		_, dup := table[k]
		assert.False(t, dup, "duplicate policy entry for %s %s", e.Method, e.Pattern)
		table[k] = e
	}

	for k := range mounted {
		if isInfraPattern(k.Pattern) {
			continue // method-agnostic infra, validated via infraRoutes below
		}
		if _, ok := table[k]; !ok {
			t.Errorf("mounted route has NO policy entry: %s %s", k.Method, k.Pattern)
		}
	}
	for k := range table {
		if !mounted[k] {
			t.Errorf("policy entry maps to NO mounted route: %s %s", k.Method, k.Pattern)
		}
	}

	// Per-entry consistency for both the route table and the infra table.
	checkEntry := func(label string, e RoutePolicyEntry) {
		switch e.Policy.Authz {
		case routeauthz.Permission:
			assert.NotEmpty(t, e.Policy.ResourceType, "%s %s %s: Permission needs ResourceType", label, e.Method, e.Pattern)
			assert.NotEmpty(t, e.Policy.Perm, "%s %s %s: Permission needs Perm", label, e.Method, e.Pattern)
			assert.NotEmpty(t, e.Policy.IDParam, "%s %s %s: Permission needs IDParam", label, e.Method, e.Pattern)
		case routeauthz.Authenticated:
			// Any authenticated principal; no handler-enforced resource boundary,
			// so a justification (why authenticated-only is safe) suffices.
			assert.NotEmpty(t, e.Justify, "%s %s %s: Authenticated needs a justification", label, e.Method, e.Pattern)
		case routeauthz.HandlerEnforced:
			// The handler enforces a resource boundary the dispatcher cannot; that
			// boundary MUST be pinned by a named isolation/security test, else
			// HandlerEnforced is an unverified escape hatch.
			assert.NotEmpty(t, e.Justify, "%s %s %s: HandlerEnforced needs a justification", label, e.Method, e.Pattern)
			assert.NotEmpty(t, e.Test, "%s %s %s: HandlerEnforced needs an enforcement test name", label, e.Method, e.Pattern)
		}
	}
	for _, e := range routePolicies {
		checkEntry("route", e)
	}
	for _, e := range infraRoutes {
		checkEntry("infra", e)
	}
}
