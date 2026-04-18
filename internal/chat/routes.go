package chat

import (
	"github.com/go-chi/chi/v5"
	"github.com/redhat/chatplatform/internal/auth"
)

// RegisterRoutes mounts chat routes on the given router
func (h *Handler) RegisterRoutes(r chi.Router) {
	// Read operations — require chat:read scope (or no scope if session/OIDC)
	r.With(auth.RequireScope("chat:read")).Get("/conversations", h.HandleList)
	r.With(auth.RequireScope("chat:read")).Get("/conversations/{id}", h.HandleGet)
	r.With(auth.RequireScope("chat:read")).Get("/models", h.HandleListModels)

	// Write operations — require chat:write scope
	r.With(auth.RequireScope("chat:write")).Post("/conversations", h.HandleCreate)
	r.With(auth.RequireScope("chat:write")).Delete("/conversations/{id}", h.HandleDelete)
	r.With(auth.RequireScope("chat:write")).Patch("/conversations/{id}/model", h.HandleUpdateModel)
	r.With(auth.RequireScope("chat:write")).Patch("/conversations/{id}/title", h.HandleRenameConversation)
	r.With(auth.RequireScope("chat:write")).Post("/conversations/{id}/fork", h.HandleForkConversation)
	r.With(auth.RequireScope("chat:write")).Put("/conversations/{id}/workspace", h.HandleMoveToWorkspace)
}
