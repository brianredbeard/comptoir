package collab

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/admin"
	appAudit "github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz"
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
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    wsID,
			Permission:    "view",
			RequiredScope: "workspace:read",
		}); err != nil {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "workspace not found")
			return
		}
	}

	// If checker is nil, return owner only (graceful degradation)
	if h.checker == nil {
		ws, err := h.store.GetByID(r.Context(), uuid.MustParse(wsID))
		if err != nil || ws == nil {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "workspace not found")
			return
		}
		if h.userStore != nil && ws.OwnerID != nil {
			users, _ := h.userStore.GetByIDs(r.Context(), []uuid.UUID{*ws.OwnerID})
			if u, ok := users[*ws.OwnerID]; ok {
				members := []WorkspaceMember{{
					UserID:      ws.OwnerID.String(),
					Email:       u.Email,
					DisplayName: u.DisplayName,
					Role:        "owner",
				}}
				api.WriteJSON(w, http.StatusOK, map[string]interface{}{"members": members})
				return
			}
		}
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{"members": []WorkspaceMember{}})
		return
	}

	// Query all relationships on this workspace
	relationships, err := h.checker.ReadRelationships(r.Context(), rebac.ReadRelationshipsRequest{
		ResourceType: "workspace",
		ResourceID:   wsID,
	})
	if err != nil {
		slog.Error("read relationships failed", "error", err, "workspace_id", wsID)
		api.WriteError(w, http.StatusServiceUnavailable, "SPICEDB_UNAVAILABLE", "permission service unavailable")
		return
	}

	// If no relationships found, return owner only
	if len(relationships) == 0 {
		ws, err := h.store.GetByID(r.Context(), uuid.MustParse(wsID))
		if err != nil || ws == nil {
			api.WriteJSON(w, http.StatusOK, map[string]interface{}{"members": []WorkspaceMember{}})
			return
		}
		if h.userStore != nil && ws.OwnerID != nil {
			users, _ := h.userStore.GetByIDs(r.Context(), []uuid.UUID{*ws.OwnerID})
			if u, ok := users[*ws.OwnerID]; ok {
				members := []WorkspaceMember{{
					UserID:      ws.OwnerID.String(),
					Email:       u.Email,
					DisplayName: u.DisplayName,
					Role:        "owner",
				}}
				api.WriteJSON(w, http.StatusOK, map[string]interface{}{"members": members})
				return
			}
		}
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{"members": []WorkspaceMember{}})
		return
	}

	// Collect unique user IDs and build role map
	userIDs := make(map[uuid.UUID][]string) // userID -> []roles
	for _, rel := range relationships {
		// Filter to user subjects only (skip team#member for now)
		if rel.SubjectType != "user" {
			slog.Debug("skipping non-user subject", "subject_type", rel.SubjectType, "subject_id", rel.SubjectID)
			continue
		}
		uid, err := uuid.Parse(rel.SubjectID)
		if err != nil {
			continue
		}
		userIDs[uid] = append(userIDs[uid], rel.Relation)
	}

	// Batch fetch user profiles
	ids := make([]uuid.UUID, 0, len(userIDs))
	for uid := range userIDs {
		ids = append(ids, uid)
	}

	var members []WorkspaceMember
	if h.userStore != nil && len(ids) > 0 {
		users, err := h.userStore.GetByIDs(r.Context(), ids)
		if err != nil {
			slog.Error("get users failed", "error", err)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to fetch user data")
			return
		}

		// Build member list with primary role per user
		for uid, roles := range userIDs {
			u, ok := users[uid]
			if !ok {
				continue
			}
			// Pick highest priority role
			role := primaryRole(roles)
			members = append(members, WorkspaceMember{
				UserID:      uid.String(),
				Email:       u.Email,
				DisplayName: u.DisplayName,
				Role:        role,
			})
		}
	}

	// Sort by role priority
	sortMembersByRole(members)

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"members": members})
}

