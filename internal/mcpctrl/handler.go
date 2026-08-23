package mcpctrl

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/admin"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// ConfigStoreInterface abstracts the admin config store for dynamic allowed hosts
type ConfigStoreInterface interface {
	Get(ctx context.Context, key string) (*admin.SystemConfig, error)
	Set(ctx context.Context, key string, value json.RawMessage, updatedBy uuid.UUID) error
}

// StoreInterface defines MCP store methods
type StoreInterface interface {
	Create(ctx context.Context, def *models.MCPServerDefinition) error
	CreateWithWorkspace(ctx context.Context, def *models.MCPServerDefinition, workspaceID uuid.UUID, addedBy *uuid.UUID) error
	DeleteWithWorkspace(ctx context.Context, serverID uuid.UUID, workspaceID uuid.UUID) error
	GetByID(ctx context.Context, id uuid.UUID) (*models.MCPServerDefinition, error)
	List(ctx context.Context) ([]*models.MCPServerDefinition, error)
	Update(ctx context.Context, def *models.MCPServerDefinition) error
	Delete(ctx context.Context, id uuid.UUID) error
	UpdateHealth(ctx context.Context, id uuid.UUID, status string, toolCount int, testErr string) error
	GetCachedTools(ctx context.Context, serverID uuid.UUID) ([]models.MCPCachedTool, error)
	GetToolsForConversation(ctx context.Context, modelID string, workspaceID *uuid.UUID) ([]Tool, map[string]ToolRouting, error)
}

const configKeyMCPAllowedHosts = "mcp.allowed_hosts"

// Handler handles MCP server endpoints
type Handler struct {
	store       StoreInterface
	checker     rebac.Checker
	proxy       ProxyConfig
	configStore ConfigStoreInterface
}

// NewHandler creates a new MCP handler
func NewHandler(store StoreInterface, checker rebac.Checker) *Handler {
	return &Handler{store: store, checker: checker, proxy: DefaultProxyConfig()}
}

// WithAllowedHosts sets static allowed hosts (from env var)
func (h *Handler) WithAllowedHosts(hosts []string) *Handler {
	h.proxy.AllowedHosts = hosts
	return h
}

// WithConfigStore sets the config store for dynamic allowed hosts
func (h *Handler) WithConfigStore(cs ConfigStoreInterface) *Handler {
	h.configStore = cs
	return h
}

// mergedAllowedHosts returns the union of static (env) and dynamic (DB) allowed hosts
func (h *Handler) mergedAllowedHosts(ctx context.Context) []string {
	hosts := make([]string, len(h.proxy.AllowedHosts))
	copy(hosts, h.proxy.AllowedHosts)

	if h.configStore != nil {
		cfg, err := h.configStore.Get(ctx, configKeyMCPAllowedHosts)
		if err == nil && cfg != nil {
			var dynamic []string
			if err := json.Unmarshal(cfg.Value, &dynamic); err == nil {
				hosts = append(hosts, dynamic...)
			}
		}
	}

	return hosts
}

