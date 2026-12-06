package collab

import (
	"context"
	"encoding/json"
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
	"github.com/redhat/chatplatform/pkg/models"
)

// StoreInterface defines workspace store methods
type StoreInterface interface {
	Create(ctx context.Context, ws *models.Workspace) error
	GetByID(ctx context.Context, id uuid.UUID) (*models.Workspace, error)
	GetByIDs(ctx context.Context, ids []uuid.UUID) ([]*models.Workspace, error)
	GetPersonalWorkspace(ctx context.Context, userID uuid.UUID) (*models.Workspace, error)
	Delete(ctx context.Context, id uuid.UUID) error
	Update(ctx context.Context, id uuid.UUID, name, description string, costCenter *string) error
}

type Handler struct {
	store     StoreInterface
	checker   rebac.Checker
	userStore *admin.UserStore
}

func NewHandler(store StoreInterface, checker rebac.Checker, userStore *admin.UserStore) *Handler {
	return &Handler{store: store, checker: checker, userStore: userStore}
}

func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	var ws models.Workspace
	if err := json.NewDecoder(r.Body).Decode(&ws); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Ownership is server-derived. Never trust a body-supplied owner_id: a
	// service account has no user row, and accepting the field would let it
	// forge DB ownership attribution.
	if user := auth.UserFromContext(r.Context()); user != nil {
		ws.OwnerID = &user.ID
	} else {
		ws.OwnerID = nil
	}

	if err := h.store.Create(r.Context(), &ws); err != nil {
		slog.Error("create workspace failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create workspace")
		return
	}

	// Write owner relationship - derive subject from principal
	if h.checker != nil {
		subjectType := string(principal.PrincipalType)
		subjectID := principal.PrincipalID
		if principal.PrincipalType == auth.PrincipalUser && principal.UserID != nil {
			subjectID = principal.UserID.String()
		}

		if err := h.checker.WriteRelationships(r.Context(), []rebac.RelationshipUpdate{
			{Operation: rebac.RelationshipCreate, ResourceType: "workspace", ResourceID: ws.ID.String(), Relation: "owner", SubjectType: subjectType, SubjectID: subjectID},
		}); err != nil {
			slog.Error("workspace owner relationship write failed, rolling back", "workspace_id", ws.ID, "error", err)
			if delErr := h.store.Delete(r.Context(), ws.ID); delErr != nil {
				slog.Error("failed to roll back workspace after relationship error", "workspace_id", ws.ID, "error", delErr)
			}
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to set workspace ownership")
			return
		}
	}

	api.WriteJSON(w, http.StatusCreated, ws)
}

func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	if h.checker != nil {
		// Derive subject from principal for LookupResources
		subjectType := string(principal.PrincipalType)
		subjectID := principal.PrincipalID
		if principal.PrincipalType == auth.PrincipalUser && principal.UserID != nil {
			subjectID = principal.UserID.String()
		} else if principal.PrincipalType == auth.PrincipalServiceAccount && principal.KeycloakClientID != nil {
			subjectID = *principal.KeycloakClientID
		}

		result, err := h.checker.LookupResources(r.Context(), rebac.LookupRequest{
			ResourceType: "workspace", Permission: "view", SubjectType: subjectType, SubjectID: subjectID, Limit: 50,
		})
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "permission lookup failed")
			return
		}
		ids := make([]uuid.UUID, 0, len(result.ResourceIDs))
		for _, id := range result.ResourceIDs {
			if uid, err := uuid.Parse(id); err == nil {
				ids = append(ids, uid)
			}
		}
		wss, err := h.store.GetByIDs(r.Context(), ids)
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list workspaces")
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]interface{}{"workspaces": wss})
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"workspaces": []interface{}{}})
}

func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid workspace ID")
		return
	}

	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    id.String(),
			Permission:    "view",
			RequiredScope: "workspace:read",
		}); err != nil {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "workspace not found")
			return
		}
	}

	ws, err := h.store.GetByID(r.Context(), id)
	if err != nil || ws == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "workspace not found")
		return
	}
	api.WriteJSON(w, http.StatusOK, ws)
}

