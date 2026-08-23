package usage

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
)

// HandleCreateGatewayKey creates a new workspace-scoped gateway key.
// Authorized via workspace#manage (workspace admins can create keys).
func (h *Handler) HandleCreateGatewayKey(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.UserFromContext(ctx)
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing user context")
		return
	}

	var req struct {
		WorkspaceID string     `json:"workspace_id"`
		Name        string     `json:"name"`
		Description string     `json:"description"`
		Scopes      []string   `json:"scopes,omitempty"`
		ExpiresAt   *time.Time `json:"expires_at,omitempty"`
		// ServiceAccountClientID, when set, mints a key owned by that service
		// account (resolved via the registry) instead of the calling user.
		ServiceAccountClientID string `json:"service_account_client_id,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	if req.Name == "" {
		api.WriteError(w, http.StatusBadRequest, "INVALID_NAME", "name is required")
		return
	}

	// Validate / normalize scopes. Omitted → full gateway access (callers narrow
	// as needed); unknown scopes are rejected (least privilege by explicit grant).
	if len(req.Scopes) == 0 {
		req.Scopes = []string{"chat:read", "chat:write"}
	} else {
		for _, s := range req.Scopes {
			if !auth.ValidGatewayKeyScopes[s] {
				api.WriteError(w, http.StatusBadRequest, "INVALID_SCOPE", "unknown scope: "+s)
				return
			}
		}
	}

	// Service-account-owned keys require the registry resolver to be wired.
	if req.ServiceAccountClientID != "" && h.serviceAccounts == nil {
		api.WriteError(w, http.StatusBadRequest, "SERVICE_ACCOUNT_KEYS_DISABLED", "service-account-owned keys are not enabled")
		return
	}

	wsID, err := uuid.Parse(req.WorkspaceID)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "workspace_id must be a valid UUID")
		return
	}

	// Validate workspace exists
	var exists bool
	err = h.store.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workspaces WHERE id = $1)`, wsID).Scan(&exists)
	if err != nil || !exists {
		api.WriteError(w, http.StatusNotFound, "WORKSPACE_NOT_FOUND", "workspace not found")
		return
	}

	// Resolve the owner: a service account (by clientID) or the calling user.
	// ownerSubjectType/ID are the ReBAC owner subject for tuple seeding.
	var (
		result           *auth.GatewayKeyWithToken
		ownerSubjectType = "user"
		ownerSubjectID   = user.ID.String()
	)
	if req.ServiceAccountClientID != "" {
		sa, saErr := h.serviceAccounts.GetByClientID(ctx, req.ServiceAccountClientID)
		if saErr != nil {
			api.WriteError(w, http.StatusNotFound, "SERVICE_ACCOUNT_NOT_FOUND", "service account not found: "+req.ServiceAccountClientID)
			return
		}
		result, err = h.gatewayKeyStore.CreateForServiceAccount(ctx, wsID, req.Name, req.Description, sa.ID, req.ExpiresAt, req.Scopes)
		ownerSubjectType = "service_account"
		ownerSubjectID = sa.ID.String()
	} else {
		// Create key (HMAC hash → Vault → DB)
		result, err = h.gatewayKeyStore.Create(ctx, wsID, req.Name, req.Description, user.ID, req.ExpiresAt, req.Scopes)
	}
	if err != nil {
		slog.Error("create gateway key failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create gateway key")
		return
	}

	// Seed SpiceDB tuples for the gateway key
	if h.checker != nil {
		if err := h.seedGatewayKeyTuples(ctx, result.ID, wsID, ownerSubjectType, ownerSubjectID); err != nil {
			slog.Error("failed to seed gateway key tuples", "error", err, "key_id", result.ID)
			// Compensation: revoke the key (removes DB row + Vault secret)
			if revokeErr := h.gatewayKeyStore.Revoke(ctx, result.ID); revokeErr != nil {
				slog.Error("compensation: failed to revoke key after tuple failure", "error", revokeErr)
			}
			api.WriteError(w, http.StatusInternalServerError, "REBAC_SYNC_FAILED", "failed to create authorization tuples")
			return
		}
	}

	audit.LogEventWithDetail(ctx, user.ID.String(), "user", "admin.gateway_key.create", "gateway_key", result.ID.String(), map[string]any{
		"workspace_id":       wsID.String(),
		"name":               req.Name,
		"owner_subject_type": ownerSubjectType,
		"owner_subject_id":   ownerSubjectID,
	})

	api.WriteJSON(w, http.StatusCreated, result)
}

