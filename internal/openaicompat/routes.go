package openaicompat

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/api"
)

// RegisterRoutes mounts OpenAI-compatible routes.
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Route("/openai/v1", func(r chi.Router) {
		r.With(auth.RequireScope("chat:write")).Post("/chat/completions", h.HandleChatCompletions)
		r.With(auth.RequireScope("chat:read")).Get("/models", h.HandleListModels)
	})
}

// RegisterUnavailableRoutes registers 503 handlers for LOCAL mode.
func RegisterUnavailableRoutes(r chi.Router) {
	unavailableHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api.WriteError(w, http.StatusServiceUnavailable, "MODE_REQUIRED", "OpenAI-compatible endpoint requires STANDARD or SCALED mode")
	})

	r.Route("/openai/v1", func(r chi.Router) {
		r.With(auth.RequireScope("chat:write")).Post("/chat/completions", unavailableHandler)
		r.With(auth.RequireScope("chat:read")).Get("/models", unavailableHandler)
	})
}
