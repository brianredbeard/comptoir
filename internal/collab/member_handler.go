package collab

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/redhat/chatplatform/internal/admin"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
)

// WorkspaceMember represents a member with role
type WorkspaceMember struct {
	UserID      string `json:"user_id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"` // owner, admin, editor, viewer
}

// HandleListMembers returns workspace members with their roles from SpiceDB
func (h *Handler) HandleListMembers(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID := chi.URLParam(r, "id")

	// Check user has view permission
	if h.checker != nil {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "workspace",
			ResourceID:   wsID,
			Permission:   "view",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "workspace not found")
			return
		}

		// Query each role type and collect members
		// This is a simplified implementation — production would use ReadRelationships
		// For now, return owner only (user creating the workspace)
		// TODO: Full implementation requires ReadRelationships to iterate all relations
	}

	// Stub: return empty for now. Full member listing requires SpiceDB ReadRelationships iteration
	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"members": []WorkspaceMember{}})
}

// HandleRemoveMember removes a member from a workspace
func (h *Handler) HandleRemoveMember(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID := chi.URLParam(r, "id")
	userID := chi.URLParam(r, "userId")

	// Check caller has admin or owner permission
	if h.checker != nil {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "workspace",
			ResourceID:   wsID,
			Permission:   "manage",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "admin or owner permission required")
			return
		}

		// Remove all roles for this user
		for _, role := range []string{"admin", "editor", "viewer"} {
			h.checker.WriteRelationships(r.Context(), []rebac.RelationshipUpdate{
				{
					Operation:    rebac.RelationshipDelete,
					ResourceType: "workspace",
					ResourceID:   wsID,
					Relation:     role,
					SubjectType:  "user",
					SubjectID:    userID,
				},
			})
		}
	}

	w.WriteHeader(http.StatusNoContent)
}

// HandleSearchUsers searches for users by email (global endpoint)
func HandleSearchUsers(w http.ResponseWriter, r *http.Request, userStore *admin.UserStore) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	query := r.URL.Query().Get("email")
	if query == "" {
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{"users": []interface{}{}})
		return
	}

	limit := 10
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	users, err := userStore.SearchByEmail(r.Context(), query, limit)
	if err != nil {
		slog.Error("search users failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "search failed")
		return
	}

	// Return minimal user info
	results := make([]map[string]string, len(users))
	for i, u := range users {
		results[i] = map[string]string{
			"id":           u.ID.String(),
			"email":        u.Email,
			"display_name": u.DisplayName,
		}
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"users": results})
}
