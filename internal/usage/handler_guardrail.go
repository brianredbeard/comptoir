package usage

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
)

// HandleCreateGuardrail creates a new guardrail for a workspace.
func (h *Handler) HandleCreateGuardrail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.UserFromContext(ctx)
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing user context")
		return
	}

	var req struct {
		WorkspaceID string          `json:"workspace_id"`
		Name        string          `json:"name"`
		Description string          `json:"description"`
		RuleType    string          `json:"rule_type"`
		Config      json.RawMessage `json:"config"`
		Action      string          `json:"action"`
		Priority    int             `json:"priority"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	if req.Name == "" {
		api.WriteError(w, http.StatusBadRequest, "INVALID_NAME", "name is required")
		return
	}

	wsID, err := uuid.Parse(req.WorkspaceID)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "workspace_id must be a valid UUID")
		return
	}

	if !ValidRuleTypes[req.RuleType] {
		api.WriteError(w, http.StatusBadRequest, "INVALID_RULE_TYPE", "rule_type must be one of: content_filter, topic_restriction, token_limit, injection_detection")
		return
	}

	if req.Action == "" {
		req.Action = "block"
	} else if !ValidActions[req.Action] {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ACTION", "action must be one of: block, warn, log")
		return
	}

	if req.Config == nil || len(req.Config) == 0 {
		api.WriteError(w, http.StatusBadRequest, "INVALID_CONFIG", "config is required")
		return
	}

	if h.guardrailStore == nil {
		api.WriteError(w, http.StatusServiceUnavailable, "GUARDRAILS_DISABLED", "guardrail management not configured")
		return
	}

	g := &Guardrail{
		WorkspaceID: wsID,
		Name:        req.Name,
		Description: req.Description,
		RuleType:    req.RuleType,
		Config:      req.Config,
		Action:      req.Action,
		Priority:    req.Priority,
		Enabled:     true,
	}

	// Seed SpiceDB tuples first (fail-closed)
	if h.checker != nil {
		if err := h.seedGuardrailTuples(ctx, g.ID, wsID); err != nil {
			slog.Error("failed to seed guardrail tuples", "error", err)
			api.WriteError(w, http.StatusInternalServerError, "REBAC_SYNC_FAILED", "failed to create authorization tuples")
			return
		}
	}

	if err := h.guardrailStore.Create(ctx, g); err != nil {
		slog.Error("create guardrail failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create guardrail")
		return
	}

	// Re-seed with actual ID (Create sets g.ID via RETURNING)
	if h.checker != nil {
		h.seedGuardrailTuples(ctx, g.ID, wsID)
	}

	audit.LogEventWithDetail(ctx, user.ID.String(), "user", "admin.guardrail.create", "guardrail", g.ID.String(), map[string]any{
		"workspace_id": wsID.String(),
		"name":         req.Name,
		"rule_type":    req.RuleType,
	})

	api.WriteJSON(w, http.StatusCreated, g)
}

// HandleListGuardrails lists guardrails for a workspace.
func (h *Handler) HandleListGuardrails(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.UserFromContext(ctx)
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing user context")
		return
	}

	wsIDStr := r.URL.Query().Get("workspace_id")
	if wsIDStr == "" {
		api.WriteError(w, http.StatusBadRequest, "MISSING_WORKSPACE_ID", "workspace_id query parameter required")
		return
	}
	wsID, err := uuid.Parse(wsIDStr)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace_id")
		return
	}

	if h.guardrailStore == nil {
		api.WriteError(w, http.StatusServiceUnavailable, "GUARDRAILS_DISABLED", "guardrails not configured")
		return
	}

	guardrails, err := h.guardrailStore.List(ctx, wsID)
	if err != nil {
		slog.Error("list guardrails failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list guardrails")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"guardrails": guardrails})
}

// HandleUpdateGuardrail updates an existing guardrail.
func (h *Handler) HandleUpdateGuardrail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.UserFromContext(ctx)
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing user context")
		return
	}

	guardrailID, err := uuid.Parse(chi.URLParam(r, "guardrailId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid guardrail ID")
		return
	}

	if h.guardrailStore == nil {
		api.WriteError(w, http.StatusServiceUnavailable, "GUARDRAILS_DISABLED", "guardrails not configured")
		return
	}

	var req struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		RuleType    string          `json:"rule_type"`
		Config      json.RawMessage `json:"config"`
		Action      string          `json:"action"`
		Priority    int             `json:"priority"`
		Enabled     *bool           `json:"enabled"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Fetch existing
	existing, err := h.guardrailStore.Get(ctx, guardrailID)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "guardrail not found")
		return
	}

	// Apply updates
	if req.Name != "" {
		existing.Name = req.Name
	}
	if req.Description != "" {
		existing.Description = req.Description
	}
	if req.RuleType != "" {
		if !ValidRuleTypes[req.RuleType] {
			api.WriteError(w, http.StatusBadRequest, "INVALID_RULE_TYPE", "invalid rule_type")
			return
		}
		existing.RuleType = req.RuleType
	}
	if req.Config != nil {
		existing.Config = req.Config
	}
	if req.Action != "" {
		if !ValidActions[req.Action] {
			api.WriteError(w, http.StatusBadRequest, "INVALID_ACTION", "invalid action")
			return
		}
		existing.Action = req.Action
	}
	if req.Priority != 0 {
		existing.Priority = req.Priority
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}

	if err := h.guardrailStore.Update(ctx, existing); err != nil {
		slog.Error("update guardrail failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update guardrail")
		return
	}

	audit.LogEventWithDetail(ctx, user.ID.String(), "user", "admin.guardrail.update", "guardrail", guardrailID.String(), nil)

	api.WriteJSON(w, http.StatusOK, existing)
}

