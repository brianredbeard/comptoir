package agents

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

func (h *Handler) HandleCreateSchedule(w http.ResponseWriter, r *http.Request) {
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

	// Check manage permission on workspace
	if h.checker != nil {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "workspace",
			ResourceID:   wsID.String(),
			Permission:   "manage",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "manage permission required on workspace")
			return
		}
	}

	var req struct {
		InstallID   uuid.UUID       `json:"install_id"`
		Name        string          `json:"name"`
		CronExpr    string          `json:"cron_expr"`
		Timezone    string          `json:"timezone"`
		InputParams json.RawMessage `json:"input_params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Default timezone if not provided
	if req.Timezone == "" {
		req.Timezone = "UTC"
	}

	schedule := &models.AgentSchedule{
		WorkspaceID: wsID,
		InstallID:   req.InstallID,
		Name:        req.Name,
		CronExpr:    req.CronExpr,
		Timezone:    req.Timezone,
		Enabled:     true,
		InputParams: req.InputParams,
		CreatedBy:   user.ID,
	}

	if err := h.store.CreateSchedule(r.Context(), schedule); err != nil {
		slog.Error("create schedule failed", "error", err, "workspace_id", wsID)
		if errors.Is(err, ErrNotFound) {
			api.WriteError(w, http.StatusNotFound, "INSTALL_NOT_FOUND", "install not found or does not belong to workspace")
			return
		}
		// Return helpful message for cron validation errors
		if containsAny(err.Error(), []string{"cron", "parse"}) {
			api.WriteError(w, http.StatusBadRequest, "INVALID_CRON", err.Error())
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create schedule")
		return
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "agent_schedule.create", "agent_schedule", schedule.ID.String())

	api.WriteJSON(w, http.StatusCreated, schedule)
}

func (h *Handler) HandleListSchedules(w http.ResponseWriter, r *http.Request) {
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

	// Check view permission on workspace
	if h.checker != nil {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "workspace",
			ResourceID:   wsID.String(),
			Permission:   "view",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "view permission required on workspace")
			return
		}
	}

	// Parse optional install_id filter
	var installID *uuid.UUID
	if installIDStr := r.URL.Query().Get("install_id"); installIDStr != "" {
		parsed, err := uuid.Parse(installIDStr)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, "INVALID_INSTALL_ID", "invalid install_id query parameter")
			return
		}
		installID = &parsed
	}

	schedules, err := h.store.ListSchedulesByWorkspace(r.Context(), wsID, installID)
	if err != nil {
		slog.Error("list schedules failed", "error", err, "workspace_id", wsID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list schedules")
		return
	}

	api.WriteJSON(w, http.StatusOK, schedules)
}

func (h *Handler) HandleGetSchedule(w http.ResponseWriter, r *http.Request) {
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

	schedID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid schedule ID")
		return
	}

	// Check view permission on workspace
	if h.checker != nil {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "workspace",
			ResourceID:   wsID.String(),
			Permission:   "view",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "view permission required on workspace")
			return
		}
	}

	schedule, err := h.store.GetSchedule(r.Context(), wsID, schedID)
	if err != nil {
		slog.Error("get schedule failed", "error", err, "schedule_id", schedID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to get schedule")
		return
	}
	if schedule == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "schedule not found")
		return
	}

	api.WriteJSON(w, http.StatusOK, schedule)
}

func (h *Handler) HandleUpdateSchedule(w http.ResponseWriter, r *http.Request) {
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

	schedID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid schedule ID")
		return
	}

	// Check manage permission on workspace
	if h.checker != nil {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "workspace",
			ResourceID:   wsID.String(),
			Permission:   "manage",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "manage permission required on workspace")
			return
		}
	}

	var req struct {
		Name        string          `json:"name"`
		CronExpr    string          `json:"cron_expr"`
		Timezone    string          `json:"timezone"`
		InputParams json.RawMessage `json:"input_params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	if err := h.store.UpdateSchedule(r.Context(), wsID, schedID, req.Name, req.CronExpr, req.Timezone, req.InputParams); err != nil {
		slog.Error("update schedule failed", "error", err, "schedule_id", schedID)
		if errors.Is(err, ErrNotFound) {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "schedule not found")
			return
		}
		// Return helpful message for cron validation errors
		if containsAny(err.Error(), []string{"cron", "parse"}) {
			api.WriteError(w, http.StatusBadRequest, "INVALID_CRON", err.Error())
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update schedule")
		return
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "agent_schedule.update", "agent_schedule", schedID.String())

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) HandleDeleteSchedule(w http.ResponseWriter, r *http.Request) {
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

	schedID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid schedule ID")
		return
	}

	// Check manage permission on workspace
	if h.checker != nil {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "workspace",
			ResourceID:   wsID.String(),
			Permission:   "manage",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "manage permission required on workspace")
			return
		}
	}

	if err := h.store.DeleteSchedule(r.Context(), wsID, schedID); err != nil {
		slog.Error("delete schedule failed", "error", err, "schedule_id", schedID)
		if errors.Is(err, ErrNotFound) {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "schedule not found")
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete schedule")
		return
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "agent_schedule.delete", "agent_schedule", schedID.String())

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) HandleEnableSchedule(w http.ResponseWriter, r *http.Request) {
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

	schedID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid schedule ID")
		return
	}

	// Check manage permission on workspace
	if h.checker != nil {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "workspace",
			ResourceID:   wsID.String(),
			Permission:   "manage",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "manage permission required on workspace")
			return
		}
	}

	if err := h.store.EnableSchedule(r.Context(), wsID, schedID); err != nil {
		slog.Error("enable schedule failed", "error", err, "schedule_id", schedID)
		if errors.Is(err, ErrNotFound) {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "schedule not found")
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to enable schedule")
		return
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "agent_schedule.enable", "agent_schedule", schedID.String())

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) HandleDisableSchedule(w http.ResponseWriter, r *http.Request) {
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

	schedID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid schedule ID")
		return
	}

	// Check manage permission on workspace
	if h.checker != nil {
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "workspace",
			ResourceID:   wsID.String(),
			Permission:   "manage",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "manage permission required on workspace")
			return
		}
	}

	if err := h.store.DisableSchedule(r.Context(), wsID, schedID); err != nil {
		slog.Error("disable schedule failed", "error", err, "schedule_id", schedID)
		if errors.Is(err, ErrNotFound) {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "schedule not found")
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to disable schedule")
		return
	}

	audit.LogEvent(r.Context(), user.ID.String(), "user", "agent_schedule.disable", "agent_schedule", schedID.String())

	w.WriteHeader(http.StatusNoContent)
}

// containsAny returns true if s contains any of the substrings
func containsAny(s string, substrs []string) bool {
	for _, substr := range substrs {
		if len(s) >= len(substr) {
			for i := 0; i <= len(s)-len(substr); i++ {
				if s[i:i+len(substr)] == substr {
					return true
				}
			}
		}
	}
	return false
}
