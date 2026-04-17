package prompts

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

type Handler struct {
	store *Store
}

func NewHandler(store *Store) *Handler {
	return &Handler{store: store}
}

func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	var pt models.PromptTemplate
	if err := json.NewDecoder(r.Body).Decode(&pt); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}
	pt.CreatedBy = &user.ID
	pt.Version = 1

	if err := h.store.Create(r.Context(), &pt); err != nil {
		slog.Error("create prompt failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create prompt")
		return
	}

	api.WriteJSON(w, http.StatusCreated, pt)
}

func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	var wsID *uuid.UUID
	if ws := r.URL.Query().Get("workspace_id"); ws != "" {
		if id, err := uuid.Parse(ws); err == nil {
			wsID = &id
		}
	}

	pts, err := h.store.List(r.Context(), wsID)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list prompts")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"prompts": pts})
}

func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid prompt ID")
		return
	}
	pt, err := h.store.GetByID(r.Context(), id)
	if err != nil || pt == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "prompt not found")
		return
	}
	api.WriteJSON(w, http.StatusOK, pt)
}

func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid prompt ID")
		return
	}
	if err := h.store.Delete(r.Context(), id); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete prompt")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Post("/prompts", h.HandleCreate)
	r.Get("/prompts", h.HandleList)
	r.Get("/prompts/{id}", h.HandleGet)
	r.Delete("/prompts/{id}", h.HandleDelete)
}
