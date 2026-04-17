package audit

import (
	"context"
	"net"
	"net/http"
	"strings"
)

type contextKey string

const loggerContextKey contextKey = "audit_logger"

// WithLogger stores the audit logger in the context
func WithLogger(ctx context.Context, logger *Logger) context.Context {
	return context.WithValue(ctx, loggerContextKey, logger)
}

// LoggerFromContext retrieves the audit logger from the context
func LoggerFromContext(ctx context.Context) *Logger {
	logger, _ := ctx.Value(loggerContextKey).(*Logger)
	return logger
}

// Middleware injects the audit logger into the request context
func Middleware(logger *Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := WithLogger(r.Context(), logger)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// LogEvent emits an audit event. Caller provides actor info to avoid import cycles.
func LogEvent(ctx context.Context, actorID, actorType, action, resourceType, resourceID string) {
	logger := LoggerFromContext(ctx)
	if logger == nil {
		return
	}

	event := &Event{
		ActorID:      actorID,
		ActorType:    actorType,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
	}

	logger.Log(ctx, event)
}

// ClientIP extracts client IP from request
func ClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.SplitN(xff, ",", 2)
		return strings.TrimSpace(parts[0])
	}
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return xri
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}