// HandleListGatewayKeys lists gateway keys for a workspace (no secrets).
func (h *Handler) HandleListGatewayKeys(w http.ResponseWriter, r *http.Request) {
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
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "workspace_id must be a valid UUID")
		return
	}

	keys, err := h.gatewayKeyStore.List(ctx, wsID)
	if err != nil {
		slog.Error("list gateway keys failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list gateway keys")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"keys": keys})
}

// HandleRevokeGatewayKey revokes (disables) a gateway key.
func (h *Handler) HandleRevokeGatewayKey(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.UserFromContext(ctx)
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing user context")
		return
	}

	keyID, err := uuid.Parse(chi.URLParam(r, "keyId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid key ID")
		return
	}

	// Delete SpiceDB tuples first (fail-closed)
	if h.checker != nil {
		budgetResourceID := fmt.Sprintf("budget-key-%s", keyID)
		if err := h.deleteBudgetTuples(ctx, budgetResourceID); err != nil {
			slog.Error("failed to delete budget tuples for key", "error", err, "key_id", keyID)
			api.WriteError(w, http.StatusInternalServerError, "REBAC_DELETE_FAILED", "failed to delete authorization tuples")
			return
		}

		// Delete gateway_key tuples
		if err := h.deleteGatewayKeyTuples(ctx, keyID); err != nil {
			slog.Error("failed to delete gateway key tuples", "error", err, "key_id", keyID)
			api.WriteError(w, http.StatusInternalServerError, "REBAC_DELETE_FAILED", "failed to delete authorization tuples")
			return
		}
	}

	// Revoke in DB + Vault
	if err := h.gatewayKeyStore.Revoke(ctx, keyID); err != nil {
		slog.Error("revoke gateway key failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to revoke gateway key")
		return
	}

	audit.LogEventWithDetail(ctx, user.ID.String(), "user", "admin.gateway_key.revoke", "gateway_key", keyID.String(), nil)

	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// seedGatewayKeyTuples writes SpiceDB tuples for a gateway key resource.
// seedGatewayKeyTuples writes the gateway_key ReBAC tuples: the workspace
// relation (drives workspace->manage) and the owner relation. The owner subject
// is either a user or a service_account, per the key's owner (the gateway_key
// schema's owner relation accepts both subject types).
func (h *Handler) seedGatewayKeyTuples(ctx context.Context, keyID, workspaceID uuid.UUID, ownerSubjectType, ownerSubjectID string) error {
	updates := []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "gateway_key",
			ResourceID:   keyID.String(),
			Relation:     "workspace",
			SubjectType:  "workspace",
			SubjectID:    workspaceID.String(),
		},
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "gateway_key",
			ResourceID:   keyID.String(),
			Relation:     "owner",
			SubjectType:  ownerSubjectType,
			SubjectID:    ownerSubjectID,
		},
	}
	return h.checker.WriteRelationships(ctx, updates)
}

// deleteGatewayKeyTuples deletes all SpiceDB tuples for a gateway key resource.
func (h *Handler) deleteGatewayKeyTuples(ctx context.Context, keyID uuid.UUID) error {
	rels, err := h.checker.ReadRelationships(ctx, rebac.ReadRelationshipsRequest{
		ResourceType: "gateway_key",
		ResourceID:   keyID.String(),
		Relation:     "",
	})
	if err != nil {
		return fmt.Errorf("read gateway key tuples: %w", err)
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
