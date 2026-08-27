package main

import (
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/redhat/chatplatform/internal/platform/config"
	"github.com/redhat/chatplatform/internal/platform/runtime"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TM-027: buildRouter must be callable in isolation (the seam Phase 2b-2's
// manifest test builds on). With every handler nil it still mounts the complete
// unconditional surface (health/metrics/readyz/openapi/capabilities), and it
// mounts no capability/DB-guarded route — proving the nil-handler contract.
func TestBuildRouter_MountsCompleteSurface_SkipsNilHandlers(t *testing.T) {
	noopMW := func(next http.Handler) http.Handler { return next }

	r := chi.NewRouter()
	mux := buildRouter(r, RouterDeps{
		Cfg:            &config.Config{Mode: "standard"},
		Capabilities:   runtime.Capabilities{},
		Runtime:        &runtime.Runtime{},
		AuthMiddleware: noopMW,
		MetricsHandler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
		// all handlers nil → guarded, not mounted
	})

	routes := map[string]bool{}
	require.NoError(t, chi.Walk(mux, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes[method+" "+route] = true
		return nil
	}))

	// Complete public/observability surface mounts even with all handlers nil.
	for _, want := range []string{
		"GET /healthz",
		"GET /metrics",
		"GET /readyz",
		"GET /api/v1/openapi.json",
		"GET /api/v1/capabilities",
	} {
		assert.True(t, routes[want], "expected %q to be mounted", want)
	}

	// Capability/DB-guarded routes must NOT mount when their handler is nil.
	for _, absent := range []string{
		"GET /api/v1/conversations", // chat handler nil
		"GET /api/v1/admin/users",   // admin handler nil
		"POST /api/v1/mcp/servers",  // mcp handler nil
	} {
		assert.False(t, routes[absent], "expected %q NOT to be mounted with a nil handler", absent)
	}
}
