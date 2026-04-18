package collab

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/admin"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

type Handler struct {
	store   *Store
	checker rebac.Checker
}

func NewHandler(store *Store, checker rebac.Checker) *Handler {
	return &Handler{store: store, checker: checker}
}

func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	var ws models.Workspace
	if err := json.NewDecoder(r.Body).Decode(&ws); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}
	ws.OwnerID = user.ID

	if err := h.store.Create(r.Context(), &ws); err != nil {
		slog.Error("create workspace failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create workspace")
		return
	}

	if h.checker != nil {
		h.checker.WriteRelationships(r.Context(), []rebac.RelationshipUpdate{
			{Operation: rebac.RelationshipCreate, ResourceType: "workspace", ResourceID: ws.ID.String(), Relation: "owner", SubjectType: "user", SubjectID: user.ID.String()},
		})
	}

	api.WriteJSON(w, http.StatusCreated, ws)
}

func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	if h.checker != nil {
		result, err := h.checker.LookupResources(r.Context(), rebac.LookupRequest{
			ResourceType: "workspace", Permission: "view", SubjectType: "user", SubjectID: user.ID.String(), Limit: 50,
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
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid workspace ID")
		return
	}
	ws, err := h.store.GetByID(r.Context(), id)
	if err != nil || ws == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "workspace not found")
		return
	}
	api.WriteJSON(w, http.StatusOK, ws)
}

func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid workspace ID")
		return
	}
	if err := h.store.Delete(r.Context(), id); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete workspace")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type AddMemberRequest struct {
	UserID string `json:"user_id"`
	Role   string `json:"role"` // viewer, editor, admin
}

func (h *Handler) HandleAddMember(w http.ResponseWriter, r *http.Request) {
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

	if h.checker != nil {
		h.checker.WriteRelationships(r.Context(), []rebac.RelationshipUpdate{
			{Operation: rebac.RelationshipCreate, ResourceType: "workspace", ResourceID: wsID.String(), Relation: req.Role, SubjectType: "user", SubjectID: req.UserID},
		})
	}

	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "member added"})
}

func (h *Handler) RegisterRoutes(r chi.Router, userStore *admin.UserStore) {
	r.Post("/workspaces", h.HandleCreate)
	r.Get("/workspaces", h.HandleList)
	r.Get("/workspaces/{id}", h.HandleGet)
	r.Delete("/workspaces/{id}", h.HandleDelete)
	r.Get("/workspaces/{id}/members", h.HandleListMembers)
	r.Post("/workspaces/{id}/members", h.HandleAddMember)
	r.Delete("/workspaces/{id}/members/{userId}", h.HandleRemoveMember)
	r.Get("/users/search", func(w http.ResponseWriter, r *http.Request) {
		HandleSearchUsers(w, r, userStore)
	})
}
