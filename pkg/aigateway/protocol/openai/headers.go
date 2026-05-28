package openai

import (
	"net/http"
	"strconv"

	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// SetGatewayHeaders writes X-Gateway-* routing metadata headers to the response (Phase 8B).
// Sets 5 always-present headers + 2 conditional (Fallback, Degraded).
// Must be called before writing the response body (before NewSSEWriter for streaming, before WriteJSON for sync).
// Nil-safe. Feature flag gated — when enabled=false, this is a no-op.
func SetGatewayHeaders(w http.ResponseWriter, outcome *core.RouteOutcome, enabled bool) {
	if !enabled || outcome == nil {
		return
	}

	// 5 always-present headers (v1)
	w.Header().Set("X-Gateway-Version", "1")
	w.Header().Set("X-Gateway-Provider", outcome.ProviderName)
	w.Header().Set("X-Gateway-Deployment", outcome.ActualDeploymentID)
	w.Header().Set("X-Gateway-Model", outcome.ResolvedModel)
	w.Header().Set("X-Gateway-Retry-Count", strconv.Itoa(outcome.RetryCount))

	// 2 conditional headers (boolean-presence pattern)
	if outcome.FallbackUsed {
		w.Header().Set("X-Gateway-Fallback", "true")
	}
	if outcome.Degraded {
		w.Header().Set("X-Gateway-Degraded", "true")
	}
}
