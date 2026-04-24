package openaicompat

import (
	"bytes"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/api"
)

// openAIErrorRewriter wraps http.ResponseWriter to rewrite internal error format to OpenAI format.
type openAIErrorRewriter struct {
	http.ResponseWriter
	statusCode int
	buf        *bytes.Buffer
	written    bool
}

func (w *openAIErrorRewriter) WriteHeader(code int) {
	if w.written {
		return
	}
	w.statusCode = code
	// Don't write header yet - we need to capture the body first
}

func (w *openAIErrorRewriter) Write(b []byte) (int, error) {
	if w.written {
		return w.ResponseWriter.Write(b)
	}

	// For error responses, buffer the body to rewrite it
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

// flush writes the buffered response, rewriting internal errors to OpenAI format.
func (w *openAIErrorRewriter) flush() {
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
		openAIErr := OpenAIError{
			Error: OpenAIErrorDetail{
				Message: internalErr.Error.Message,
				Type:    httpStatusToErrorType(w.statusCode),
				Param:   nil,
				Code:    nil,
			},
		}

		w.ResponseWriter.Header().Set("Content-Type", "application/json")
		w.ResponseWriter.WriteHeader(w.statusCode)
		json.NewEncoder(w.ResponseWriter).Encode(openAIErr)
		return
	}

	// Not internal error format, pass through as-is
	w.ResponseWriter.WriteHeader(w.statusCode)
	w.ResponseWriter.Write(w.buf.Bytes())
}

// OpenAIErrorRewriterMiddleware wraps responses to convert internal errors to OpenAI format.
// This MUST be applied BEFORE auth middleware to catch auth errors.
func OpenAIErrorRewriterMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wrapper := &openAIErrorRewriter{
			ResponseWriter: w,
			buf:            &bytes.Buffer{},
		}

		next.ServeHTTP(wrapper, r)

		// Flush any buffered response
		wrapper.flush()
	})
}

// RegisterRoutes mounts OpenAI-compatible routes.
// NOTE: OpenAIErrorRewriterMiddleware should be applied BEFORE calling this
// to ensure auth errors are also rewritten to OpenAI format.
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Route("/openai/v1", func(r chi.Router) {
		r.With(auth.RequireScope("chat:write")).Post("/chat/completions", h.HandleChatCompletions)
		r.With(auth.RequireScope("chat:read")).Get("/models", h.HandleListModels)
	})
}

// RegisterUnavailableRoutes registers 503 handlers for LOCAL mode.
func RegisterUnavailableRoutes(r chi.Router) {
	unavailableHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeOpenAIError(w, http.StatusServiceUnavailable, "OpenAI-compatible endpoint requires STANDARD or SCALED mode")
	})

	r.Route("/openai/v1", func(r chi.Router) {
		r.With(auth.RequireScope("chat:write")).Post("/chat/completions", unavailableHandler)
		r.With(auth.RequireScope("chat:read")).Get("/models", unavailableHandler)
	})
}
