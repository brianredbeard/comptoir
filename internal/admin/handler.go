package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redhat/chatplatform/internal/audit"
	appAudit "github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/api"
	"github.com/redhat/chatplatform/pkg/models"
)

// Handler handles admin API endpoints
// ProviderStoreInterface defines provider store methods
type ProviderStoreInterface interface {
	List(ctx context.Context) ([]*ModelProvider, error)
	GetByID(ctx context.Context, id uuid.UUID) (*ModelProvider, error)
	Create(ctx context.Context, p *ModelProvider) error
	CreateFull(ctx context.Context, p *ModelProvider, encryptedCreds []byte) error
	Update(ctx context.Context, p *ModelProvider) error
	Delete(ctx context.Context, id uuid.UUID) error
	SetEnabled(ctx context.Context, id uuid.UUID, enabled bool) error
	GetCredentials(ctx context.Context, id uuid.UUID, vaultGetter VaultReader) (map[string]string, error)
}

// ModelStoreInterface defines model store methods
type ModelStoreInterface interface {
	ListModels(ctx context.Context, providerID uuid.UUID) ([]*ProviderModel, error)
	GetModel(ctx context.Context, providerID uuid.UUID, modelID string) (*ProviderModel, error)
	CreateModels(ctx context.Context, providerID uuid.UUID, models []ModelConfig) error
	RefreshModels(ctx context.Context, providerID uuid.UUID, discovered []ModelConfig, providerType ...string) (int, error)
	ListEnabledModels(ctx context.Context) ([]*EnabledModel, error)
	GetModelLimit(ctx context.Context, providerName, modelID string) (int, error)
	UpdateModel(ctx context.Context, providerID uuid.UUID, modelID string, displayName string, maxContextTokens *int, isEnabled bool, costPerInputToken *float64, costPerOutputToken *float64) error
}

// UserStoreInterface defines user store methods
type UserStoreInterface interface {
	ListUsers(ctx context.Context) ([]*models.User, error)
	UpdateStatus(ctx context.Context, id uuid.UUID, status string) error
	DeleteUser(ctx context.Context, id uuid.UUID) error
	GetByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*models.User, error)
	SearchByEmail(ctx context.Context, query string, limit int) ([]*models.User, error)
}

// ConfigStoreInterface defines config store methods
type ConfigStoreInterface interface {
	Get(ctx context.Context, key string) (*SystemConfig, error)
	Set(ctx context.Context, key string, value json.RawMessage, updatedBy uuid.UUID) error
	Delete(ctx context.Context, key string) error
}

// AuditStoreInterface defines audit query methods
type AuditStoreInterface interface {
	Query(ctx context.Context, filter audit.QueryFilter) ([]*audit.Event, error)
}

type Handler struct {
	providers     ProviderStoreInterface
	models        ModelStoreInterface
	users         UserStoreInterface
	auditStore    AuditStoreInterface
	configStore   ConfigStoreInterface
	wizard        *WizardHandler
	vaultClient   VaultClient
	gatewaySeeder GatewaySeeder // optional: re-seed gateway ReBAC tuples on provider/model create
}

// GatewaySeeder re-seeds the SpiceDB gateway authorization tuples so a provider
// or model created at runtime is immediately servable by the fail-closed policy
// stages — which otherwise only see resources seeded at server startup.
type GatewaySeeder interface {
	SeedGatewayTuples(ctx context.Context) error
}

// GatewaySeederFunc adapts a plain function to GatewaySeeder.
type GatewaySeederFunc func(ctx context.Context) error