// primaryRole returns the highest priority role from a list
func primaryRole(roles []string) string {
	priority := map[string]int{"owner": 4, "admin": 3, "editor": 2, "viewer": 1}
	best := ""
	bestPriority := 0
	for _, role := range roles {
		if p := priority[role]; p > bestPriority {
			best = role
			bestPriority = p
		}
	}
	return best
}

// sortMembersByRole sorts members by role priority (owner > admin > editor > viewer)
func sortMembersByRole(members []WorkspaceMember) {
	priority := map[string]int{"owner": 4, "admin": 3, "editor": 2, "viewer": 1}
	// Simple bubble sort since member lists are typically small
	for i := 0; i < len(members)-1; i++ {
		for j := i + 1; j < len(members); j++ {
			if priority[members[i].Role] < priority[members[j].Role] {
				members[i], members[j] = members[j], members[i]
			}
		}
	}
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

	// Get subject type from query parameter (defaults to "user" for backward compatibility)
	subjectType := r.URL.Query().Get("subject_type")
	if subjectType == "" {
		subjectType = "user"
	}

	// Validate subject type
	validSubjectTypes := map[string]bool{"user": true, "service_account": true}
	if !validSubjectTypes[subjectType] {
		api.WriteError(w, http.StatusBadRequest, "INVALID_SUBJECT_TYPE", "subject_type must be user or service_account")
		return
	}

	// Check caller has admin or owner permission
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    wsID,
			Permission:    "manage",
			RequiredScope: "workspace:write",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "admin or owner permission required")
			return
		}

		// Remove all roles for this subject (user or service account). If ANY
		// delete fails we must not report success — the member could silently
		// retain access while the UI shows them removed (TM-024).
		var writeErr error
		for _, role := range []string{"admin", "editor", "viewer"} {
			if err := h.checker.WriteRelationships(r.Context(), []rebac.RelationshipUpdate{
				{
					Operation:    rebac.RelationshipDelete,
					ResourceType: "workspace",
					ResourceID:   wsID,
					Relation:     role,
					SubjectType:  subjectType,
					SubjectID:    userID,
				},
			}); err != nil {
				slog.Error("remove workspace membership failed", "error", err, "workspace_id", wsID, "subject", userID, "role", role)
				writeErr = err
			}
		}
		if writeErr != nil {
			api.WriteError(w, http.StatusServiceUnavailable, "SPICEDB_UNAVAILABLE", "failed to remove member; access may persist — retry")
			return
		}

		// Audit the revocation (TM-017).
		actorType, actorID := auth.ActorInfo(r.Context())
		appAudit.LogEventWithDetail(r.Context(), actorID, actorType, "workspace.member.remove", "workspace", wsID, map[string]any{
			"subject_type": subjectType,
			"subject_id":   userID,
		})
	}

	w.WriteHeader(http.StatusNoContent)
}

// HandleSearchUsers resolves a user by their EXACT email for the invite flow.
// It deliberately does not do substring matching: an authenticated user could
// otherwise iterate substrings to harvest the whole directory's emails and names
// (TM-003). Only a caller who already knows the full email gets a single match,
// and every lookup is audited.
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

	match, err := userStore.FindActiveByEmail(r.Context(), query)
	if err != nil {
		slog.Error("user lookup failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "search failed")
		return
	}

	// Audit the lookup so directory probing is attributable (TM-003). The query
	// itself is not logged verbatim to avoid recording third-party emails.
	actorType, actorID := auth.ActorInfo(r.Context())
	appAudit.LogEventWithDetail(r.Context(), actorID, actorType, "user.search", "user", "", map[string]any{
		"matched": match != nil,
	})

	results := []map[string]string{}
	if match != nil {
		results = append(results, map[string]string{
			"id":           match.ID.String(),
			"email":        match.Email,
			"display_name": match.DisplayName,
		})
	}
	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"users": results})
}
