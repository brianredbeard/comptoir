package agents

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

var slugPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{2,62}$`)

// StoreInterface defines the agent store methods
type StoreInterface interface {
	// Blueprint methods
	CreateBlueprint(ctx context.Context, bp *models.AgentBlueprint) error
	GetBlueprint(ctx context.Context, workspaceID, id uuid.UUID) (*models.AgentBlueprint, error)
	GetBlueprintForInstall(ctx context.Context, blueprintID uuid.UUID) (*models.AgentBlueprint, error)
	ListBlueprintsByWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]*models.AgentBlueprint, error)
	UpdateBlueprint(ctx context.Context, workspaceID, id uuid.UUID, name, description, status, visibility string) error
	DeleteBlueprint(ctx context.Context, workspaceID, id uuid.UUID) error

	// Version methods
	CreateVersion(ctx context.Context, workspaceID uuid.UUID, version *models.AgentBlueprintVersion) error
	GetVersionByID(ctx context.Context, id uuid.UUID) (*models.AgentBlueprintVersion, error)
	ListVersionsByBlueprint(ctx context.Context, workspaceID, blueprintID uuid.UUID) ([]*models.AgentBlueprintVersion, error)
	GetLatestVersion(ctx context.Context, blueprintID uuid.UUID) (*models.AgentBlueprintVersion, error)

	// Install methods
	CreateInstall(ctx context.Context, install *models.AgentInstall) error
	GetInstall(ctx context.Context, workspaceID, id uuid.UUID) (*models.AgentInstall, error)
	ListInstallsByWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]*models.AgentInstall, error)
	UpdateInstall(ctx context.Context, workspaceID, id uuid.UUID, displayName, status, updateChannel string, overrides []byte) error
	UpdateInstallVersion(ctx context.Context, workspaceID, id, newVersionID uuid.UUID) error
	DeleteInstall(ctx context.Context, workspaceID, id uuid.UUID) error

	// Interface methods
	CreateInterface(ctx context.Context, iface *models.WorkspaceInterface) error
	GetInterface(ctx context.Context, workspaceID, id uuid.UUID) (*models.WorkspaceInterface, error)
	GetInterfaceBySlug(ctx context.Context, workspaceID uuid.UUID, slug string) (*models.WorkspaceInterface, error)
	GetInterfaceByVersionID(ctx context.Context, versionID uuid.UUID) (*models.WorkspaceInterface, error)
	ListInterfacesByWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]*models.WorkspaceInterface, error)
	UpdateInterface(ctx context.Context, workspaceID, id uuid.UUID, name, description, status, invocationMode, exposurePolicy string, authPolicy, inputSchema, outputSchema, a2aOverrides []byte) error
	DeleteInterface(ctx context.Context, workspaceID, id uuid.UUID) error
	ListCatalogInterfaces(ctx context.Context, userWorkspaceIDs []uuid.UUID) ([]*models.WorkspaceInterface, error)
	ListPublicInterfaces(ctx context.Context) ([]*models.WorkspaceInterface, error)

	// Run methods
	CreateRun(ctx context.Context, run *models.AgentRun) error
	GetRun(ctx context.Context, workspaceID, id uuid.UUID) (*models.AgentRun, error)
	ListRunsByWorkspace(ctx context.Context, workspaceID uuid.UUID, installID *uuid.UUID, status string) ([]*models.AgentRun, error)
	StartRun(ctx context.Context, workspaceID, id uuid.UUID) error
	CompleteRun(ctx context.Context, workspaceID, id uuid.UUID, artifacts json.RawMessage) error
	FailRun(ctx context.Context, workspaceID, id uuid.UUID, errorMessage string) error
	CancelRun(ctx context.Context, workspaceID, id uuid.UUID) error

	// Schedule methods
	CreateSchedule(ctx context.Context, schedule *models.AgentSchedule) error
	GetSchedule(ctx context.Context, workspaceID, id uuid.UUID) (*models.AgentSchedule, error)
	ListSchedulesByWorkspace(ctx context.Context, workspaceID uuid.UUID, installID *uuid.UUID) ([]*models.AgentSchedule, error)
	UpdateSchedule(ctx context.Context, workspaceID, id uuid.UUID, name, cronExpr, timezone string, inputParams []byte) error
	DeleteSchedule(ctx context.Context, workspaceID, id uuid.UUID) error
	EnableSchedule(ctx context.Context, workspaceID, id uuid.UUID) error
	DisableSchedule(ctx context.Context, workspaceID, id uuid.UUID) error
	GetDueSchedules(ctx context.Context) ([]*models.AgentSchedule, error)
	ClaimAndCreateRun(ctx context.Context, schedule *models.AgentSchedule) (*models.AgentRun, error)

	// Directory methods
	ListDirectoryEntries(ctx context.Context, query string, visibility string, workspaceID *uuid.UUID) ([]*models.DirectoryEntry, error)
	GetDirectoryEntry(ctx context.Context, blueprintID uuid.UUID) (*models.DirectoryEntry, error)
}

type Handler struct {
	store             StoreInterface
	checker           rebac.Checker
	cancelNotifier    CancelNotifier // optional, for engine integration
	agentRebacEnabled bool           // Phase 9: feature flag for agent ReBAC enforcement
}

func NewHandler(store StoreInterface, checker rebac.Checker) *Handler {
	return &Handler{store: store, checker: checker}
}

// WithAgentRebac enables or disables agent ReBAC enforcement.
func (h *Handler) WithAgentRebac(enabled bool) *Handler {
	h.agentRebacEnabled = enabled
	return h
}

// checkAgentPermission checks a SpiceDB permission on an agent resource.
// Returns true if allowed (or if agentRebacEnabled is false).
// On denial or error, writes 403 response and returns false.
func (h *Handler) checkAgentPermission(w http.ResponseWriter, r *http.Request, resourceID, permission string) bool {
	if !h.agentRebacEnabled {
		return true
	}

	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "agent operation not authorized")
		return false
	}

	subjectType := "user"
	subjectID := principal.PrincipalID
	if principal.PrincipalType == auth.PrincipalServiceAccount {
		subjectType = "service_account"
	}

	allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
		ResourceType: "agent",
		ResourceID:   resourceID,
		Permission:   permission,
		SubjectType:  subjectType,
		SubjectID:    subjectID,
	})
	if err != nil {
		slog.Error("agent ReBAC check failed", "error", err, "resource", resourceID, "permission", permission)
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "agent operation not authorized")
		return false
	}
	if !allowed {
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "agent operation not authorized")
		return false
	}
	return true
}

// checkWorkspacePermission checks a workspace-level permission for agent operations.
func (h *Handler) checkWorkspacePermission(w http.ResponseWriter, r *http.Request, workspaceID, permission string) bool {
	if !h.agentRebacEnabled {
		return true
	}

	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "agent operation not authorized")
		return false
	}

	subjectType := "user"
	subjectID := principal.PrincipalID
	if principal.PrincipalType == auth.PrincipalServiceAccount {
		subjectType = "service_account"
	}

	allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
		ResourceType: "workspace",
		ResourceID:   workspaceID,
		Permission:   permission,
		SubjectType:  subjectType,
		SubjectID:    subjectID,
	})
	if err != nil || !allowed {
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "agent operation not authorized")
		return false
	}
	return true
}

// writeAgentTuples writes SpiceDB tuples for a new agent resource.
func (h *Handler) writeAgentTuples(ctx context.Context, resourceID string, workspaceID uuid.UUID) {
	if !h.agentRebacEnabled || h.checker == nil {
		return
	}
	updates := []rebac.RelationshipUpdate{{
		Operation:    rebac.RelationshipCreate,
		ResourceType: "agent",
		ResourceID:   resourceID,
		Relation:     "workspace",
		SubjectType:  "workspace",
		SubjectID:    workspaceID.String(),
	}}
	if err := h.checker.WriteRelationships(ctx, updates); err != nil {
		slog.Warn("failed to write agent tuples", "resource", resourceID, "error", err)
	}
}

// deleteAgentTuples deletes all SpiceDB tuples for an agent resource.
func (h *Handler) deleteAgentTuples(ctx context.Context, resourceID string) {
	if !h.agentRebacEnabled || h.checker == nil {
		return
	}
	rels, err := h.checker.ReadRelationships(ctx, rebac.ReadRelationshipsRequest{
		ResourceType: "agent",
		ResourceID:   resourceID,
		Relation:     "",
	})
	if err != nil {
		slog.Warn("failed to read agent tuples for deletion", "resource", resourceID, "error", err)
		return
	}
	if len(rels) == 0 {
		return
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
	if err := h.checker.WriteRelationships(ctx, deletes); err != nil {
		slog.Warn("failed to delete agent tuples", "resource", resourceID, "error", err)
	}
}

// WithCancelNotifier sets the cancel notifier for engine integration
func (h *Handler) WithCancelNotifier(notifier CancelNotifier) *Handler {
	h.cancelNotifier = notifier
	return h
}

func (h *Handler) HandleCreateBlueprint(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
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
		Name        string `json:"name"`
		Slug        string `json:"slug"`
		Description string `json:"description"`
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

	// Derive creator ID from principal (user ID for users, uuid.Nil for service accounts)
	var creatorID *uuid.UUID
	if user := auth.UserFromContext(r.Context()); user != nil {
		creatorID = &user.ID
	}

	bp := &models.AgentBlueprint{
		WorkspaceID: wsID,
		Slug:        req.Slug,
		Name:        req.Name,
		Description: req.Description,
		Status:      "draft",
		Visibility:  "private",
		CreatedBy:   creatorID,
	}

	if err := h.store.CreateBlueprint(r.Context(), bp); err != nil {
		slog.Error("create blueprint failed", "error", err, "workspace_id", wsID)
		// Check for unique constraint violation
		if err.Error() == "ERROR: duplicate key value violates unique constraint \"unique_workspace_slug\" (SQLSTATE 23505)" {
			api.WriteError(w, http.StatusConflict, "SLUG_EXISTS", "blueprint with this slug already exists in workspace")
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create blueprint")
		return
	}

	// Phase 9: Write agent tuple for new blueprint
	h.writeAgentTuples(r.Context(), bp.ID.String(), wsID)

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "agent_blueprint.create", "agent_blueprint", bp.ID.String())

	api.WriteJSON(w, http.StatusCreated, bp)
}

func (h *Handler) HandleListBlueprints(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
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

	bps, err := h.store.ListBlueprintsByWorkspace(r.Context(), wsID)
	if err != nil {
		slog.Error("list blueprints failed", "error", err, "workspace_id", wsID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list blueprints")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"blueprints": bps})
}

func (h *Handler) HandleGetBlueprint(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	bpID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid blueprint ID")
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

	bp, err := h.store.GetBlueprint(r.Context(), wsID, bpID)
	if err != nil || bp == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "blueprint not found")
		return
	}

	api.WriteJSON(w, http.StatusOK, bp)
}

func (h *Handler) HandleUpdateBlueprint(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	bpID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid blueprint ID")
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
		Name        string `json:"name"`
		Description string `json:"description"`
		Status      string `json:"status"`
		Visibility  string `json:"visibility"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Validate status and visibility enums
	validStatuses := map[string]bool{"draft": true, "published": true, "archived": true}
	validVisibilities := map[string]bool{"private": true, "org": true, "public_internal": true}

	if req.Status != "" && !validStatuses[req.Status] {
		api.WriteError(w, http.StatusBadRequest, "INVALID_STATUS", "status must be draft, published, or archived")
		return
	}
	if req.Visibility != "" && !validVisibilities[req.Visibility] {
		api.WriteError(w, http.StatusBadRequest, "INVALID_VISIBILITY", "visibility must be private, org, or public_internal")
		return
	}

	if err := h.store.UpdateBlueprint(r.Context(), wsID, bpID, req.Name, req.Description, req.Status, req.Visibility); err != nil {
		slog.Error("update blueprint failed", "error", err, "blueprint_id", bpID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update blueprint")
		return
	}

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "agent_blueprint.update", "agent_blueprint", bpID.String())

	bp, _ := h.store.GetBlueprint(r.Context(), wsID, bpID)
	api.WriteJSON(w, http.StatusOK, bp)
}

