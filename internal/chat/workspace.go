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
	if h.checker != nil {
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

	// Update workspace_id in DB
	if err := h.store.SetWorkspace(r.Context(), convID, &wsID); err != nil {
		slog.Error("move conversation to workspace failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to move conversation")
		return
	}

	// Write SpiceDB relationship: conversation belongs to workspace
	if h.checker != nil {
		h.checker.WriteRelationships(r.Context(), []rebac.RelationshipUpdate{
			{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "conversation",
				ResourceID:   convID.String(),
				Relation:     "workspace",
				SubjectType:  "workspace",
				SubjectID:    wsID.String(),
			},
		})
	}

	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "moved"})
}
