package auth

import (
	"github.com/go-chi/chi/v5"
)

// RegisterRoutes mounts auth routes on the given router
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Get("/auth/login", h.HandleLogin)
	r.Get("/auth/callback", h.HandleCallback)
	r.Post("/auth/logout", h.HandleLogout)
	r.Get("/auth/me", h.HandleMe)
}