// HandleCreate creates a new MCP server definition
func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	// Parse request with optional workspace_id
	var req struct {
		models.MCPServerDefinition
		WorkspaceID string `json:"workspace_id,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	def := req.MCPServerDefinition

	// Set defaults
	if def.Status == "" {
		def.Status = "active"
	}
	if def.Transport == "" {
		def.Transport = "streamable_http"
	}

	// CreatedBy is nil for service accounts
	var addedBy *uuid.UUID
	if user := auth.UserFromContext(r.Context()); user != nil {
		def.CreatedBy = &user.ID
		addedBy = &user.ID
	}

	// Determine scope based on workspace_id presence
	if req.WorkspaceID != "" {
		// Workspace-scoped creation
		workspaceID, err := uuid.Parse(req.WorkspaceID)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace_id format")
			return
		}

		// Check workspace:manage_integrations permission
		if h.checker != nil {
			if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
				ResourceType: "workspace",
				ResourceID:   workspaceID.String(),
				Permission:   "manage_integrations",
			}); err != nil {
				api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
				return
			}
		}

		// Atomic DB write (server definition + workspace association)
		if err := h.store.CreateWithWorkspace(r.Context(), &def, workspaceID, addedBy); err != nil {
			slog.Error("create mcp definition with workspace failed", "error", err)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create MCP server")
			return
		}

		// Write dual SpiceDB relations (admin + workspace)
		if h.checker != nil {
			subjectType, subjectID := authz.MapPrincipalToSubject(principal)

			updates := []rebac.RelationshipUpdate{
				{
					Operation:    rebac.RelationshipCreate,
					ResourceType: "mcp_server",
					ResourceID:   def.ID.String(),
					Relation:     "admin",
					SubjectType:  subjectType,
					SubjectID:    subjectID,
				},
				{
					Operation:    rebac.RelationshipCreate,
					ResourceType: "mcp_server",
					ResourceID:   def.ID.String(),
					Relation:     "workspace",
					SubjectType:  "workspace",
					SubjectID:    workspaceID.String(),
				},
			}

			if err := h.checker.WriteRelationships(r.Context(), updates); err != nil {
				slog.Error("write mcp spicedb relations failed", "error", err, "server_id", def.ID)
				// Compensating delete
				if delErr := h.store.DeleteWithWorkspace(r.Context(), def.ID, workspaceID); delErr != nil {
					slog.Error("compensating delete failed", "error", delErr, "server_id", def.ID)
				}
				api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create MCP server")
				return
			}
		}
	} else {
		// Global creation (admin-only)
		user := auth.UserFromContext(r.Context())
		if user == nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "only admins can create global MCP servers")
			return
		}

		// Check if user has admin group
		hasAdminGroup := false
		for _, group := range user.Groups {
			if group == "platform-admins" || group == "admins" {
				hasAdminGroup = true
				break
			}
		}
		if !hasAdminGroup {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "only admins can create global MCP servers")
			return
		}

		def.Scope = "global"

		// Create global server definition
		if err := h.store.Create(r.Context(), &def); err != nil {
			slog.Error("create mcp definition failed", "error", err)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create MCP server")
			return
		}

		// Write admin SpiceDB relation only (no workspace)
		if h.checker != nil {
			subjectType, subjectID := authz.MapPrincipalToSubject(principal)

			updates := []rebac.RelationshipUpdate{
				{
					Operation:    rebac.RelationshipCreate,
					ResourceType: "mcp_server",
					ResourceID:   def.ID.String(),
					Relation:     "admin",
					SubjectType:  subjectType,
					SubjectID:    subjectID,
				},
			}

			if err := h.checker.WriteRelationships(r.Context(), updates); err != nil {
				slog.Error("write mcp spicedb relations failed", "error", err, "server_id", def.ID)
				// Compensating delete
				if delErr := h.store.Delete(r.Context(), def.ID); delErr != nil {
					slog.Error("compensating delete failed", "error", delErr, "server_id", def.ID)
				}
				api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create MCP server")
				return
			}
		}
	}

	api.WriteJSON(w, http.StatusCreated, def.View())
}

// HandleList lists MCP server definitions the caller is authorized to view.
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	defs, err := h.store.List(r.Context())
	if err != nil {
		slog.Error("list mcp definitions failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list MCP servers")
		return
	}

	// Filter to servers the caller can view (avoids cross-workspace disclosure).
	if h.checker != nil {
		res, lookupErr := h.checker.LookupResources(r.Context(), rebac.LookupRequest{
			ResourceType: "mcp_server",
			Permission:   "view",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if lookupErr != nil {
			slog.Error("mcp lookup authorized servers failed", "error", lookupErr)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list MCP servers")
			return
		}
		allowed := make(map[string]bool, len(res.ResourceIDs))
		for _, id := range res.ResourceIDs {
			allowed[id] = true
		}
		filtered := defs[:0]
		for _, d := range defs {
			if allowed[d.ID.String()] {
				filtered = append(filtered, d)
			}
		}
		defs = filtered
	}

	views := make([]models.MCPServerView, 0, len(defs))
	for _, d := range defs {
		views = append(views, d.View())
	}
	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"servers": views})
}

// HandleGet retrieves an MCP server definition the caller is authorized to view.
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid server ID")
		return
	}

	// ReBAC check — view permission (prevents cross-workspace read by UUID).
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType: "mcp_server",
			ResourceID:   id.String(),
			Permission:   "view",
		}); err != nil {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "MCP server not found")
			return
		}
	}

	def, err := h.store.GetByID(r.Context(), id)
	if err != nil || def == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "MCP server not found")
		return
	}

	api.WriteJSON(w, http.StatusOK, def.View())
}

// HandleDelete removes an MCP server definition
func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid server ID")
		return
	}

	// ReBAC check — manage permission
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType: "mcp_server",
			ResourceID:   id.String(),
			Permission:   "manage",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	if err := h.store.Delete(r.Context(), id); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete MCP server")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// HandleInvoke proxies a request to the MCP server endpoint
func (h *Handler) HandleInvoke(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid server ID")
		return
	}

	// ReBAC check — invoke permission
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType: "mcp_server",
			ResourceID:   id.String(),
			Permission:   "invoke",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	def, err := h.store.GetByID(r.Context(), id)
	if err != nil || def == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "MCP server not found")
		return
	}

	if def.Status != "active" {
		api.WriteError(w, http.StatusServiceUnavailable, "DISABLED", "MCP server is disabled")
		return
	}

	if def.EndpointURL == nil || *def.EndpointURL == "" {
		api.WriteError(w, http.StatusServiceUnavailable, "NO_ENDPOINT", "MCP server has no endpoint configured")
		return
	}

	// Use merged allowed hosts for SSRF check
	proxyCfg := h.proxy
	proxyCfg.AllowedHosts = h.mergedAllowedHosts(r.Context())

	if err := ProxyRequest(w, r, *def.EndpointURL, principal.PrincipalID, proxyCfg); err != nil {
		slog.Error("mcp proxy failed", "server", def.Name, "error", err)
		api.WriteError(w, http.StatusBadGateway, "PROXY_ERROR", err.Error())
	}
}

// HandleTestConnection tests connectivity to an MCP server via SSE handshake
func (h *Handler) HandleTestConnection(w http.ResponseWriter, r *http.Request) {
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid server ID")
		return
	}

	// ReBAC check — manage permission. A test both discloses the server's
	// name/tool inventory and persists its health status and forces an outbound
	// connection, so it must be gated like the other server handlers. Return
	// NOT_FOUND on denial to avoid confirming existence by UUID across workspaces.
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType: "mcp_server",
			ResourceID:   id.String(),
			Permission:   "manage",
		}); err != nil {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "MCP server not found")
			return
		}
	}

	def, err := h.store.GetByID(r.Context(), id)
	if err != nil || def == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "MCP server not found")
		return
	}

	if def.EndpointURL == nil || *def.EndpointURL == "" {
		api.WriteError(w, http.StatusBadRequest, "NO_ENDPOINT", "MCP server has no endpoint configured")
		return
	}

	allowedHosts := h.mergedAllowedHosts(r.Context())
	result, err := TestMCPConnection(r.Context(), *def.EndpointURL, def.Transport, allowedHosts)
	if err != nil {
		slog.Error("mcp test connection failed", "server", def.Name, "error", err)
		// Persist failure
		h.store.UpdateHealth(r.Context(), id, "offline", 0, err.Error())
		api.WriteError(w, http.StatusBadGateway, "CONNECTION_FAILED", err.Error())
		return
	}

	// Persist success
	h.store.UpdateHealth(r.Context(), id, "ok", result.ToolCount, "")

	api.WriteJSON(w, http.StatusOK, result)
}

// HandleGetAllowedHosts returns the current MCP allowed hosts config
func (h *Handler) HandleGetAllowedHosts(w http.ResponseWriter, r *http.Request) {
	// Require platform-admin (SSRF allowlist contains internal hostnames)
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	isAdmin := false
	for _, g := range user.Groups {
		if g == "platform-admins" {
			isAdmin = true
			break
		}
	}
	if !isAdmin {
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "admin access required")
		return
	}

	// Static hosts from env
	envHosts := h.proxy.AllowedHosts

	// Dynamic hosts from config store
	var dynamicHosts []string
	if h.configStore != nil {
		cfg, err := h.configStore.Get(r.Context(), configKeyMCPAllowedHosts)
		if err == nil && cfg != nil {
			json.Unmarshal(cfg.Value, &dynamicHosts)
		}
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"env_hosts":     envHosts,
		"dynamic_hosts": dynamicHosts,
	})
}

// HandleSetAllowedHosts updates the dynamic MCP allowed hosts
func (h *Handler) HandleSetAllowedHosts(w http.ResponseWriter, r *http.Request) {
	// Require platform-admin (SSRF allowlist is a global security control)
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	isAdmin := false
	for _, g := range user.Groups {
		if g == "platform-admins" {
			isAdmin = true
			break
		}
	}
	if !isAdmin {
		api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "admin access required")
		return
	}

	if h.configStore == nil {
		api.WriteError(w, http.StatusServiceUnavailable, "NO_CONFIG_STORE", "config store not available")
		return
	}

	var req struct {
		Hosts []string `json:"hosts"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	value, err := json.Marshal(req.Hosts)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to serialize hosts")
		return
	}

	// Use user ID for config store if available, uuid.Nil for service accounts
	updatedBy := uuid.Nil
	if user := auth.UserFromContext(r.Context()); user != nil {
		updatedBy = user.ID
	}

	if err := h.configStore.Set(r.Context(), configKeyMCPAllowedHosts, value, updatedBy); err != nil {
		slog.Error("set mcp allowed hosts failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to save allowed hosts")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"hosts": req.Hosts})
}

