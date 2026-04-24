package agents

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

func (h *Handler) HandleCreateInterface(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	// Check manage permission
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    wsID.String(),
			Permission:    "manage",
			RequiredScope: "agents:write",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	var req struct {
		BlueprintVersionID string          `json:"blueprint_version_id"`
		Slug               string          `json:"slug"`
		Name               string          `json:"name"`
		Description        string          `json:"description"`
		InvocationMode     string          `json:"invocation_mode"`
		ExposurePolicy     string          `json:"exposure_policy"`
		AuthPolicy         json.RawMessage `json:"auth_policy"`
		InputSchema        json.RawMessage `json:"input_schema"`
		OutputSchema       json.RawMessage `json:"output_schema"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Validate slug
	if !slugPattern.MatchString(req.Slug) {
		api.WriteError(w, http.StatusBadRequest, "INVALID_SLUG", "slug must be lowercase alphanumeric with hyphens, 3-63 chars")
		return
	}

	versionID, err := uuid.Parse(req.BlueprintVersionID)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_VERSION_ID", "invalid blueprint version ID")
		return
	}

	// Validate blueprint version exists and belongs to workspace
	version, err := h.store.GetVersionByID(r.Context(), versionID)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to verify version")
		return
	}
	if version == nil {
		api.WriteError(w, http.StatusNotFound, "VERSION_NOT_FOUND", "blueprint version not found")
		return
	}

	// Verify the blueprint belongs to the workspace
	bp, err := h.store.GetBlueprint(r.Context(), wsID, version.BlueprintID)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to verify blueprint ownership")
		return
	}
	if bp == nil {
		api.WriteError(w, http.StatusForbidden, "WORKSPACE_MISMATCH", "blueprint version does not belong to this workspace")
		return
	}

	// Validate enums
	validModes := map[string]bool{"sync": true, "async": true, "stream": true}
	validExposures := map[string]bool{"workspace": true, "org": true, "public": true}

	status := "draft"
	if req.InvocationMode != "" && !validModes[req.InvocationMode] {
		api.WriteError(w, http.StatusBadRequest, "INVALID_INVOCATION_MODE", "invocation_mode must be sync, async, or stream")
		return
	}
	if req.ExposurePolicy != "" && !validExposures[req.ExposurePolicy] {
		api.WriteError(w, http.StatusBadRequest, "INVALID_EXPOSURE_POLICY", "exposure_policy must be workspace, org, or public")
		return
	}

	invocationMode := req.InvocationMode
	if invocationMode == "" {
		invocationMode = "sync"
	}
	exposurePolicy := req.ExposurePolicy
	if exposurePolicy == "" {
		exposurePolicy = "workspace"
	}

	iface := &models.WorkspaceInterface{
		WorkspaceID:        wsID,
		BlueprintVersionID: versionID,
		Slug:               req.Slug,
		Name:               req.Name,
		Description:        req.Description,
		Status:             status,
		InvocationMode:     invocationMode,
		AuthPolicy:         req.AuthPolicy,
		ExposurePolicy:     exposurePolicy,
		InputSchema:        req.InputSchema,
		OutputSchema:       req.OutputSchema,
	}

	if err := h.store.CreateInterface(r.Context(), iface); err != nil {
		slog.Error("create interface failed", "error", err, "workspace_id", wsID)
		// Check for unique constraint violations
		if pgErr, ok := err.(*pgconn.PgError); ok && pgErr.Code == "23505" {
			if pgErr.ConstraintName == "unique_blueprint_version_interface" {
				api.WriteError(w, http.StatusConflict, "VERSION_HAS_INTERFACE", "blueprint version already has an interface")
			} else {
				api.WriteError(w, http.StatusConflict, "SLUG_EXISTS", "interface with this slug already exists in workspace")
			}
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create interface")
		return
	}

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "workspace_interface.create", "workspace_interface", iface.ID.String())

	// Re-read with JOIN data
	fullIface, _ := h.store.GetInterface(r.Context(), wsID, iface.ID)
	if fullIface == nil {
		fullIface = iface
	}

	api.WriteJSON(w, http.StatusCreated, fullIface)
}

func (h *Handler) HandleListInterfaces(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	// Check view permission
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    wsID.String(),
			Permission:    "view",
			RequiredScope: "agents:read",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	interfaces, err := h.store.ListInterfacesByWorkspace(r.Context(), wsID)
	if err != nil {
		slog.Error("list interfaces failed", "error", err, "workspace_id", wsID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list interfaces")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"interfaces": interfaces})
}

func (h *Handler) HandleGetInterface(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	ifaceID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid interface ID")
		return
	}

	// Check view permission
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    wsID.String(),
			Permission:    "view",
			RequiredScope: "agents:read",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	iface, err := h.store.GetInterface(r.Context(), wsID, ifaceID)
	if err != nil || iface == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "interface not found")
		return
	}

	api.WriteJSON(w, http.StatusOK, iface)
}

func (h *Handler) HandleUpdateInterface(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	ifaceID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid interface ID")
		return
	}

	// Check manage permission
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    wsID.String(),
			Permission:    "manage",
			RequiredScope: "agents:write",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	// Read current interface first for partial update
	current, err := h.store.GetInterface(r.Context(), wsID, ifaceID)
	if err != nil {
		slog.Error("get interface for update failed", "error", err, "interface_id", ifaceID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to retrieve interface")
		return
	}
	if current == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "interface not found")
		return
	}

	var req struct {
		Name           string          `json:"name"`
		Description    string          `json:"description"`
		Status         string          `json:"status"`
		InvocationMode string          `json:"invocation_mode"`
		ExposurePolicy string          `json:"exposure_policy"`
		AuthPolicy     json.RawMessage `json:"auth_policy"`
		InputSchema    json.RawMessage `json:"input_schema"`
		OutputSchema   json.RawMessage `json:"output_schema"`
		A2AOverrides   json.RawMessage `json:"a2a_overrides"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Merge with current (partial update)
	if req.Name != "" {
		current.Name = req.Name
	}
	if req.Description != "" {
		current.Description = req.Description
	}
	if req.Status != "" {
		current.Status = req.Status
	}
	if req.InvocationMode != "" {
		current.InvocationMode = req.InvocationMode
	}
	if req.ExposurePolicy != "" {
		current.ExposurePolicy = req.ExposurePolicy
	}
	if len(req.AuthPolicy) > 0 {
		current.AuthPolicy = req.AuthPolicy
	}
	if len(req.InputSchema) > 0 {
		current.InputSchema = req.InputSchema
	}
	if len(req.OutputSchema) > 0 {
		current.OutputSchema = req.OutputSchema
	}
	if len(req.A2AOverrides) > 0 {
		current.A2AOverrides = req.A2AOverrides
	}

	// Validate enums
	validStatuses := map[string]bool{"draft": true, "active": true, "deprecated": true}
	validModes := map[string]bool{"sync": true, "async": true, "stream": true}
	validExposures := map[string]bool{"workspace": true, "org": true, "public": true}

	if !validStatuses[current.Status] {
		api.WriteError(w, http.StatusBadRequest, "INVALID_STATUS", "status must be draft, active, or deprecated")
		return
	}
	if !validModes[current.InvocationMode] {
		api.WriteError(w, http.StatusBadRequest, "INVALID_INVOCATION_MODE", "invocation_mode must be sync, async, or stream")
		return
	}
	if !validExposures[current.ExposurePolicy] {
		api.WriteError(w, http.StatusBadRequest, "INVALID_EXPOSURE_POLICY", "exposure_policy must be workspace, org, or public")
		return
	}

	if err := h.store.UpdateInterface(r.Context(), wsID, ifaceID, current.Name, current.Description, current.Status, current.InvocationMode, current.ExposurePolicy, current.AuthPolicy, current.InputSchema, current.OutputSchema, current.A2AOverrides); err != nil {
		slog.Error("update interface failed", "error", err, "interface_id", ifaceID)
		if err.Error() == "interface not found or access denied" {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "interface not found")
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update interface")
		return
	}

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "workspace_interface.update", "workspace_interface", ifaceID.String())

	iface, _ := h.store.GetInterface(r.Context(), wsID, ifaceID)
	api.WriteJSON(w, http.StatusOK, iface)
}