func (h *Handler) HandleDeleteBlueprint(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	bpID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid blueprint ID")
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

	// Phase 9: Delete agent tuples before DB delete
	h.deleteAgentTuples(r.Context(), bpID.String())

	if err := h.store.DeleteBlueprint(r.Context(), wsID, bpID); err != nil {
		slog.Error("delete blueprint failed", "error", err, "blueprint_id", bpID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete blueprint")
		return
	}

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "agent_blueprint.delete", "agent_blueprint", bpID.String())

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) HandleCreateVersion(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	bpID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BLUEPRINT_ID", "invalid blueprint ID")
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
		Version  string                   `json:"version"`
		Manifest models.BlueprintManifest `json:"manifest"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Marshal manifest to JSONB
	manifestJSON, err := json.Marshal(req.Manifest)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_MANIFEST", "manifest could not be serialized")
		return
	}

	var versionCreatorID *uuid.UUID
	if user := auth.UserFromContext(r.Context()); user != nil {
		versionCreatorID = &user.ID
	}

	version := &models.AgentBlueprintVersion{
		BlueprintID: bpID,
		Version:     req.Version,
		Manifest:    manifestJSON,
		CreatedBy:   versionCreatorID,
	}

	if err := h.store.CreateVersion(r.Context(), wsID, version); err != nil {
		slog.Error("create version failed", "error", err, "blueprint_id", bpID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create version")
		return
	}

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "agent_blueprint.publish", "agent_blueprint", bpID.String())

	api.WriteJSON(w, http.StatusCreated, version)
}

func (h *Handler) HandleListVersions(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	bpID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BLUEPRINT_ID", "invalid blueprint ID")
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

	versions, err := h.store.ListVersionsByBlueprint(r.Context(), wsID, bpID)
	if err != nil {
		slog.Error("list versions failed", "error", err, "blueprint_id", bpID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list versions")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"versions": versions})
}

func (h *Handler) HandleCreateInstall(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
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
		BlueprintID        string `json:"blueprint_id"`
		BlueprintVersionID string `json:"blueprint_version_id"`
		DisplayName        string `json:"display_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	bpID, err := uuid.Parse(req.BlueprintID)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BLUEPRINT_ID", "invalid blueprint ID")
		return
	}

	versionID, err := uuid.Parse(req.BlueprintVersionID)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_VERSION_ID", "invalid version ID")
		return
	}

	var installCreatorID *uuid.UUID
	if user := auth.UserFromContext(r.Context()); user != nil {
		installCreatorID = &user.ID
	}

	install := &models.AgentInstall{
		WorkspaceID:        wsID,
		BlueprintID:        &bpID,
		BlueprintVersionID: &versionID,
		DisplayName:        req.DisplayName,
		Status:             "active",
		UpdateChannel:      "pinned",
		CreatedBy:          installCreatorID,
	}

	if err := h.store.CreateInstall(r.Context(), install); err != nil {
		slog.Error("create install failed", "error", err, "workspace_id", wsID, "blueprint_id", bpID)
		api.WriteError(w, http.StatusBadRequest, "INSTALL_FAILED", "failed to create install")
		return
	}

	// Phase 9: Write agent tuple for new install
	h.writeAgentTuples(r.Context(), install.ID.String(), wsID)

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "agent_install.create", "agent_install", install.ID.String())

	// Re-read to get blueprint_name and version_string via JOIN
	fullInstall, _ := h.store.GetInstall(r.Context(), wsID, install.ID)
	if fullInstall == nil {
		fullInstall = install
	}

	api.WriteJSON(w, http.StatusCreated, fullInstall)
}

