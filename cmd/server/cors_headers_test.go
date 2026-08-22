package main

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	oaiproto "github.com/redhat/chatplatform/pkg/aigateway/protocol/openai"
	"github.com/redhat/chatplatform/pkg/aigateway/telemetry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Phase 8B Task 9: the CORS ExposedHeaders list must expose all seven
// X-Gateway-* headers so browser clients can read routing metadata.
func TestGatewayExposedHeaders_AllSevenPresent(t *testing.T) {
	want := []string{
		"X-Gateway-Version",
		"X-Gateway-Provider",
		"X-Gateway-Deployment",
		"X-Gateway-Model",
		"X-Gateway-Retry-Count",
		"X-Gateway-Fallback",
		"X-Gateway-Degraded",
	}
	assert.ElementsMatch(t, want, gatewayExposedHeaders,
		"CORS ExposedHeaders must match the X-Gateway-* header set")
	assert.Len(t, gatewayExposedHeaders, 7)
}

// Guard against drift between the CORS allow-list and the headers the gateway
// actually emits: every header SetGatewayHeaders can write must be CORS-exposed.
func TestGatewayExposedHeaders_CoverEverythingSetGatewayHeadersEmits(t *testing.T) {
	exposed := make(map[string]bool, len(gatewayExposedHeaders))
	for _, h := range gatewayExposedHeaders {
		exposed[h] = true
	}

	// An outcome that triggers every header, including the two conditional ones.
	outcome := &core.RouteOutcome{
		ProviderName:       "openai",
		ActualDeploymentID: "dep-1",
		ResolvedModel:      "resolved-model",
		RetryCount:         2,
		FallbackUsed:       true,
		Degraded:           true,
	}

	rec := httptest.NewRecorder()
	oaiproto.SetGatewayHeaders(rec, outcome, true)

	for name := range rec.Header() {
		if strings.HasPrefix(name, "X-Gateway-") {
			assert.Truef(t, exposed[name], "header %q is emitted but not CORS-exposed", name)
		}
	}
}

// Phase 8B Task 9: production wires gateway metrics to the global default
// registry so the /metrics endpoint exposes aigateway_* series.
func TestGatewayMetrics_WiredToDefaultRegisterer(t *testing.T) {
	// Production must supply the default registerer (main.go uses this var).
	if gatewayMetricsRegisterer != prometheus.Registerer(prometheus.DefaultRegisterer) {
		t.Fatal("gatewayMetricsRegisterer must default to prometheus.DefaultRegisterer")
	}

	// Registering on that registerer produces gatherable aigateway_* families.
	// Use a fresh registry to avoid polluting the global default across runs.
	// Observe one outcome so the metric vectors emit their families on Gather.
	reg := prometheus.NewRegistry()
	m := telemetry.NewMetrics(reg)
	m.ObserveOutcome(&core.RouteOutcome{ProviderName: "p", FinalStatus: "success"})
	families, err := reg.Gather()
	require.NoError(t, err)

	names := make(map[string]bool, len(families))
	for _, f := range families {
		names[f.GetName()] = true
	}
	for _, want := range []string{
		"aigateway_requests_total",
		"aigateway_routing_duration_seconds",
		"aigateway_request_duration_seconds",
	} {
		assert.Truef(t, names[want], "expected metric %q to be registered", want)
	}
}
