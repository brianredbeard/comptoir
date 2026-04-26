package openai

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/redhat/chatplatform/pkg/api"
)

// errorRewriter wraps http.ResponseWriter to rewrite internal error format to OpenAI format.
type errorRewriter struct {
	http.ResponseWriter
	statusCode int
	buf        *bytes.Buffer
	written    bool
}

func (w *errorRewriter) WriteHeader(code int) {
	if w.written {
		return
	}
	w.statusCode = code
	// Don't write header yet - we need to capture the body first for error responses
}

func (w *errorRewriter) Write(b []byte) (int, error) {
	if w.written {
		return w.ResponseWriter.Write(b)
	}

	// For error responses (4xx, 5xx), buffer the body to potentially rewrite it
	if w.statusCode >= 400 && w.statusCode < 600 {
		w.buf.Write(b)
		return len(b), nil
	}

	// Success responses pass through immediately
	if w.statusCode == 0 {
		w.statusCode = http.StatusOK
	}
	w.ResponseWriter.WriteHeader(w.statusCode)
	w.written = true
	return w.ResponseWriter.Write(b)
}

// Flush implements http.Flusher by delegating to the inner writer's Flusher.
// This is critical for streaming responses (SSE) to work through the middleware.
func (w *errorRewriter) Flush() {
	// If we haven't written yet, flush buffered content first
	if !w.written {
		w.flush()
	}

	// Delegate to inner Flusher if available
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// flush writes the buffered response, rewriting internal errors to OpenAI format.
func (w *errorRewriter) flush() {
	if w.written {
		return
	}
	w.written = true

	if w.statusCode == 0 {
		w.statusCode = http.StatusOK
	}

	// If no body was written, just send the status
	if w.buf.Len() == 0 {
		w.ResponseWriter.WriteHeader(w.statusCode)
		return
	}

	// Try to parse as internal error format
	var internalErr api.ErrorResponse
	if err := json.Unmarshal(w.buf.Bytes(), &internalErr); err == nil && internalErr.Error.Code != "" {
		// Rewrite to OpenAI format
		openAIErr := Error{
			Error: ErrorDetail{
				Message: internalErr.Error.Message,
				Type:    StatusToErrorType(w.statusCode),
				Param:   nil,
				Code:    nil,
			},
		}

		w.ResponseWriter.Header().Set("Content-Type", "application/json")
		w.ResponseWriter.WriteHeader(w.statusCode)
		if err := json.NewEncoder(w.ResponseWriter).Encode(openAIErr); err != nil {
			slog.Error("encode rewritten error", "error", err)
		}
		return
	}

	// Not internal error format, pass through as-is
	w.ResponseWriter.WriteHeader(w.statusCode)
	_, _ = w.ResponseWriter.Write(w.buf.Bytes())
}

// ErrorRewriterMiddleware wraps responses to convert internal errors to OpenAI format.
// This middleware implements http.Flusher passthrough to support streaming responses.
func ErrorRewriterMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wrapper := &errorRewriter{
			ResponseWriter: w,
			buf:            &bytes.Buffer{},
		}

		next.ServeHTTP(wrapper, r)

		// Flush any buffered response
		wrapper.flush()
	})
}