func (h *Handler) HandleListInstalls(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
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

	installs, err := h.store.ListInstallsByWorkspace(r.Context(), wsID)
	if err != nil {
		slog.Error("list installs failed", "error", err, "workspace_id", wsID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list installs")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"installs": installs})
}

func (h *Handler) HandleGetInstall(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	installID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid install ID")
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

	install, err := h.store.GetInstall(r.Context(), wsID, installID)
	if err != nil || install == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "install not found")
		return
	}

	api.WriteJSON(w, http.StatusOK, install)
}

func (h *Handler) HandleUpdateInstall(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	installID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid install ID")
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
		DisplayName   string                   `json:"display_name"`
		Status        string                   `json:"status"`
		UpdateChannel string                   `json:"update_channel"`
		Overrides     *models.InstallOverrides `json:"overrides"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Validate status and update_channel enums
	validStatuses := map[string]bool{"active": true, "paused": true}
	validChannels := map[string]bool{"pinned": true, "auto_minor": true, "auto_patch": true}

	if req.Status != "" && !validStatuses[req.Status] {
		api.WriteError(w, http.StatusBadRequest, "INVALID_STATUS", "status must be active or paused")
		return
	}
	if req.UpdateChannel != "" && !validChannels[req.UpdateChannel] {
		api.WriteError(w, http.StatusBadRequest, "INVALID_UPDATE_CHANNEL", "update_channel must be pinned, auto_minor, or auto_patch")
		return
	}

	var overridesJSON []byte
	if req.Overrides != nil {
		overridesJSON, err = json.Marshal(req.Overrides)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, "INVALID_OVERRIDES", "overrides could not be serialized")
			return
		}
	}

	if err := h.store.UpdateInstall(r.Context(), wsID, installID, req.DisplayName, req.Status, req.UpdateChannel, overridesJSON); err != nil {
		slog.Error("update install failed", "error", err, "install_id", installID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update install")
		return
	}

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "agent_install.update", "agent_install", installID.String())

	install, _ := h.store.GetInstall(r.Context(), wsID, installID)
	api.WriteJSON(w, http.StatusOK, install)
}

func (h *Handler) HandleDeleteInstall(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	installID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid install ID")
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

	if err := h.store.DeleteInstall(r.Context(), wsID, installID); err != nil {
		slog.Error("delete install failed", "error", err, "install_id", installID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete install")
		return
	}

	// Phase 9: Delete agent tuples
	h.deleteAgentTuples(r.Context(), installID.String())

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "agent_install.delete", "agent_install", installID.String())

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) HandleUpdateInstallVersion(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	wsID, err := uuid.Parse(chi.URLParam(r, "wsId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace ID")
		return
	}

	installID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid install ID")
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
		VersionID string `json:"version_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	versionID, err := uuid.Parse(req.VersionID)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_VERSION_ID", "invalid version ID")
		return
	}

	if err := h.store.UpdateInstallVersion(r.Context(), wsID, installID, versionID); err != nil {
		slog.Error("repin install failed", "error", err, "install_id", installID, "new_version_id", versionID)
		api.WriteError(w, http.StatusBadRequest, "REPIN_FAILED", "failed to repin install")
		return
	}

	actorType, actorID := auth.ActorInfo(r.Context())
	audit.LogEvent(r.Context(), actorID, actorType, "agent_install.repin", "agent_install", installID.String())

	install, _ := h.store.GetInstall(r.Context(), wsID, installID)
	api.WriteJSON(w, http.StatusOK, install)
}

