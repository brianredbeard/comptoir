package chat

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/platform/llm"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// ModelLister retrieves enabled models for the model picker
type ModelLister interface {
	ListEnabledModels(ctx context.Context) ([]*EnabledModelResponse, error)
}

// EnabledModelResponse represents a model for the model picker endpoint
type EnabledModelResponse struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
}

// ConversationStoreInterface defines conversation store methods
type ConversationStoreInterface interface {
	Create(ctx context.Context, conv *models.Conversation) error
	GetByID(ctx context.Context, id uuid.UUID) (*models.Conversation, error)
	GetByIDs(ctx context.Context, ids []uuid.UUID) ([]*models.Conversation, error)
	List(ctx context.Context, ownerID uuid.UUID, cursor *uuid.UUID, limit int) ([]*models.Conversation, error)
	UpdateModelID(ctx context.Context, id uuid.UUID, modelID string) error
	UpdateTitle(ctx context.Context, id uuid.UUID, title string) error
	Fork(ctx context.Context, sourceID uuid.UUID, newOwnerID uuid.UUID, fromMessageID *uuid.UUID) (*models.Conversation, int, error)
	SetWorkspace(ctx context.Context, convID uuid.UUID, workspaceID *uuid.UUID) error
	DeleteByID(ctx context.Context, id uuid.UUID) error
}

// Handler handles conversation endpoints
type Handler struct {
	store       ConversationStoreInterface
	registry    *llm.ProviderRegistry
	checker     rebac.Checker
	modelLister ModelLister
}

// NewHandler creates a new chat handler
func NewHandler(store ConversationStoreInterface, registry *llm.ProviderRegistry, checker rebac.Checker, modelLister ModelLister) *Handler {
	return &Handler{store: store, registry: registry, checker: checker, modelLister: modelLister}
}

// CreateConversationRequest is the request body for creating a conversation
type CreateConversationRequest struct {
	Title        string          `json:"title"`
	WorkspaceID  *string         `json:"workspace_id,omitempty"`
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

	var workspaceID *uuid.UUID
	if req.WorkspaceID != nil && *req.WorkspaceID != "" {
		parsed, err := uuid.Parse(*req.WorkspaceID)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace_id")
			return
		}
		workspaceID = &parsed
	}

	// A conversation may only be created inside a workspace the caller can see.
	// Without this check a caller could file a conversation into an arbitrary
	// tenant and then use the conversation-scoped RAG path against its documents.
	if workspaceID != nil {
		if h.checker == nil {
			api.WriteError(w, http.StatusServiceUnavailable, "AUTHZ_UNAVAILABLE", "authorization unavailable")
			return
		}
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "workspace",
			ResourceID:   workspaceID.String(),
			Permission:   "view",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "workspace not found")
			return
		}
	}

	conv := &models.Conversation{
		OwnerID:      user.ID,
		WorkspaceID:  workspaceID,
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

	// Write owner and, when scoped, workspace relationships to the authz provider.
	updates := []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "conversation",
			ResourceID:   conv.ID.String(),
			Relation:     "owner",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		},
	}
	if workspaceID != nil {
		updates = append(updates, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "conversation",
			ResourceID:   conv.ID.String(),
			Relation:     "workspace",
			SubjectType:  "workspace",
			SubjectID:    workspaceID.String(),
		})
	}
	if err := h.checker.WriteRelationships(r.Context(), updates); err != nil {
		// Authz write failed — delete the DB record to prevent orphan
		slog.Error("authz write failed, rolling back DB insert", "error", err)
		h.store.DeleteByID(r.Context(), conv.ID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to set permissions")
		return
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

	// Authorization check before DB access
	allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
		ResourceType: "conversation",
		ResourceID:   id.String(),
		Permission:   "view",
		SubjectType:  "user",
		SubjectID:    user.ID.String(),
	})
	if err != nil {
		slog.Error("authz check failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "permission check failed")
		return
	}
	if !allowed {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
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

	// Use authz LookupResources with server-side pagination
	result, err := h.checker.LookupResources(r.Context(), rebac.LookupRequest{
		ResourceType: "conversation",
		Permission:   "view",
		SubjectType:  "user",
		SubjectID:    user.ID.String(),
		Limit:        limit,
	})
	if err != nil {
		slog.Error("authz lookup failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list conversations")
		return
	}

	// Empty result signals "no authz filtering" — use DB owner_id query
	if len(result.ResourceIDs) == 0 {
		convs, err := h.store.List(r.Context(), user.ID, nil, int(limit))
		if err != nil {
			slog.Error("list conversations failed", "error", err)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list conversations")
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{"conversations": convs})
		return
	}

	// SpiceDB returned specific resource IDs — fetch those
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

	// Authorization check — need manage permission to delete
	allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
		ResourceType: "conversation",
		ResourceID:   id.String(),
		Permission:   "manage",
		SubjectType:  "user",
		SubjectID:    user.ID.String(),
	})
	if err != nil {
		slog.Error("authz check failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "permission check failed")
		return
	}
	if !allowed {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}

	if err := h.store.DeleteByID(r.Context(), id); err != nil {
		slog.Error("delete conversation failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete conversation")
		return
	}

	// Remove authz relationships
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

	audit.LogEvent(r.Context(), user.ID.String(), "user", "conversation.delete", "conversation", id.String())
	w.WriteHeader(http.StatusNoContent)
}

