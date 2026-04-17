package chat

import (
	"github.com/go-chi/chi/v5"
)

// RegisterRoutes mounts chat routes on the given router
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Post("/conversations", h.HandleCreate)
	r.Get("/conversations", h.HandleList)
	r.Get("/conversations/{id}", h.HandleGet)
	r.Delete("/conversations/{id}", h.HandleDelete)
	r.Put("/conversations/{id}/workspace", h.HandleMoveToWorkspace)
	r.Get("/models", h.HandleListModels)
}