// HandleListAvailableTools returns tools available for the given workspace
func (h *Handler) HandleListAvailableTools(w http.ResponseWriter, r *http.Request) {
	principal := auth.PrincipalFromContext(r.Context())
	if principal == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	workspaceIDStr := r.URL.Query().Get("workspace_id")
	if workspaceIDStr == "" {
		api.WriteError(w, http.StatusBadRequest, "WORKSPACE_ID_REQUIRED", "workspace_id query parameter is required")
		return
	}

	workspaceID, err := uuid.Parse(workspaceIDStr)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "invalid workspace_id format")
		return
	}

	// Require workspace:use_tools permission
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType: "workspace",
			ResourceID:   workspaceID.String(),
			Permission:   "use_tools",
		}); err != nil {
			api.WriteError(w, http.StatusForbidden, "FORBIDDEN", "permission denied")
			return
		}
	}

	// Model ID is optional — not currently used for tool filtering but included for future per-model governance
	modelID := r.URL.Query().Get("model_id")

	tools, routing, err := h.store.GetToolsForConversation(r.Context(), modelID, &workspaceID)
	if err != nil {
		slog.Error("get tools for conversation failed", "error", err, "workspace_id", workspaceID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to get tools")
		return
	}

	// Map internal Tool + ToolRouting → frontend AvailableTool DTO
	type AvailableTool struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		ServerName  string `json:"server_name"`
	}

	availableTools := make([]AvailableTool, 0, len(tools))
	for _, t := range tools {
		if t.Type == "function" {
			serverName := ""
			if r, ok := routing[t.Function.Name]; ok {
				serverName = r.ServerName
			}
			availableTools = append(availableTools, AvailableTool{
				Name:        t.Function.Name,
				Description: t.Function.Description,
				ServerName:  serverName,
			})
		}
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"tools": availableTools})
}

