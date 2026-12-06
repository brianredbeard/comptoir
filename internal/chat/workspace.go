package chat

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
)

// MoveToWorkspaceRequest sets the workspace for a conversation
type MoveToWorkspaceRequest struct {
	WorkspaceID string `json:"workspace_id"`
}

// HandleMoveToWorkspace moves a conversation to a workspace
func (h *Handler) HandleMoveToWorkspace(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid conversation ID")
		return
	}

	// Check manage permission on the conversation
	allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
		ResourceType: "conversation",
		ResourceID:   convID.String(),
		Permission:   "manage",
		SubjectType:  "user",
		SubjectID:    user.ID.String(),
	})
	if err != nil || !allowed {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}

	var req MoveToWorkspaceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	wsID, err := uuid.Parse(req.WorkspaceID)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid workspace_id")
		return
	}

	// Authorization: a move attaches the conversation to a new tenant. The caller
	// must be able to view the target workspace; otherwise they could place a
	// conversation in any tenant and (via the RAG path) read its documents.
	if h.checker == nil {
		api.WriteError(w, http.StatusServiceUnavailable, "AUTHZ_UNAVAILABLE", "authorization unavailable")
		return
	}
	allowed, err = h.checker.Check(r.Context(), rebac.CheckRequest{
		ResourceType: "workspace",
		ResourceID:   wsID.String(),
		Permission:   "view",
		SubjectType:  "user",
		SubjectID:    user.ID.String(),
	})
	if err != nil || !allowed {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "workspace not found")
		return
	}

	// Capture the previous workspace so the old grant can be revoked atomically
	// after the move. Moving a conversation must not leave the old workspace with
	// access to it.
	existing, err := h.store.GetByID(r.Context(), convID)
	if err != nil || existing == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "conversation not found")
		return
	}
	oldWorkspace := existing.WorkspaceID

	// Update workspace_id in DB
	if err := h.store.SetWorkspace(r.Context(), convID, &wsID); err != nil {
		slog.Error("move conversation to workspace failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to move conversation")
		return
	}

	// Write authz relationship: conversation belongs to workspace. If the write
	// fails, restore the DB value so the database and ReBAC state do not diverge.
	if err := h.checker.WriteRelationships(r.Context(), []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "conversation",
			ResourceID:   convID.String(),
			Relation:     "workspace",
			SubjectType:  "workspace",
			SubjectID:    wsID.String(),
		},
	}); err != nil {
		slog.Error("move conversation: authz write failed", "error", err, "workspace_id", wsID)
		if rbErr := h.store.SetWorkspace(r.Context(), convID, oldWorkspace); rbErr != nil {
			slog.Error("move conversation: rollback failed", "error", rbErr)
		}
		api.WriteError(w, http.StatusServiceUnavailable, "SPICEDB_UNAVAILABLE", "failed to update permissions")
		return
	}

	// Revoke the previous workspace grant. A failure here is security-relevant
	// (old tenant keeps access), so surface it after attempting the move.
	if oldWorkspace != nil && *oldWorkspace != wsID {
		if err := h.checker.WriteRelationships(r.Context(), []rebac.RelationshipUpdate{
			{
				Operation:    rebac.RelationshipDelete,
				ResourceType: "conversation",
				ResourceID:   convID.String(),
				Relation:     "workspace",
				SubjectType:  "workspace",
				SubjectID:    oldWorkspace.String(),
			},
		}); err != nil {
			slog.Error("move conversation: failed to revoke old workspace", "error", err, "old_workspace_id", oldWorkspace)
			api.WriteError(w, http.StatusServiceUnavailable, "SPICEDB_UNAVAILABLE", "failed to revoke previous workspace access")
			return
		}
	}

	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "moved"})
}