// HandleRenameConversation updates the conversation title
func (h *Handler) HandleRenameConversation(w http.ResponseWriter, r *http.Request) {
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

	var body struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Title == "" {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "title is required")
		return
	}

	// Authorization check — need edit permission
	allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
		ResourceType: "conversation",
		ResourceID:   id.String(),
		Permission:   "edit",
		SubjectType:  "user",
		SubjectID:    user.ID.String(),
	})
	if err != nil || !allowed {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}

	if err := h.store.UpdateTitle(r.Context(), id, body.Title); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update title")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]string{"title": body.Title})
}

// HandleForkConversation creates a new conversation with copied messages
func (h *Handler) HandleForkConversation(w http.ResponseWriter, r *http.Request) {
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

	var body struct {
		FromMessageID *string `json:"from_message_id"`
	}
	json.NewDecoder(r.Body).Decode(&body)

	// Authorization check — need view permission on source
	allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
		ResourceType: "conversation",
		ResourceID:   id.String(),
		Permission:   "view",
		SubjectType:  "user",
		SubjectID:    user.ID.String(),
	})
	if err != nil || !allowed {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}

	var fromMsgID *uuid.UUID
	if body.FromMessageID != nil && *body.FromMessageID != "" {
		parsed, err := uuid.Parse(*body.FromMessageID)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, "INVALID_MESSAGE_ID", "invalid from_message_id")
			return
		}
		fromMsgID = &parsed
	}

	forkedConv, messageCount, err := h.store.Fork(r.Context(), id, user.ID, fromMsgID)
	if err != nil {
		slog.Error("fork conversation failed", "error", err, "source_id", id)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to fork conversation")
		return
	}

	// Write owner (and inherited workspace) relationships for the new conversation.
	updates := []rebac.RelationshipUpdate{{
		Operation:    rebac.RelationshipCreate,
		ResourceType: "conversation",
		ResourceID:   forkedConv.ID.String(),
		Relation:     "owner",
		SubjectType:  "user",
		SubjectID:    user.ID.String(),
	}}
	// Inherit the workspace only if the caller can see it. A conversation-only
	// viewer must not be able to inject their fork into a workspace they do not
	// belong to (or gain workspace-member visibility of their own fork).
	if forkedConv.WorkspaceID != nil {
		allowed, checkErr := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "workspace",
			ResourceID:   forkedConv.WorkspaceID.String(),
			Permission:   "view",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if checkErr != nil || !allowed {
			if err := h.store.SetWorkspace(r.Context(), forkedConv.ID, nil); err != nil {
				slog.Error("fork: clear unauthorized workspace failed", "error", err)
			}
			forkedConv.WorkspaceID = nil
		}
	}
	if forkedConv.WorkspaceID != nil {
		updates = append(updates, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "conversation",
			ResourceID:   forkedConv.ID.String(),
			Relation:     "workspace",
			SubjectType:  "workspace",
			SubjectID:    forkedConv.WorkspaceID.String(),
		})
	}
	if err := h.checker.WriteRelationships(r.Context(), updates); err != nil {
		slog.Error("authz write failed for forked conversation", "error", err)
		h.store.DeleteByID(r.Context(), forkedConv.ID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to set permissions")
		return
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "conversation.fork", "conversation", forkedConv.ID.String())
	api.WriteJSON(w, http.StatusCreated, map[string]interface{}{
		"conversation":  forkedConv,
		"message_count": messageCount,
		"source_id":     id.String(),
	})
}

// HandleUpdateModel updates the model for a conversation
func (h *Handler) HandleUpdateModel(w http.ResponseWriter, r *http.Request) {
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

	var body struct {
		ModelID string `json:"model_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ModelID == "" {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "model_id is required")
		return
	}

	// Authorization check — need edit permission (mirrors HandleRename). Without
	// this, any authenticated user could change another user's conversation model.
	allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
		ResourceType: "conversation",
		ResourceID:   id.String(),
		Permission:   "edit",
		SubjectType:  "user",
		SubjectID:    user.ID.String(),
	})
	if err != nil || !allowed {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}

	if err := h.store.UpdateModelID(r.Context(), id, body.ModelID); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update model")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]string{"model_id": body.ModelID})
}

// HandleListModels returns enabled models from the provider_models allowlist
func (h *Handler) HandleListModels(w http.ResponseWriter, r *http.Request) {
	if h.modelLister == nil {
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{"models": []interface{}{}})
		return
	}

	enabled, err := h.modelLister.ListEnabledModels(r.Context())
	if err != nil {
		slog.Warn("list enabled models failed", "error", err)
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{"models": []interface{}{}})
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"models": enabled})
}