// HandleListServerTools returns cached tools for a specific MCP server
func (h *Handler) HandleListServerTools(w http.ResponseWriter, r *http.Request) {
	// Require authentication
	if auth.PrincipalFromContext(r.Context()) == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid server ID")
		return
	}

	// ReBAC check — view permission (do not expose another workspace's tools).
	if h.checker != nil {
		if err := authz.RequirePermission(r.Context(), h.checker, authz.Target{
			ResourceType: "mcp_server",
			ResourceID:   id.String(),
			Permission:   "view",
		}); err != nil {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "MCP server not found")
			return
		}
	}

	// Verify server exists
	def, err := h.store.GetByID(r.Context(), id)
	if err != nil {
		slog.Error("get server failed", "error", err, "server_id", id)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to get server")
		return
	}
	if def == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "MCP server not found")
		return
	}

	tools, err := h.store.GetCachedTools(r.Context(), id)
	if err != nil {
		slog.Error("get cached tools failed", "error", err, "server_id", id)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to get tools")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"tools": tools})
}

// RegisterRoutes mounts MCP routes
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Post("/mcp/servers", h.HandleCreate)
	r.Get("/mcp/servers", h.HandleList)
	r.Get("/mcp/servers/{id}", h.HandleGet)
	r.Delete("/mcp/servers/{id}", h.HandleDelete)
	r.Post("/mcp/servers/{id}/invoke", h.HandleInvoke)
	r.Post("/mcp/servers/{id}/test", h.HandleTestConnection)
	r.Get("/mcp/servers/{id}/tools", h.HandleListServerTools)
	r.Get("/mcp/tools", h.HandleListAvailableTools)
	r.Get("/mcp/config/allowed-hosts", h.HandleGetAllowedHosts)
	r.Put("/mcp/config/allowed-hosts", h.HandleSetAllowedHosts)
}
