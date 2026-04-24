package agents

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

func (h *Handler) HandleCreateRun(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	// Check run_agents permission on workspace
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType:  "workspace",
			ResourceID:    wsID.String(),
			Permission:    "run_agents",
			RequiredScope: "agents:write",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	var req struct {
		InstallID uuid.UUID `json:"install_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// InitiatedBy is nil for service accounts (no local user row)
	var initiatedBy *uuid.UUID
	if user := auth.UserFromContext(r.Context()); user != nil {
		initiatedBy = &user.ID
	}

	run := &models.AgentRun{
		WorkspaceID:        wsID,
		InstallID:          &req.InstallID,
		Status:             "pending",
		TriggerType:        "manual",
		InitiatedBy:        initiatedBy,
		BillingWorkspaceID: wsID,
	}

	if err := h.store.CreateRun(r.Context(), run); err != nil {
		slog.Error("create run failed", "error", err, "workspace_id", wsID)
		if errors.Is(err, ErrNotFound) {
			api.WriteError(w, http.StatusNotFound, "INSTALL_NOT_FOUND", "install not found or does not belong to workspace")
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create run")
		return
	}

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "agent_run.create", "agent_run", run.ID.String())

	api.WriteJSON(w, http.StatusCreated, run)
}

func (h *Handler) HandleListRuns(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	// Check view permission on workspace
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

	// Parse optional query params
	var installID *uuid.UUID
	if installIDStr := r.URL.Query().Get("install_id"); installIDStr != "" {
		parsed, err := uuid.Parse(installIDStr)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, "INVALID_INSTALL_ID", "invalid install_id query parameter")
			return
		}
		installID = &parsed
	}

	status := r.URL.Query().Get("status")

	runs, err := h.store.ListRunsByWorkspace(r.Context(), wsID, installID, status)
	if err != nil {
		slog.Error("list runs failed", "error", err, "workspace_id", wsID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list runs")
		return
	}

	api.WriteJSON(w, http.StatusOK, runs)
}

func (h *Handler) HandleGetRun(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	runID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid run ID")
		return
	}

	// Check view permission on workspace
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

	run, err := h.store.GetRun(r.Context(), wsID, runID)
	if err != nil {
		slog.Error("get run failed", "error", err, "run_id", runID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to get run")
		return
	}
	if run == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "run not found")
		return
	}

	api.WriteJSON(w, http.StatusOK, run)
}

func (h *Handler) HandleStartRun(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	runID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid run ID")
		return
	}

	// Check manage permission on workspace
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

	if err := h.store.StartRun(r.Context(), wsID, runID); err != nil {
		slog.Error("start run failed", "error", err, "run_id", runID)
		if errors.Is(err, ErrInvalidState) {
			api.WriteError(w, http.StatusConflict, "INVALID_STATE", "run is not in pending state")
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to start run")
		return
	}

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "agent_run.start", "agent_run", runID.String())

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) HandleCompleteRun(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	runID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid run ID")
		return
	}

	// Check manage permission on workspace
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
		Artifacts json.RawMessage `json:"artifacts"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	if err := h.store.CompleteRun(r.Context(), wsID, runID, req.Artifacts); err != nil {
		slog.Error("complete run failed", "error", err, "run_id", runID)
		if errors.Is(err, ErrInvalidState) {
			api.WriteError(w, http.StatusConflict, "INVALID_STATE", "run is not in running state")
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to complete run")
		return
	}

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "agent_run.complete", "agent_run", runID.String())

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) HandleFailRun(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	runID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid run ID")
		return
	}

	// Check manage permission on workspace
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
		ErrorMessage string `json:"error_message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	if err := h.store.FailRun(r.Context(), wsID, runID, req.ErrorMessage); err != nil {
		slog.Error("fail run failed", "error", err, "run_id", runID)
		if errors.Is(err, ErrInvalidState) {
			api.WriteError(w, http.StatusConflict, "INVALID_STATE", "run is not in running state")
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to fail run")
		return
	}

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "agent_run.fail", "agent_run", runID.String())

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) HandleCancelRun(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	runID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid run ID")
		return
	}

	// Check manage permission on workspace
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

	if err := h.store.CancelRun(r.Context(), wsID, runID); err != nil {
		slog.Error("cancel run failed", "error", err, "run_id", runID)
		if errors.Is(err, ErrInvalidState) {
			api.WriteError(w, http.StatusConflict, "INVALID_STATE", "run is not in pending or running state")
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to cancel run")
		return
	}

	// Notify engine to cancel the execution context (if running)
	if h.cancelNotifier != nil {
		h.cancelNotifier.CancelRun(runID)
	}

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "agent_run.cancel", "agent_run", runID.String())

	w.WriteHeader(http.StatusNoContent)
}
