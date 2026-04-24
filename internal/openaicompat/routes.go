package openaicompat

import (
	"github.com/go-chi/chi/v5"
	"github.com/redhat/chatplatform/internal/auth"
)

// RegisterRoutes mounts OpenAI-compatible routes.
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Route("/openai/v1", func(r chi.Router) {
		r.With(auth.RequireScope("chat:write")).Post("/chat/completions", h.HandleChatCompletions)
		r.With(auth.RequireScope("chat:read")).Get("/models", h.HandleListModels)
	})
}