func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Route("/workspaces/{wsId}/blueprints", func(r chi.Router) {
		r.Post("/", h.HandleCreateBlueprint)
		r.Get("/", h.HandleListBlueprints)
		r.Get("/{id}", h.HandleGetBlueprint)
		r.Put("/{id}", h.HandleUpdateBlueprint)
		r.Delete("/{id}", h.HandleDeleteBlueprint)
		r.Post("/{id}/versions", h.HandleCreateVersion)
		r.Get("/{id}/versions", h.HandleListVersions)
	})
	r.Route("/workspaces/{wsId}/installs", func(r chi.Router) {
		r.Post("/", h.HandleCreateInstall)
		r.Get("/", h.HandleListInstalls)
		r.Get("/{id}", h.HandleGetInstall)
		r.Put("/{id}", h.HandleUpdateInstall)
		r.Delete("/{id}", h.HandleDeleteInstall)
		r.Put("/{id}/version", h.HandleUpdateInstallVersion)
	})
	r.Route("/workspaces/{wsId}/interfaces", func(r chi.Router) {
		r.Post("/", h.HandleCreateInterface)
		r.Get("/", h.HandleListInterfaces)
		r.Get("/{id}", h.HandleGetInterface)
		r.Put("/{id}", h.HandleUpdateInterface)
		r.Delete("/{id}", h.HandleDeleteInterface)
	})
	r.Route("/workspaces/{wsId}/runs", func(r chi.Router) {
		r.Post("/", h.HandleCreateRun)
		r.Get("/", h.HandleListRuns)
		r.Get("/{id}", h.HandleGetRun)
		r.Post("/{id}/start", h.HandleStartRun)
		r.Post("/{id}/complete", h.HandleCompleteRun)
		r.Post("/{id}/fail", h.HandleFailRun)
		r.Post("/{id}/cancel", h.HandleCancelRun)
	})
	r.Route("/workspaces/{wsId}/schedules", func(r chi.Router) {
		r.Post("/", h.HandleCreateSchedule)
		r.Get("/", h.HandleListSchedules)
		r.Get("/{id}", h.HandleGetSchedule)
		r.Put("/{id}", h.HandleUpdateSchedule)
		r.Delete("/{id}", h.HandleDeleteSchedule)
		r.Post("/{id}/enable", h.HandleEnableSchedule)
		r.Post("/{id}/disable", h.HandleDisableSchedule)
	})
	r.Route("/directory/blueprints", func(r chi.Router) {
		r.Get("/", h.HandleListDirectory)
		r.Get("/{id}", h.HandleGetDirectoryEntry)
	})
	r.Get("/catalog/agents", h.HandleCatalog)
}
