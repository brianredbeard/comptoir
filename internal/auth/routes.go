package auth

import (
	"github.com/go-chi/chi/v5"
)

// RegisterRoutes mounts auth routes on the given router
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Get("/auth/login", h.HandleLogin)
	r.Get("/auth/callback", h.HandleCallback)
	r.Get("/auth/logout", h.HandleLogout)
	r.Post("/auth/logout", h.HandleLogout)
	r.Get("/auth/me", h.HandleMe)
	r.Post("/auth/local/login", h.HandleLocalLogin) // Local username/password login
}
