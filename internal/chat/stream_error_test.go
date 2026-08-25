package chat

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	chimw "github.com/go-chi/chi/v5/middleware"
)

// TM-013: raw provider/upstream error text must never reach the SSE client; the
// client sees a generic message plus a correlation ref for support.
func TestSanitizeStreamError(t *testing.T) {
	raw := errors.New("dial tcp 10.0.0.5:11434: connection refused: secret-token=abc")

	t.Run("hides raw error and includes correlation ref", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r = r.WithContext(context.WithValue(r.Context(), chimw.RequestIDKey, "req-abc"))

		msg := sanitizeStreamError(r, "stream error", raw)
		if strings.Contains(msg, "10.0.0.5") || strings.Contains(msg, "connection refused") || strings.Contains(msg, "secret-token") {
			t.Fatalf("raw error detail leaked to client: %q", msg)
		}
		if !strings.Contains(msg, "req-abc") {
			t.Fatalf("expected correlation ref in message, got %q", msg)
		}
	})

	t.Run("generic message when no request id", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		msg := sanitizeStreamError(r, "stream error", raw)
		if strings.Contains(msg, "10.0.0.5") || strings.Contains(msg, "connection refused") {
			t.Fatalf("raw error detail leaked to client: %q", msg)
		}
		if msg == "" {
			t.Fatal("expected a non-empty generic message")
		}
	})
}
