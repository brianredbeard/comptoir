package chat

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/platform/provider"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// Handler handles conversation endpoints
type Handler struct {
	store          *Store
	providerClient *provider.Client
}

// NewHandler creates a new chat handler
func NewHandler(store *Store, providerClient *provider.Client) *Handler {
	return &Handler{store: store, providerClient: providerClient}
}

// CreateConversationRequest is the request body for creating a conversation
type CreateConversationRequest struct {
	Title        string          `json:"title"`
	ModelID      string          `json:"model_id"`
	SystemPrompt string          `json:"system_prompt,omitempty"`
	Metadata     json.RawMessage `json:"metadata,omitempty"`
}

// HandleCreate creates a new conversation
func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	var req CreateConversationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	conv := &models.Conversation{
		OwnerID:      user.ID,
		Title:        req.Title,
		ModelID:      req.ModelID,
		SystemPrompt: req.SystemPrompt,
		Metadata:     req.Metadata,
	}

	if err := h.store.Create(r.Context(), conv); err != nil {
		slog.Error("create conversation failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create conversation")
		return
	}

	api.WriteJSON(w, http.StatusCreated, conv)
}

// HandleGet retrieves a conversation by ID
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}

	conv, err := h.store.GetByID(r.Context(), id, user.ID)
	if err != nil {
		slog.Error("get conversation failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to get conversation")
		return
	}
	if conv == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}

	api.WriteJSON(w, http.StatusOK, conv)
}

// HandleList lists conversations for the authenticated user
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil {
			limit = parsed
		}
	}

	var cursor *uuid.UUID
	if c := r.URL.Query().Get("cursor"); c != "" {
		if parsed, err := uuid.Parse(c); err == nil {
			cursor = &parsed
		}
	}

	convs, err := h.store.List(r.Context(), user.ID, cursor, limit)
	if err != nil {
		slog.Error("list conversations failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list conversations")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"conversations": convs,
	})
}

// HandleDelete deletes a conversation
func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}

	if err := h.store.Delete(r.Context(), id, user.ID); err != nil {
		if err == pgx.ErrNoRows {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
			return
		}
		slog.Error("delete conversation failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete conversation")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// HandleListModels lists available models from the sidecar
func (h *Handler) HandleListModels(w http.ResponseWriter, r *http.Request) {
	if h.providerClient == nil {
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{"models": []interface{}{}})
		return
	}

	models, err := h.providerClient.ListModels(r.Context())
	if err != nil {
		slog.Warn("list models failed (sidecar may be down)", "error", err)
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{"models": []interface{}{}})
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"models": models})
}
