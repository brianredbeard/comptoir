package chat

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/platform/provider"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// Handler handles conversation endpoints
type Handler struct {
	store          *Store
	providerClient *provider.Client
	checker        rebac.Checker
}

// NewHandler creates a new chat handler
func NewHandler(store *Store, providerClient *provider.Client, checker rebac.Checker) *Handler {
	return &Handler{store: store, providerClient: providerClient, checker: checker}
}

// CreateConversationRequest is the request body for creating a conversation
type CreateConversationRequest struct {
	Title        string          `json:"title"`
	ModelID      string          `json:"model_id"`
	SystemPrompt string          `json:"system_prompt,omitempty"`
	Metadata     json.RawMessage `json:"metadata,omitempty"`
}

// HandleCreate creates a new conversation with transactional DB+SpiceDB write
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

	// Create in DB
	if err := h.store.Create(r.Context(), conv); err != nil {
		slog.Error("create conversation failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create conversation")
		return
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "conversation.create", "conversation", conv.ID.String())

	// Write owner relationship to SpiceDB
	if h.checker != nil {
		if err := h.checker.WriteRelationships(r.Context(), []rebac.RelationshipUpdate{
			{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "conversation",
				ResourceID:   conv.ID.String(),
				Relation:     "owner",
				SubjectType:  "user",
				SubjectID:    user.ID.String(),
			},
		}); err != nil {
			// SpiceDB write failed — delete the DB record to prevent orphan
			slog.Error("SpiceDB write failed, rolling back DB insert", "error", err)
			h.store.DeleteByID(r.Context(), conv.ID)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to set permissions")
			return
		}
	}

	api.WriteJSON(w, http.StatusCreated, conv)
}

// HandleGet retrieves a conversation by ID after ReBAC check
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

	// ReBAC check before DB access
	if h.checker != nil {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "conversation",
			ResourceID:   id.String(),
			Permission:   "view",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil {
			slog.Error("ReBAC check failed", "error", err)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "permission check failed")
			return
		}
		if !allowed {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
			return
		}
	}

	conv, err := h.store.GetByID(r.Context(), id)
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

// HandleList lists conversations accessible to the authenticated user via ReBAC
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	limit := int32(50)

	if h.checker != nil {
		// Use SpiceDB LookupResources with server-side pagination
		result, err := h.checker.LookupResources(r.Context(), rebac.LookupRequest{
			ResourceType: "conversation",
			Permission:   "view",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
			Limit:        limit,
		})
		if err != nil {
			slog.Error("ReBAC lookup failed", "error", err)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list conversations")
			return
		}

		if len(result.ResourceIDs) == 0 {
			api.WriteJSON(w, http.StatusOK, map[string]interface{}{"conversations": []interface{}{}})
			return
		}

		// Convert string IDs to UUIDs
		ids := make([]uuid.UUID, 0, len(result.ResourceIDs))
		for _, idStr := range result.ResourceIDs {
			if id, err := uuid.Parse(idStr); err == nil {
				ids = append(ids, id)
			}
		}

		convs, err := h.store.GetByIDs(r.Context(), ids)
		if err != nil {
			slog.Error("get conversations by IDs failed", "error", err)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list conversations")
			return
		}

		api.WriteJSON(w, http.StatusOK, map[string]interface{}{"conversations": convs})
		return
	}

	// Fallback: no ReBAC — use owner_id filter (Phase 1 behavior)
	convs, err := h.store.List(r.Context(), user.ID, nil, int(limit))
	if err != nil {
		slog.Error("list conversations failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list conversations")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"conversations": convs})
}

// HandleDelete deletes a conversation after ReBAC manage check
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

	// ReBAC check — need manage permission to delete
	if h.checker != nil {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "conversation",
			ResourceID:   id.String(),
			Permission:   "manage",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil {
			slog.Error("ReBAC check failed", "error", err)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "permission check failed")
			return
		}
		if !allowed {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
			return
		}
	}

	if err := h.store.DeleteByID(r.Context(), id); err != nil {
		slog.Error("delete conversation failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete conversation")
		return
	}

	// Remove SpiceDB relationships
	if h.checker != nil {
		h.checker.WriteRelationships(r.Context(), []rebac.RelationshipUpdate{
			{
				Operation:    rebac.RelationshipDelete,
				ResourceType: "conversation",
				ResourceID:   id.String(),
				Relation:     "owner",
				SubjectType:  "user",
				SubjectID:    user.ID.String(),
			},
		})
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "conversation.delete", "conversation", id.String())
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
