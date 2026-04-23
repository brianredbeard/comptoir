package audit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWithLogger(t *testing.T) {
	t.Run("stores logger in context", func(t *testing.T) {
		ctx := context.Background()
		logger := &Logger{}

		newCtx := WithLogger(ctx, logger)

		retrieved := LoggerFromContext(newCtx)
		assert.Equal(t, logger, retrieved)
	})
}

func TestLoggerFromContext(t *testing.T) {
	t.Run("returns nil when no logger in context", func(t *testing.T) {
		ctx := context.Background()
		logger := LoggerFromContext(ctx)
		assert.Nil(t, logger)
	})

	t.Run("returns logger when present", func(t *testing.T) {
		ctx := context.Background()
		expectedLogger := &Logger{}
		ctx = WithLogger(ctx, expectedLogger)

		logger := LoggerFromContext(ctx)
		assert.Equal(t, expectedLogger, logger)
	})
}

func TestMiddleware(t *testing.T) {
	t.Run("injects logger into request context", func(t *testing.T) {
		testLogger := &Logger{}
		var capturedLogger *Logger

		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			capturedLogger = LoggerFromContext(r.Context())
			w.WriteHeader(http.StatusOK)
		})

		middleware := Middleware(testLogger)
		wrapped := middleware(handler)

		req := httptest.NewRequest("GET", "/test", nil)
		w := httptest.NewRecorder()

		wrapped.ServeHTTP(w, req)

		assert.Equal(t, testLogger, capturedLogger)
		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("passes through to next handler", func(t *testing.T) {
		called := false
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			w.WriteHeader(http.StatusOK)
		})

		middleware := Middleware(&Logger{})
		wrapped := middleware(handler)

		req := httptest.NewRequest("GET", "/test", nil)
		w := httptest.NewRecorder()

		wrapped.ServeHTTP(w, req)

		assert.True(t, called, "next handler should be called")
	})
}

func TestLogEvent(t *testing.T) {
	t.Run("calls Log method when logger present in context", func(t *testing.T) {
		// Create a minimal logger for testing
		logger := &Logger{
			eventCh: make(chan *Event, 10),
		}

		ctx := WithLogger(context.Background(), logger)

		LogEvent(ctx, "user-123", "user", "test.action", "resource", "res-456")

		// Event should be created and sent to channel
		// (Log sends it asynchronously but the send is synchronous for non-full buffers)
		select {
		case event := <-logger.eventCh:
			assert.Equal(t, "user-123", event.ActorID)
			assert.Equal(t, "user", event.ActorType)
			assert.Equal(t, "test.action", event.Action)
			assert.Equal(t, "resource", event.ResourceType)
			assert.Equal(t, "res-456", event.ResourceID)
		default:
			assert.Fail(t, "event should be in channel")
		}
	})

	t.Run("does nothing when logger not in context", func(t *testing.T) {
		ctx := context.Background()

		// Should not panic
		LogEvent(ctx, "user", "user", "action", "resource", "id")
	})
}

func TestClientIP(t *testing.T) {
	t.Run("extracts IP from X-Forwarded-For", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("X-Forwarded-For", "203.0.113.195")

		ip := ClientIP(req)
		assert.Equal(t, "203.0.113.195", ip)
	})

	t.Run("uses first IP when X-Forwarded-For has multiple", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("X-Forwarded-For", "203.0.113.195, 198.51.100.178, 192.0.2.1")

		ip := ClientIP(req)
		assert.Equal(t, "203.0.113.195", ip)
	})

	t.Run("trims whitespace from X-Forwarded-For", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("X-Forwarded-For", "  203.0.113.195  , other")

		ip := ClientIP(req)
		assert.Equal(t, "203.0.113.195", ip)
	})

	t.Run("falls back to X-Real-IP", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("X-Real-IP", "203.0.113.42")

		ip := ClientIP(req)
		assert.Equal(t, "203.0.113.42", ip)
	})

	t.Run("prefers X-Forwarded-For over X-Real-IP", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("X-Forwarded-For", "203.0.113.1")
		req.Header.Set("X-Real-IP", "203.0.113.2")

		ip := ClientIP(req)
		assert.Equal(t, "203.0.113.1", ip)
	})

	t.Run("falls back to RemoteAddr", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = "192.0.2.1:54321"

		ip := ClientIP(req)
		assert.Equal(t, "192.0.2.1", ip)
	})

	t.Run("handles RemoteAddr without port", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = "192.0.2.1"

		ip := ClientIP(req)
		// net.SplitHostPort will fail, but function handles it
		assert.Equal(t, "", ip)
	})
}

func TestLogEventWithDetail(t *testing.T) {
	logger := &Logger{
		eventCh: make(chan *Event, 10),
	}
	ctx := WithLogger(context.Background(), logger)

	LogEventWithDetail(ctx, "user-123", "user", "admin.budget.set", "user", "res-456", map[string]any{
		"monthly_budget_usd": 100.0,
		"budget_reset_day":   15,
	})

	select {
	case event := <-logger.eventCh:
		assert.JSONEq(t, `{"budget_reset_day":15,"monthly_budget_usd":100}`, string(event.Detail))
	default:
		assert.Fail(t, "event should be in channel")
	}
}