// SeedGatewayTuples implements GatewaySeeder.
func (f GatewaySeederFunc) SeedGatewayTuples(ctx context.Context) error { return f(ctx) }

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
func NewHandler(providers ProviderStoreInterface, models ModelStoreInterface, users UserStoreInterface, auditStore AuditStoreInterface, configStore ConfigStoreInterface, wizard *WizardHandler, vaultClient VaultClient) *Handler {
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

// WithGatewaySeeder wires a gateway tuple seeder so provider/model creates seed
// SpiceDB authorization tuples immediately (no server restart needed).
func (h *Handler) WithGatewaySeeder(s GatewaySeeder) *Handler {
	h.gatewaySeeder = s
	return h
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

	// Seed gateway ReBAC tuples so the new provider/models are servable without a
	// server restart (best-effort; the tuple bootstrap is idempotent).
	if h.gatewaySeeder != nil {
		if err := h.gatewaySeeder.SeedGatewayTuples(r.Context()); err != nil {
			slog.Warn("seed gateway tuples after provider create failed", "error", err, "provider_id", p.ID)
		}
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
	if revoker, ok := any(h.users).(interface {
		RevokeCredentials(context.Context, uuid.UUID) error
	}); ok {
		if err := revoker.RevokeCredentials(r.Context(), id); err != nil {
			slog.Error("suspend user: credential revocation failed", "error", err, "user_id", id)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "user suspended but credential revocation failed")
			return
		}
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
	if revoker, ok := any(h.users).(interface {
		RevokeCredentials(context.Context, uuid.UUID) error
	}); ok {
		if err := revoker.RevokeCredentials(r.Context(), id); err != nil {
			slog.Error("delete user: credential revocation failed", "error", err, "user_id", id)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "user deleted but credential revocation failed")
			return
		}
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

	// Insert model allowlist rows, parsing string cost fields to float64
	if len(req.Models) > 0 {
		configs := make([]ModelConfig, len(req.Models))
		for i, m := range req.Models {
			configs[i] = ModelConfig{
				ModelID:          m.ModelID,
				DisplayName:      m.DisplayName,
				IsEnabled:        m.IsEnabled,
				MaxContextTokens: m.MaxContextTokens,
			}
			if m.CostPerInputToken != nil {
				v, err := strconv.ParseFloat(*m.CostPerInputToken, 64)
				if err != nil || v < 0 {
					api.WriteError(w, http.StatusBadRequest, "INVALID_COST", fmt.Sprintf("invalid cost_per_input_token for model %s", m.ModelID))
					return
				}
				configs[i].CostPerInputToken = &v
			}
			if m.CostPerOutputToken != nil {
				v, err := strconv.ParseFloat(*m.CostPerOutputToken, 64)
				if err != nil || v < 0 {
					api.WriteError(w, http.StatusBadRequest, "INVALID_COST", fmt.Sprintf("invalid cost_per_output_token for model %s", m.ModelID))
					return
				}
				configs[i].CostPerOutputToken = &v
			}
		}
		if err := h.models.CreateModels(r.Context(), p.ID, configs); err != nil {
			slog.Error("create models failed", "error", err, "provider_id", p.ID)
			api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to save model config")
			return
		}
	}

	user := auth.UserFromContext(r.Context())
	if user != nil {
		appAudit.LogEvent(r.Context(), user.ID.String(), "user", "admin.provider.create", "provider", p.ID.String())
	}

	// Seed gateway ReBAC tuples so the new provider/models are servable without a
	// server restart (best-effort; the tuple bootstrap is idempotent).
	if h.gatewaySeeder != nil {
		if err := h.gatewaySeeder.SeedGatewayTuples(r.Context()); err != nil {
			slog.Warn("seed gateway tuples after provider create failed", "error", err, "provider_id", p.ID)
		}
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

	if h.wizard == nil || h.wizard.tester == nil {
		api.WriteError(w, http.StatusServiceUnavailable, "NOT_AVAILABLE", "model discovery not available in this mode")
		return
	}

	modelIDs, err := h.wizard.tester.TestProviderCredentials(r.Context(), provider.Type, creds)
	if err != nil {
		slog.Error("provider model discovery failed", "error", err)
		api.WriteError(w, http.StatusBadGateway, "DISCOVERY_FAILED", "failed to discover models")
		return
	}

	discovered := make([]ModelConfig, len(modelIDs))
	for i, id := range modelIDs {
		discovered[i] = ModelConfig{ModelID: id, DisplayName: id}
	}

	added, err := h.models.RefreshModels(r.Context(), id, discovered, provider.Type)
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

// HandleUpdateModel updates a single model's configuration including cost fields
func (h *Handler) HandleUpdateModel(w http.ResponseWriter, r *http.Request) {
	providerID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid provider ID")
		return
	}
	modelID := chi.URLParam(r, "modelId")
	if modelID == "" {
		api.WriteError(w, http.StatusBadRequest, "MISSING_MODEL_ID", "model ID is required")
		return
	}

	var req struct {
		DisplayName        string  `json:"display_name"`
		MaxContextTokens   *int    `json:"max_context_tokens"`
		IsEnabled          bool    `json:"is_enabled"`
		CostPerInputToken  *string `json:"cost_per_input_token"`
		CostPerOutputToken *string `json:"cost_per_output_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Parse and validate cost fields
	var costIn, costOut *float64
	if req.CostPerInputToken != nil {
		v, err := strconv.ParseFloat(*req.CostPerInputToken, 64)
		if err != nil || v < 0 {
			api.WriteError(w, http.StatusBadRequest, "INVALID_COST", "cost_per_input_token must be a non-negative number")
			return
		}
		costIn = &v
	}
	if req.CostPerOutputToken != nil {
		v, err := strconv.ParseFloat(*req.CostPerOutputToken, 64)
		if err != nil || v < 0 {
			api.WriteError(w, http.StatusBadRequest, "INVALID_COST", "cost_per_output_token must be a non-negative number")
			return
		}
		costOut = &v
	}

	// Read current state for audit diff
	oldModel, err := h.models.GetModel(r.Context(), providerID, modelID)
	if err != nil {
		slog.Error("get model failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to read model")
		return
	}
	if oldModel == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "model not found")
		return
	}

	if err := h.models.UpdateModel(r.Context(), providerID, modelID, req.DisplayName, req.MaxContextTokens, req.IsEnabled, costIn, costOut); err != nil {
		slog.Error("update model failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to update model")
		return
	}

	// Audit with old and new values
	user := auth.UserFromContext(r.Context())
	if user != nil {
		detail := map[string]any{
			"model_id":     modelID,
			"display_name": req.DisplayName,
			"is_enabled":   req.IsEnabled,
		}
		if oldModel.CostPerInputToken != nil {
			detail["old_cost_per_input_token"] = fmt.Sprintf("%.8f", *oldModel.CostPerInputToken)
		}
		if costIn != nil {
			detail["new_cost_per_input_token"] = fmt.Sprintf("%.8f", *costIn)
		}
		if oldModel.CostPerOutputToken != nil {
			detail["old_cost_per_output_token"] = fmt.Sprintf("%.8f", *oldModel.CostPerOutputToken)
		}
		if costOut != nil {
			detail["new_cost_per_output_token"] = fmt.Sprintf("%.8f", *costOut)
		}
		appAudit.LogEventWithDetail(r.Context(), user.ID.String(), "user", "admin.model.update", "model", modelID, detail)
	}

	// Return the updated model
	updated, err := h.models.GetModel(r.Context(), providerID, modelID)
	if err != nil || updated == nil {
		// Update succeeded but re-read failed — return minimal confirmation
		api.WriteJSON(w, http.StatusOK, map[string]string{"status": "updated"})
		return
	}
	api.WriteJSON(w, http.StatusOK, updated)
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
	r.Get("/admin/providers", h.HandleListProviders)
	r.Post("/admin/providers", h.HandleCreateProviderFull)
	r.Put("/admin/providers/{id}", h.HandleUpdateProvider)
	r.Delete("/admin/providers/{id}", h.HandleDeleteProvider)
	r.Post("/admin/providers/test", h.wizard.HandleTestProvider)
	r.Post("/admin/providers/{id}/refresh", h.HandleRefreshModels)
	r.Put("/admin/providers/{id}/enabled", h.HandleSetProviderEnabled)
	r.Get("/admin/providers/{id}/models", h.HandleListProviderModels)
	r.Put("/admin/providers/{id}/models/{modelId}", h.HandleUpdateModel)

	r.Get("/admin/users", h.HandleListUsers)
	r.Post("/admin/users/{id}/suspend", h.HandleSuspendUser)
	r.Post("/admin/users/{id}/activate", h.HandleActivateUser)
	r.Delete("/admin/users/{id}", h.HandleDeleteUser)
	r.Get("/admin/audit", h.HandleQueryAudit)

	r.Get("/admin/system/{key}", h.HandleGetConfig)
	r.Put("/admin/system/{key}", h.HandleSetConfig)
}
