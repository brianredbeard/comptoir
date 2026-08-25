package openaicompat

import (
	"context"
	"errors"
	"strings"
	"testing"

	chimw "github.com/go-chi/chi/v5/middleware"
)

// TM-013: 5xx errors on the OpenAI-compatible surface must not leak internal
// gateway/provider detail; the client gets a generic message plus a ref.
func TestGatewayErrorRef(t *testing.T) {
	raw := errors.New("upstream vllm at 172.16.9.3:8000 returned 500: model weights path /srv/models leaked")

	ctx := context.WithValue(context.Background(), chimw.RequestIDKey, "req-xyz")
	msg := gatewayErrorRef(ctx, "gateway error", raw)
	if strings.Contains(msg, "172.16.9.3") || strings.Contains(msg, "/srv/models") || strings.Contains(msg, "vllm") {
		t.Fatalf("internal detail leaked to client: %q", msg)
	}
	if !strings.Contains(msg, "req-xyz") {
		t.Fatalf("expected correlation ref, got %q", msg)
	}

	// Without a request id, still generic and non-empty.
	if got := gatewayErrorRef(context.Background(), "gateway error", raw); got == "" || strings.Contains(got, "172.16.9.3") {
		t.Fatalf("unexpected message without request id: %q", got)
	}
}