func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid workspace ID")
		return
	}

	// Require manage permission to delete a workspace
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    id.String(),
			Permission:    "manage",
			RequiredScope: "workspace:write",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "manage permission required")
			return
		}
	}

	// Capture conversation memberships before the DB detaches them, then delete
	// the workspace and all of its authorization tuples. Deleting a workspace is
	// an access-revocation operation: stale tuples would leave former members
	// with view/manage over detached conversations, documents, and integrations.
	var conversationIDs []uuid.UUID
	if cleanup, ok := h.store.(interface {
		ListConversationIDs(context.Context, uuid.UUID) ([]uuid.UUID, error)
	}); ok {
		conversationIDs, err = cleanup.ListConversationIDs(r.Context(), id)
		if err != nil {
			slog.Error("workspace delete: list conversations failed", "error", err, "workspace_id", id)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete workspace")
			return
		}
	}

	if err := h.store.Delete(r.Context(), id); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete workspace")
		return
	}

	if h.checker != nil {
		rels, err := h.checker.ReadRelationships(r.Context(), rebac.ReadRelationshipsRequest{
			ResourceType: "workspace",
			ResourceID:   id.String(),
		})
		if err != nil {
			slog.Error("workspace delete: read authz tuples failed", "error", err, "workspace_id", id)
			api.WriteError(w, http.StatusServiceUnavailable, "SPICEDB_UNAVAILABLE", "failed to revoke workspace permissions")
			return
		}
		updates := make([]rebac.RelationshipUpdate, 0, len(rels)+len(conversationIDs))
		for _, rel := range rels {
			updates = append(updates, rebac.RelationshipUpdate{
				Operation:    rebac.RelationshipDelete,
				ResourceType: rel.ResourceType,
				ResourceID:   rel.ResourceID,
				Relation:     rel.Relation,
				SubjectType:  rel.SubjectType,
				SubjectID:    rel.SubjectID,
			})
		}
		for _, convID := range conversationIDs {
			updates = append(updates, rebac.RelationshipUpdate{
				Operation:    rebac.RelationshipDelete,
				ResourceType: "conversation",
				ResourceID:   convID.String(),
				Relation:     "workspace",
				SubjectType:  "workspace",
				SubjectID:    id.String(),
			})
		}
		if len(updates) > 0 {
			if err := h.checker.WriteRelationships(r.Context(), updates); err != nil {
				slog.Error("workspace delete: revoke authz tuples failed", "error", err, "workspace_id", id)
				api.WriteError(w, http.StatusServiceUnavailable, "SPICEDB_UNAVAILABLE", "failed to revoke workspace permissions")
				return
			}
		}
	}

	actorType, actorID := auth.ActorInfo(r.Context())
	appAudit.LogEvent(r.Context(), actorID, actorType, "workspace.delete", "workspace", id.String())

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) HandleUpdate(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid workspace ID")
		return
	}

	var req struct {
		Name        string  `json:"name"`
		Description string  `json:"description"`
		CostCenter  *string `json:"cost_center"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Check user has manage permission
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    id.String(),
			Permission:    "manage",
			RequiredScope: "workspace:write",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "manage permission required")
			return
		}
	}

	if err := h.store.Update(r.Context(), id, req.Name, req.Description, req.CostCenter); err != nil {
		slog.Error("update workspace failed", "error", err, "workspace_id", id)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update workspace")
		return
	}

	actorType, actorID := auth.ActorInfo(r.Context())
	appAudit.LogEventWithDetail(r.Context(), actorID, actorType, "workspace.update", "workspace", id.String(), map[string]any{
		"name":        req.Name,
		"description": req.Description,
		"cost_center": req.CostCenter,
	})

	ws, _ := h.store.GetByID(r.Context(), id)
	api.WriteJSON(w, http.StatusOK, ws)
}

type AddMemberRequest struct {
	UserID      string `json:"user_id"`      // UUID for users, client ID for service accounts
	Role        string `json:"role"`         // viewer, editor, admin
	SubjectType string `json:"subject_type"` // "user" or "service_account" (defaults to "user")
}

func (h *Handler) HandleAddMember(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid workspace ID")
		return
	}

	var req AddMemberRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Validate role
	validRoles := map[string]bool{"viewer": true, "editor": true, "admin": true}
	if !validRoles[req.Role] {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ROLE", "role must be viewer, editor, or admin")
		return
	}

	// Default to user subject type for backward compatibility
	subjectType := req.SubjectType
	if subjectType == "" {
		subjectType = "user"
	}

	// Validate subject type
	validSubjectTypes := map[string]bool{"user": true, "service_account": true}
	if !validSubjectTypes[subjectType] {
		api.WriteError(w, http.StatusBadRequest, "INVALID_SUBJECT_TYPE", "subject_type must be user or service_account")
		return
	}

	// Require manage permission to add members
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    wsID.String(),
			Permission:    "manage",
			RequiredScope: "workspace:write",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "manage permission required")
			return
		}

		// Surface the SpiceDB write result: a silently-dropped grant would leave
		// the UI showing a member who has no access (and vice-versa for TM-024).
		if err := h.checker.WriteRelationships(r.Context(), []rebac.RelationshipUpdate{
			{Operation: rebac.RelationshipCreate, ResourceType: "workspace", ResourceID: wsID.String(), Relation: req.Role, SubjectType: subjectType, SubjectID: req.UserID},
		}); err != nil {
			slog.Error("grant workspace membership failed", "error", err, "workspace_id", wsID, "subject", req.UserID, "role", req.Role)
			api.WriteError(w, http.StatusServiceUnavailable, "SPICEDB_UNAVAILABLE", "failed to grant membership")
			return
		}

		// Audit the privilege grant so it can be attributed after the fact (TM-017).
		actorType, actorID := auth.ActorInfo(r.Context())
		appAudit.LogEventWithDetail(r.Context(), actorID, actorType, "workspace.member.add", "workspace", wsID.String(), map[string]any{
			"subject_type": subjectType,
			"subject_id":   req.UserID,
			"role":         req.Role,
		})
	}

	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "member added"})
}

func (h *Handler) RegisterRoutes(r chi.Router, userStore *admin.UserStore) {
	r.Post("/workspaces", h.HandleCreate)
	r.Get("/workspaces", h.HandleList)
	r.Get("/workspaces/{id}", h.HandleGet)
	r.Put("/workspaces/{id}", h.HandleUpdate)
	r.Delete("/workspaces/{id}", h.HandleDelete)
	r.Get("/workspaces/{id}/members", h.HandleListMembers)
	r.Post("/workspaces/{id}/members", h.HandleAddMember)
	r.Delete("/workspaces/{id}/members/{userId}", h.HandleRemoveMember)
	r.Get("/users/search", func(w http.ResponseWriter, r *http.Request) {
		HandleSearchUsers(w, r, userStore)
	})
}
