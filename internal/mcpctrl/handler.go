package mcpctrl

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// StoreInterface defines MCP store methods
type StoreInterface interface {
	Create(ctx context.Context, def *models.MCPServerDefinition) error
	GetByID(ctx context.Context, id uuid.UUID) (*models.MCPServerDefinition, error)
	List(ctx context.Context) ([]*models.MCPServerDefinition, error)
	Update(ctx context.Context, def *models.MCPServerDefinition) error
	Delete(ctx context.Context, id uuid.UUID) error
}

// Handler handles MCP server endpoints
type Handler struct {
	store   StoreInterface
	checker rebac.Checker
	proxy   ProxyConfig
}

// NewHandler creates a new MCP handler
func NewHandler(store StoreInterface, checker rebac.Checker) *Handler {
	return &Handler{store: store, checker: checker, proxy: DefaultProxyConfig()}
}

// HandleCreate creates a new MCP server definition
func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	var def models.MCPServerDefinition
	if err := json.NewDecoder(r.Body).Decode(&def); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	def.CreatedBy = &user.ID
	if def.Status == "" {
		def.Status = "active"
	}
	if def.Transport == "" {
		def.Transport = "streamable_http"
	}

	if err := h.store.Create(r.Context(), &def); err != nil {
		slog.Error("create mcp definition failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create MCP server")
		return
	}

	// Write manage permission to SpiceDB
	if h.checker != nil {
		h.checker.WriteRelationships(r.Context(), []rebac.RelationshipUpdate{
			{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "mcp_server",
				ResourceID:   def.ID.String(),
				Relation:     "admin",
				SubjectType:  "user",
				SubjectID:    user.ID.String(),
			},
		})
	}

	api.WriteJSON(w, http.StatusCreated, def)
}

// HandleList lists all MCP server definitions
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	defs, err := h.store.List(r.Context())
	if err != nil {
		slog.Error("list mcp definitions failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list MCP servers")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"servers": defs})
}

// HandleGet retrieves an MCP server definition
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid server ID")
		return
	}

	def, err := h.store.GetByID(r.Context(), id)
	if err != nil || def == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "MCP server not found")
		return
	}

	api.WriteJSON(w, http.StatusOK, def)
}

// HandleDelete removes an MCP server definition
func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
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
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "mcp_server",
			ResourceID:   id.String(),
			Permission:   "manage",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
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
	user := auth.UserFromContext(r.Context())
	if user == nil {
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
		allowed, err := h.checker.Check(r.Context(), rebac.CheckRequest{
			ResourceType: "mcp_server",
			ResourceID:   id.String(),
			Permission:   "invoke",
			SubjectType:  "user",
			SubjectID:    user.ID.String(),
		})
		if err != nil || !allowed {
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

	if def.EndpointURL == "" {
		api.WriteError(w, http.StatusServiceUnavailable, "NO_ENDPOINT", "MCP server has no endpoint configured")
		return
	}

	if err := ProxyRequest(w, r, def.EndpointURL, user.ID.String(), h.proxy); err != nil {
		slog.Error("mcp proxy failed", "server", def.Name, "error", err)
		api.WriteError(w, http.StatusBadGateway, "PROXY_ERROR", err.Error())
	}
}

// RegisterRoutes mounts MCP routes
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Post("/mcp/servers", h.HandleCreate)
	r.Get("/mcp/servers", h.HandleList)
	r.Get("/mcp/servers/{id}", h.HandleGet)
	r.Delete("/mcp/servers/{id}", h.HandleDelete)
	r.Post("/mcp/servers/{id}/invoke", h.HandleInvoke)
}
