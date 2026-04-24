package prompts

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// StoreInterface defines prompt store methods
type StoreInterface interface {
	Create(ctx context.Context, pt *models.PromptTemplate) error
	GetByID(ctx context.Context, id uuid.UUID) (*models.PromptTemplate, error)
	List(ctx context.Context, wsID *uuid.UUID) ([]*models.PromptTemplate, error)
	Delete(ctx context.Context, id uuid.UUID) error
	Update(ctx context.Context, id uuid.UUID, pt *models.PromptTemplate) error
	ListCommands(ctx context.Context, workspaceID *uuid.UUID) ([]*models.PromptTemplate, error)
}

type Handler struct {
	store   StoreInterface
	checker rebac.Checker
}

func NewHandler(store StoreInterface) *Handler {
	return &Handler{store: store}
}

func (h *Handler) WithChecker(checker rebac.Checker) *Handler {
	h.checker = checker
	return h
}

func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	var pt models.PromptTemplate
	if err := json.NewDecoder(r.Body).Decode(&pt); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Require workspace_id when checker is present
	if h.checker != nil {
		if pt.WorkspaceID == nil {
			api.WriteError(w, http.StatusBadRequest, "MISSING_WORKSPACE_ID", "workspace_id is required")
			return
		}

		// Check workspace:use_prompts permission
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType: "workspace",
			ResourceID:   pt.WorkspaceID.String(),
			Permission:   "use_prompts",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	if user := auth.UserFromContext(r.Context()); user != nil {
		pt.CreatedBy = &user.ID
	}
	pt.Version = 1

	// Default empty variables if not provided
	if len(pt.Variables) == 0 {
		pt.Variables = []byte("[]")
	}

	// Auto-generate command if not provided
	if pt.Command == nil || *pt.Command == "" {
		cmd := generateCommand(pt.Name)
		pt.Command = &cmd
	}

	// Validate command
	if err := validateCommand(*pt.Command); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_COMMAND", err.Error())
		return
	}

	// Validate variables
	if _, err := ParseAndValidateVariables(pt.Variables); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_VARIABLES", err.Error())
		return
	}

	if err := h.store.Create(r.Context(), &pt); err != nil {
		slog.Error("create prompt failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create prompt")
		return
	}

	api.WriteJSON(w, http.StatusCreated, pt)
}

func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	// Auth gate when checker present
	if h.checker != nil {
		if auth.PrincipalFromContext(r.Context()) == nil {
			api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
			return
		}
	}

	var wsID *uuid.UUID
	if ws := r.URL.Query().Get("workspace_id"); ws != "" {
		workspaceID, err := uuid.Parse(ws)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace_id format")
			return
		}
		wsID = &workspaceID

		// Require workspace:view permission when filtering by workspace
		if h.checker != nil {
			if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
				ResourceType:  "workspace",
				ResourceID:    workspaceID.String(),
				Permission:    "view",
				RequiredScope: "workspace:read",
			}); err != nil {
				api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
				return
			}
		}
	} else if h.checker != nil {
		// Require workspace_id when checker is present
		api.WriteError(w, http.StatusBadRequest, "WORKSPACE_ID_REQUIRED", "workspace_id query parameter is required")
		return
	}

	pts, err := h.store.List(r.Context(), wsID)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list prompts")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"prompts": pts})
}

func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	// Auth gate when checker present
	if h.checker != nil {
		if auth.PrincipalFromContext(r.Context()) == nil {
			api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
			return
		}
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid prompt ID")
		return
	}
	pt, err := h.store.GetByID(r.Context(), id)
	if err != nil || pt == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "prompt not found")
		return
	}

	// Check workspace:view permission when workspace is set
	if h.checker != nil && pt.WorkspaceID != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType: "workspace",
			ResourceID:   pt.WorkspaceID.String(),
			Permission:   "view",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	api.WriteJSON(w, http.StatusOK, pt)
}

func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	// Auth gate
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid prompt ID")
		return
	}

	// Fetch prompt to get workspace_id and verify existence
	pt, err := h.store.GetByID(r.Context(), id)
	if err != nil || pt == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "prompt not found")
		return
	}

	// Check workspace:edit permission when workspace is set
	if h.checker != nil && pt.WorkspaceID != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType: "workspace",
			ResourceID:   pt.WorkspaceID.String(),
			Permission:   "edit",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	if err := h.store.Delete(r.Context(), id); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete prompt")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) HandleUpdate(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid prompt ID")
		return
	}

	// Fetch existing prompt to get workspace_id
	existing, err := h.store.GetByID(r.Context(), id)
	if err != nil || existing == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "prompt not found")
		return
	}

	// Check workspace:edit permission when workspace is set
	if h.checker != nil && existing.WorkspaceID != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType: "workspace",
			ResourceID:   existing.WorkspaceID.String(),
			Permission:   "edit",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	var pt models.PromptTemplate
	if err := json.NewDecoder(r.Body).Decode(&pt); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Validate command if provided
	if pt.Command != nil && *pt.Command != "" {
		if err := validateCommand(*pt.Command); err != nil {
			api.WriteError(w, http.StatusBadRequest, "INVALID_COMMAND", err.Error())
			return
		}
	}

	// Validate variables
	if _, err := ParseAndValidateVariables(pt.Variables); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_VARIABLES", err.Error())
		return
	}

	if err := h.store.Update(r.Context(), id, &pt); err != nil {
		slog.Error("update prompt failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update prompt")
		return
	}

	api.WriteJSON(w, http.StatusOK, pt)
}

func (h *Handler) HandleListCommands(w http.ResponseWriter, r *http.Request) {
	// Auth gate when checker present
	if h.checker != nil {
		if auth.PrincipalFromContext(r.Context()) == nil {
			api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
			return
		}
	}

	var wsID *uuid.UUID
	if h.checker != nil {
		// Require workspace_id when checker is present
		ws := r.URL.Query().Get("workspace_id")
		if ws == "" {
			api.WriteError(w, http.StatusBadRequest, "WORKSPACE_ID_REQUIRED", "workspace_id query parameter is required")
			return
		}
		workspaceID, err := uuid.Parse(ws)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace_id format")
			return
		}

		// Check workspace:view permission
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType: "workspace",
			ResourceID:   workspaceID.String(),
			Permission:   "view",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}

		wsID = &workspaceID
	}

	pts, err := h.store.ListCommands(r.Context(), wsID)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list commands")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"prompts": pts})
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Post("/prompts", h.HandleCreate)
	r.Get("/prompts", h.HandleList)
	r.Get("/prompts/commands", h.HandleListCommands)
	r.Get("/prompts/{id}", h.HandleGet)
	r.Put("/prompts/{id}", h.HandleUpdate)
	r.Delete("/prompts/{id}", h.HandleDelete)
}
