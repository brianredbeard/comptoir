package admin

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	appAudit "github.com/redhat/chatplatform/internal/audit"
	"github.com/jackc/pgx/v5"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/api"
)

// Handler handles admin API endpoints
type Handler struct {
	providers   *ProviderStore
	models      *ModelStore
	users       *UserStore
	auditStore  *audit.Store
	configStore *ConfigStore
	wizard      *WizardHandler
	vaultClient VaultClient
}

// VaultWriter is the interface for storing secrets in Vault
type VaultWriter interface {
	SetSecret(path string, data map[string]interface{}) error
}

// VaultReader is the interface for reading secrets from Vault
type VaultReader interface {
	GetSecret(path string) (map[string]interface{}, error)
}

// VaultClient combines read and write operations for Vault
type VaultClient interface {
	VaultWriter
	VaultReader
}

// NewHandler creates a new admin handler
func NewHandler(providers *ProviderStore, models *ModelStore, users *UserStore, auditStore *audit.Store, configStore *ConfigStore, wizard *WizardHandler, vaultClient VaultClient) *Handler {
	return &Handler{
		providers:   providers,
		models:      models,
		users:       users,
		auditStore:  auditStore,
		configStore: configStore,
		wizard:      wizard,
		vaultClient: vaultClient,
	}
}

// AdminOnly middleware checks if user is admin (platform-admins group)
func AdminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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

		next.ServeHTTP(w, r)
	})
}

// HandleListProviders lists all model providers
func (h *Handler) HandleListProviders(w http.ResponseWriter, r *http.Request) {
	providers, err := h.providers.List(r.Context())
	if err != nil {
		slog.Error("list providers failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list providers")
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"providers": providers})
}

// HandleCreateProvider creates a new model provider
func (h *Handler) HandleCreateProvider(w http.ResponseWriter, r *http.Request) {
	var p ModelProvider
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}
	if err := h.providers.Create(r.Context(), &p); err != nil {
		slog.Error("create provider failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create provider")
		return
	}
	user := auth.UserFromContext(r.Context())
	if user != nil {
		appAudit.LogEvent(r.Context(), user.ID.String(), "user", "admin.provider.create", "provider", p.ID.String())
	}
	api.WriteJSON(w, http.StatusCreated, p)
}

// HandleUpdateProvider updates a model provider
func (h *Handler) HandleUpdateProvider(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid provider ID")
		return
	}
	var p ModelProvider
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}
	p.ID = id
	if err := h.providers.Update(r.Context(), &p); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update provider")
		return
	}
	api.WriteJSON(w, http.StatusOK, p)
}

// HandleDeleteProvider removes a model provider
func (h *Handler) HandleDeleteProvider(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid provider ID")
		return
	}
	if err := h.providers.Delete(r.Context(), id); err != nil {
		if err == pgx.ErrNoRows {
			api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "provider not found")
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete provider")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleListUsers lists all users
func (h *Handler) HandleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.users.ListUsers(r.Context())
	if err != nil {
		slog.Error("list users failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list users")
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"users": users})
}

// HandleSuspendUser suspends a user
func (h *Handler) HandleSuspendUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid user ID")
		return
	}
	if err := h.users.UpdateStatus(r.Context(), id, "suspended"); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to suspend user")
		return
	}
	user := auth.UserFromContext(r.Context())
	if user != nil {
		appAudit.LogEvent(r.Context(), user.ID.String(), "user", "admin.user.suspend", "user", id.String())
	}
	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "suspended"})
}

// HandleDeleteUser marks a user as deleted
func (h *Handler) HandleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid user ID")
		return
	}
	if err := h.users.DeleteUser(r.Context(), id); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete user")
		return
	}
	user := auth.UserFromContext(r.Context())
	if user != nil {
		appAudit.LogEvent(r.Context(), user.ID.String(), "user", "admin.user.delete", "user", id.String())
	}
	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// HandleActivateUser reactivates a suspended user
func (h *Handler) HandleActivateUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid user ID")
		return
	}
	if err := h.users.UpdateStatus(r.Context(), id, "active"); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to activate user")
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "active"})
}

// HandleQueryAudit queries the audit log
func (h *Handler) HandleQueryAudit(w http.ResponseWriter, r *http.Request) {
	filter := audit.QueryFilter{
		ActorID:      r.URL.Query().Get("actor_id"),
		Action:       r.URL.Query().Get("action"),
		ResourceType: r.URL.Query().Get("resource_type"),
		ResourceID:   r.URL.Query().Get("resource_id"),
		Limit:        50,
	}
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil {
			filter.Limit = parsed
		}
	}

	events, err := h.auditStore.Query(r.Context(), filter)
	if err != nil {
		slog.Error("query audit log failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to query audit log")
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"events": events})
}

// HandleGetConfig gets a system config value
func (h *Handler) HandleGetConfig(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	cfg, err := h.configStore.Get(r.Context(), key)
	if err != nil || cfg == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "config key not found")
		return
	}
	api.WriteJSON(w, http.StatusOK, cfg)
}