func (h *Handler) HandleDeleteInterface(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	ifaceID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid interface ID")
		return
	}

	// Check manage permission
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    wsID.String(),
			Permission:    "manage",
			RequiredScope: "agents:write",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	if err := h.store.DeleteInterface(r.Context(), wsID, ifaceID); err != nil {
		slog.Error("delete interface failed", "error", err, "interface_id", ifaceID)
		if err.Error() == "interface not found or access denied" {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "interface not found")
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete interface")
		return
	}

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "workspace_interface.delete", "workspace_interface", ifaceID.String())

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) HandleCatalog(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	// Get all workspaces principal has view access to
	var userWorkspaceIDs []uuid.UUID
	if h.checker != nil {
		subjectType := string(principal.PrincipalType)
		subjectID := principal.PrincipalID
		if principal.PrincipalType == auth.PrincipalUser && principal.UserID != nil {
			subjectID = principal.UserID.String()
		} else if principal.PrincipalType == auth.PrincipalServiceAccount && principal.KeycloakClientID != nil {
			subjectID = *principal.KeycloakClientID
		}

		result, err := h.checker.LookupResources(r.Context(), rebac.LookupRequest{
			ResourceType: "workspace",
			Permission:   "view",
			SubjectType:  subjectType,
			SubjectID:    subjectID,
			Limit:        100,
		})
		if err == nil {
			for _, idStr := range result.ResourceIDs {
				if id, err := uuid.Parse(idStr); err == nil {
					userWorkspaceIDs = append(userWorkspaceIDs, id)
				}
			}
		}
	}

	interfaces, err := h.store.ListCatalogInterfaces(r.Context(), userWorkspaceIDs)
	if err != nil {
		slog.Error("catalog list failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list catalog")
		return
	}

	// Apply optional query param filters
	statusFilter := r.URL.Query().Get("status")
	exposureFilter := r.URL.Query().Get("exposure")
	workspaceFilter := r.URL.Query().Get("workspace")

	filtered := interfaces
	if statusFilter != "" || exposureFilter != "" || workspaceFilter != "" {
		filtered = make([]*models.WorkspaceInterface, 0)
		for _, iface := range interfaces {
			match := true
			if statusFilter != "" && iface.Status != statusFilter {
				match = false
			}
			if exposureFilter != "" && iface.ExposurePolicy != exposureFilter {
				match = false
			}
			if workspaceFilter != "" && iface.WorkspaceID.String() != workspaceFilter {
				match = false
			}
			if match {
				filtered = append(filtered, iface)
			}
		}
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"interfaces": filtered})
}
