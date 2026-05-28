package openaicompat

import (
	"github.com/go-chi/chi/v5"
	"github.com/redhat/chatplatform/internal/auth"
	oaiproto "github.com/redhat/chatplatform/pkg/aigateway/protocol/openai"
)

// OpenAIErrorRewriterMiddleware wraps responses to convert internal errors to OpenAI format.
// Re-exported from pkg/aigateway/protocol/openai for backward compatibility.
// This MUST be applied BEFORE auth middleware to catch auth errors.
var OpenAIErrorRewriterMiddleware = oaiproto.ErrorRewriterMiddleware

// RegisterRoutes mounts OpenAI-compatible routes.
// NOTE: OpenAIErrorRewriterMiddleware should be applied BEFORE calling this
// to ensure auth errors are also rewritten to OpenAI format.
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Route("/openai/v1", func(r chi.Router) {
		r.With(auth.RequireScope("chat:write")).Post("/chat/completions", h.HandleChatCompletions)
		r.With(auth.RequireScope("chat:write")).Post("/responses", h.HandleResponses)
		r.With(auth.RequireScope("chat:read")).Get("/models", h.HandleListModels)
		r.With(auth.RequireScope("chat:read")).Get("/models/*", h.HandleGetModel)
	})
}