// HandleSetConfig sets a system config value
func (h *Handler) HandleSetConfig(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}
	key := chi.URLParam(r, "key")
	var body struct {
		Value json.RawMessage `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}
	if err := h.configStore.Set(r.Context(), key, body.Value, user.ID); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to set config")
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleCreateProviderFull creates a provider via the wizard with credentials and model config
func (h *Handler) HandleCreateProviderFull(w http.ResponseWriter, r *http.Request) {
	var req CreateProviderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}
	if req.Name == "" || req.Type == "" {
		api.WriteError(w, http.StatusBadRequest, "MISSING_FIELDS", "name and type are required")
		return
	}

	// Store credentials in Vault or encrypted DB
	vaultPath, encryptedCreds, err := StoreCredentials(r.Context(), h.vaultClient, req.Name, req.Credentials)
	if err != nil {
		slog.Error("store credentials failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "CRED_STORE_FAILED", "failed to store credentials")
		return
	}

	defaultCtx := req.DefaultMaxContextTokens
	if defaultCtx == 0 {
		defaultCtx = 32768
	}

	p := &ModelProvider{
		Name:                    req.Name,
		Type:                    req.Type,
		EndpointURL:             req.EndpointURL,
		VaultPath:               vaultPath,
		IsEnabled:               true,
		AuthMethod:              req.AuthMethod,
		DefaultMaxContextTokens: &defaultCtx,
	}

	if err := h.providers.CreateFull(r.Context(), p, encryptedCreds); err != nil {
		slog.Error("create provider failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create provider")
		return
	}

	// Insert model allowlist rows
	if len(req.Models) > 0 {
		if err := h.models.CreateModels(r.Context(), p.ID, req.Models); err != nil {
			slog.Error("create models failed", "error", err, "provider_id", p.ID)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to save model config")
			return
		}
	}

	user := auth.UserFromContext(r.Context())
	if user != nil {
		appAudit.LogEvent(r.Context(), user.ID.String(), "user", "admin.provider.create", "provider", p.ID.String())
	}
	api.WriteJSON(w, http.StatusCreated, p)
}

// HandleRefreshModels re-discovers models on an existing provider
func (h *Handler) HandleRefreshModels(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid provider ID")
		return
	}

	// Get provider and retrieve stored credentials
	provider, err := h.providers.GetByID(r.Context(), id)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "provider not found")
		return
	}

	creds, err := h.providers.GetCredentials(r.Context(), id, h.vaultClient)
	if err != nil {
		slog.Error("get credentials failed", "error", err, "provider_id", id)
		api.WriteError(w, http.StatusInternalServerError, "CREDS_UNAVAILABLE", "failed to retrieve credentials")
		return
	}

	modelIDs, err := h.wizard.tester.TestProviderCredentials(r.Context(), provider.Type, creds)
	if err != nil {
		api.WriteError(w, http.StatusBadGateway, "DISCOVERY_FAILED", err.Error())
		return
	}

	discovered := make([]ModelConfig, len(modelIDs))
	for i, id := range modelIDs {
		discovered[i] = ModelConfig{ModelID: id, DisplayName: id}
	}

	added, err := h.models.RefreshModels(r.Context(), id, discovered)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to refresh models")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"added":        added,
		"total_models": len(modelIDs),
	})
}

// HandleSetProviderEnabled toggles a provider's enabled state
func (h *Handler) HandleSetProviderEnabled(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid provider ID")
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}
	if err := h.providers.SetEnabled(r.Context(), id, body.Enabled); err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update provider")
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]bool{"enabled": body.Enabled})
}

// HandleListProviderModels lists models for a specific provider
func (h *Handler) HandleListProviderModels(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid provider ID")
		return
	}
	models, err := h.models.ListModels(r.Context(), id)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list models")
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"models": models})
}

// RegisterRoutes mounts admin routes with admin-only middleware
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Route("/admin", func(r chi.Router) {
		r.Use(AdminOnly)

		r.Get("/providers", h.HandleListProviders)
		r.Post("/providers", h.HandleCreateProviderFull)
		r.Put("/providers/{id}", h.HandleUpdateProvider)
		r.Delete("/providers/{id}", h.HandleDeleteProvider)
		r.Post("/providers/test", h.wizard.HandleTestProvider)
		r.Post("/providers/{id}/refresh", h.HandleRefreshModels)
		r.Put("/providers/{id}/enabled", h.HandleSetProviderEnabled)
		r.Get("/providers/{id}/models", h.HandleListProviderModels)

		r.Get("/users", h.HandleListUsers)
		r.Post("/users/{id}/suspend", h.HandleSuspendUser)
		r.Post("/users/{id}/activate", h.HandleActivateUser)
		r.Delete("/users/{id}", h.HandleDeleteUser)
		r.Get("/audit", h.HandleQueryAudit)

		r.Get("/system/{key}", h.HandleGetConfig)
		r.Put("/system/{key}", h.HandleSetConfig)
	})
}