// HandleDeleteGuardrail deletes a guardrail.
func (h *Handler) HandleDeleteGuardrail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.UserFromContext(ctx)
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing user context")
		return
	}

	guardrailID, err := uuid.Parse(chi.URLParam(r, "guardrailId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid guardrail ID")
		return
	}

	if h.guardrailStore == nil {
		api.WriteError(w, http.StatusServiceUnavailable, "GUARDRAILS_DISABLED", "guardrails not configured")
		return
	}

	// Delete SpiceDB tuples first (fail-closed)
	if h.checker != nil {
		if err := h.deleteGuardrailTuples(ctx, guardrailID); err != nil {
			slog.Error("failed to delete guardrail tuples", "error", err, "guardrail_id", guardrailID)
			api.WriteError(w, http.StatusInternalServerError, "REBAC_DELETE_FAILED", "failed to delete authorization tuples")
			return
		}
	}

	if err := h.guardrailStore.Delete(ctx, guardrailID); err != nil {
		slog.Error("delete guardrail failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete guardrail")
		return
	}

	audit.LogEventWithDetail(ctx, user.ID.String(), "user", "admin.guardrail.delete", "guardrail", guardrailID.String(), nil)

	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// seedGuardrailTuples writes SpiceDB tuples for a guardrail resource.
func (h *Handler) seedGuardrailTuples(ctx context.Context, guardrailID, workspaceID uuid.UUID) error {
	// Only the workspace relation is written. guardrail#manage resolves via
	// `workspace->manage` on this tuple, so no admin tuple is needed — and an
	// admin@workspace tuple is invalid anyway (the admin relation only permits
	// user | service_account | team#member, not workspace subjects).
	updates := []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "guardrail",
			ResourceID:   guardrailID.String(),
			Relation:     "workspace",
			SubjectType:  "workspace",
			SubjectID:    workspaceID.String(),
		},
	}
	return h.checker.WriteRelationships(ctx, updates)
}

// deleteGuardrailTuples deletes all SpiceDB tuples for a guardrail resource.
func (h *Handler) deleteGuardrailTuples(ctx context.Context, guardrailID uuid.UUID) error {
	rels, err := h.checker.ReadRelationships(ctx, rebac.ReadRelationshipsRequest{
		ResourceType: "guardrail",
		ResourceID:   guardrailID.String(),
		Relation:     "",
	})
	if err != nil {
		return fmt.Errorf("read guardrail tuples: %w", err)
	}
	if len(rels) == 0 {
		return nil
	}
	var deletes []rebac.RelationshipUpdate
	for _, rel := range rels {
		deletes = append(deletes, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipDelete,
			ResourceType: rel.ResourceType,
			ResourceID:   rel.ResourceID,
			Relation:     rel.Relation,
			SubjectType:  rel.SubjectType,
			SubjectID:    rel.SubjectID,
		})
	}
	return h.checker.WriteRelationships(ctx, deletes)
}
