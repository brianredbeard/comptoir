package saved

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// StoreInterface defines saved query store methods
type StoreInterface interface {
	Create(ctx context.Context, query *models.SavedQuery) error
	ListByUser(ctx context.Context, userID uuid.UUID) ([]*models.SavedQuery, error)
	ListPinnedByUser(ctx context.Context, userID uuid.UUID) ([]*models.SavedQuery, error)
	Update(ctx context.Context, id, userID uuid.UUID, name string, isPinned bool) error
	Delete(ctx context.Context, id, userID uuid.UUID) error
}

// Handler handles saved queries endpoints
type Handler struct {
	store StoreInterface
}

// NewHandler creates a new saved queries handler
func NewHandler(store StoreInterface) *Handler {
	return &Handler{store: store}
}

// CreateSavedQueryRequest is the request body for creating a saved query
type CreateSavedQueryRequest struct {
	Name     string `json:"name"`
	Content  string `json:"content"`
	IsPinned bool   `json:"is_pinned"`
}

// UpdateSavedQueryRequest is the request body for updating a saved query
type UpdateSavedQueryRequest struct {
	Name     string `json:"name"`
	IsPinned bool   `json:"is_pinned"`
}

// HandleCreate creates a new saved query
func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	var req CreateSavedQueryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	if req.Name == "" || req.Content == "" {
		api.WriteError(w, http.StatusBadRequest, "MISSING_FIELDS", "name and content are required")
		return
	}

	query := &models.SavedQuery{
		UserID:   user.ID,
		Name:     req.Name,
		Content:  req.Content,
		IsPinned: req.IsPinned,
	}

	if err := h.store.Create(r.Context(), query); err != nil {
		slog.Error("create saved query failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create saved query")
		return
	}

	api.WriteJSON(w, http.StatusCreated, map[string]any{"query": query})
}

// HandleList returns all saved queries for the current user
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	pinned := r.URL.Query().Get("pinned")
	var queries []*models.SavedQuery
	var err error

	if pinned == "true" {
		queries, err = h.store.ListPinnedByUser(r.Context(), user.ID)
	} else {
		queries, err = h.store.ListByUser(r.Context(), user.ID)
	}

	if err != nil {
		slog.Error("list saved queries failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list saved queries")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]any{"queries": queries})
}

// HandleUpdate updates a saved query's name and pin status
func (h *Handler) HandleUpdate(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	queryID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid query ID")
		return
	}

	var req UpdateSavedQueryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	if err := h.store.Update(r.Context(), queryID, user.ID, req.Name, req.IsPinned); err != nil {
		slog.Error("update saved query failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update saved query")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]any{"status": "updated"})
}

// HandleDelete deletes a saved query
func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	queryID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid query ID")
		return
	}

	if err := h.store.Delete(r.Context(), queryID, user.ID); err != nil {
		slog.Error("delete saved query failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete saved query")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// RegisterRoutes mounts saved query routes on the given router
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Post("/saved-queries", h.HandleCreate)
	r.Get("/saved-queries", h.HandleList)
	r.Patch("/saved-queries/{id}", h.HandleUpdate)
	r.Delete("/saved-queries/{id}", h.HandleDelete)
}
