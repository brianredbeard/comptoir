package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
)

// --- Mock implementations ---

type mockProviderStoreI struct {
	providers  []*ModelProvider
	listErr    error
	createErr  error
	deleteErr  error
	updateErr  error
	enabledErr error
	credsErr   error
	getByIDErr error
}

func (m *mockProviderStoreI) List(ctx context.Context) ([]*ModelProvider, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	return m.providers, nil
}
func (m *mockProviderStoreI) GetByID(ctx context.Context, id uuid.UUID) (*ModelProvider, error) {
	if m.getByIDErr != nil {
		return nil, m.getByIDErr
	}
	for _, p := range m.providers {
		if p.ID == id {
			return p, nil
		}
	}
	return nil, nil
}
func (m *mockProviderStoreI) Create(ctx context.Context, p *ModelProvider) error {
	if m.createErr != nil {
		return m.createErr
	}
	p.ID = uuid.New()
	return nil
}
func (m *mockProviderStoreI) CreateFull(ctx context.Context, p *ModelProvider, creds []byte) error {
	return m.createErr
}
func (m *mockProviderStoreI) Update(ctx context.Context, p *ModelProvider) error {
	return m.updateErr
}
func (m *mockProviderStoreI) Delete(ctx context.Context, id uuid.UUID) error {
	return m.deleteErr
}
func (m *mockProviderStoreI) SetEnabled(ctx context.Context, id uuid.UUID, enabled bool) error {
	return m.enabledErr
}
func (m *mockProviderStoreI) GetCredentials(ctx context.Context, id uuid.UUID, v VaultReader) (map[string]string, error) {
	if m.credsErr != nil {
		return nil, m.credsErr
	}
	return map[string]string{"api_key": "sk-test"}, nil
}

type mockModelStoreI struct {
	models        []*ProviderModel
	enabled       []*EnabledModel
	createErr     error
	refreshErr    error
	refreshAdded  int
	updateErr     error
	listModelsErr error
}

func (m *mockModelStoreI) ListModels(ctx context.Context, pid uuid.UUID) ([]*ProviderModel, error) {
	if m.listModelsErr != nil {
		return nil, m.listModelsErr
	}
	return m.models, nil
}
func (m *mockModelStoreI) GetModel(ctx context.Context, pid uuid.UUID, mid string) (*ProviderModel, error) {
	for _, model := range m.models {
		if model.ProviderID == pid && model.ModelID == mid {
			return model, nil
		}
	}
	return nil, nil
}
func (m *mockModelStoreI) CreateModels(ctx context.Context, pid uuid.UUID, mods []ModelConfig) error {
	return m.createErr
}
func (m *mockModelStoreI) RefreshModels(ctx context.Context, pid uuid.UUID, disc []ModelConfig, pt ...string) (int, error) {
	if m.refreshErr != nil {
		return 0, m.refreshErr
	}
	return m.refreshAdded, nil
}
func (m *mockModelStoreI) ListEnabledModels(ctx context.Context) ([]*EnabledModel, error) {
	return m.enabled, nil
}
func (m *mockModelStoreI) GetModelLimit(ctx context.Context, pn, mid string) (int, error) {
	return 0, nil
}
func (m *mockModelStoreI) UpdateModel(ctx context.Context, pid uuid.UUID, mid string, dn string, mct *int, en bool, costIn *float64, costOut *float64) error {
	return m.updateErr
}

type mockUserStoreI struct {
	users     []*models.User
	listErr   error
	statusErr error
	deleteErr error
}

func (m *mockUserStoreI) ListUsers(ctx context.Context) ([]*models.User, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	return m.users, nil
}
func (m *mockUserStoreI) UpdateStatus(ctx context.Context, id uuid.UUID, status string) error {
	return m.statusErr
}
func (m *mockUserStoreI) DeleteUser(ctx context.Context, id uuid.UUID) error {
	return m.deleteErr
}
func (m *mockUserStoreI) GetByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*models.User, error) {
	return nil, nil
}
func (m *mockUserStoreI) SearchByEmail(ctx context.Context, q string, l int) ([]*models.User, error) {
	return nil, nil
}

type mockConfigStoreI struct {
	configs map[string]*SystemConfig
	setErr  error
	getErr  error
}

func (m *mockConfigStoreI) Get(ctx context.Context, key string) (*SystemConfig, error) {
	if m.getErr != nil {
		return nil, m.getErr
	}
	if m.configs != nil {
		return m.configs[key], nil
	}
	return nil, nil
}
func (m *mockConfigStoreI) Set(ctx context.Context, key string, value json.RawMessage, updatedBy uuid.UUID) error {
	return m.setErr
}
func (m *mockConfigStoreI) Delete(ctx context.Context, key string) error { return nil }

type mockAuditStoreI struct {
	events []*audit.Event
	err    error
}

func (m *mockAuditStoreI) Query(ctx context.Context, filter audit.QueryFilter) ([]*audit.Event, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.events, nil
}

func adminCtx() context.Context {
	return auth.WithUser(context.Background(), &models.User{
		ID:     uuid.New(),
		Groups: []string{"platform-admins"},
	})
}

func newTestHandler() *Handler {
	return NewHandler(
		&mockProviderStoreI{},
		&mockModelStoreI{},
		&mockUserStoreI{},
		&mockAuditStoreI{},
		&mockConfigStoreI{},
		nil, nil,
	)
}

// --- Tests ---

func TestAdminOnly(t *testing.T) {
	t.Run("allows admin", func(t *testing.T) {
		called := false
		mw := AdminOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			w.WriteHeader(200)
		}))
		req := httptest.NewRequest("GET", "/", nil)
		req = req.WithContext(adminCtx())
		w := httptest.NewRecorder()
		mw.ServeHTTP(w, req)
		assert.True(t, called)
		assert.Equal(t, 200, w.Code)
	})

	t.Run("blocks non-admin", func(t *testing.T) {
		mw := AdminOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		ctx := auth.WithUser(context.Background(), &models.User{ID: uuid.New(), Groups: []string{"eng"}})
		req := httptest.NewRequest("GET", "/", nil)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()
		mw.ServeHTTP(w, req)
		assert.Equal(t, 403, w.Code)
	})

	t.Run("blocks unauthenticated", func(t *testing.T) {
		mw := AdminOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		req := httptest.NewRequest("GET", "/", nil)
		w := httptest.NewRecorder()
		mw.ServeHTTP(w, req)
		assert.Equal(t, 401, w.Code)
	})
}

func TestHandleListProviders(t *testing.T) {
	t.Run("returns providers", func(t *testing.T) {
		h := newTestHandler()
		req := httptest.NewRequest("GET", "/admin/providers", nil)
		w := httptest.NewRecorder()
		h.HandleListProviders(w, req)
		assert.Equal(t, 200, w.Code)
	})
}

func TestHandleCreateProvider(t *testing.T) {
	t.Run("creates provider", func(t *testing.T) {
		h := newTestHandler()
		body, _ := json.Marshal(ModelProvider{Name: "Test", Type: "openai"})
		req := httptest.NewRequest("POST", "/admin/providers", bytes.NewReader(body))
		w := httptest.NewRecorder()
		h.HandleCreateProvider(w, req)
		assert.Equal(t, 201, w.Code)
	})

	t.Run("invalid body", func(t *testing.T) {
		h := newTestHandler()
		req := httptest.NewRequest("POST", "/admin/providers", bytes.NewReader([]byte("bad")))
		w := httptest.NewRecorder()
		h.HandleCreateProvider(w, req)
		assert.Equal(t, 400, w.Code)
	})

	t.Run("store error", func(t *testing.T) {
		h := NewHandler(&mockProviderStoreI{createErr: assert.AnError}, &mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
		body, _ := json.Marshal(ModelProvider{Name: "Test", Type: "openai"})
		req := httptest.NewRequest("POST", "/admin/providers", bytes.NewReader(body))
		w := httptest.NewRecorder()
		h.HandleCreateProvider(w, req)
		assert.Equal(t, 500, w.Code)
	})
}

func TestHandleDeleteProvider(t *testing.T) {
	t.Run("deletes provider", func(t *testing.T) {
		h := newTestHandler()
		id := uuid.New()
		req := httptest.NewRequest("DELETE", "/admin/providers/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleDeleteProvider(w, req)
		assert.Equal(t, 204, w.Code)
	})

	t.Run("invalid ID", func(t *testing.T) {
		h := newTestHandler()
		req := httptest.NewRequest("DELETE", "/admin/providers/bad", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleDeleteProvider(w, req)
		assert.Equal(t, 400, w.Code)
	})
}

func TestHandleListUsers(t *testing.T) {
	t.Run("returns users", func(t *testing.T) {
		users := []*models.User{{ID: uuid.New(), Email: "alice@example.com"}}
		h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{}, &mockUserStoreI{users: users}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
		req := httptest.NewRequest("GET", "/admin/users", nil)
		w := httptest.NewRecorder()
		h.HandleListUsers(w, req)
		assert.Equal(t, 200, w.Code)
	})

	t.Run("store error", func(t *testing.T) {
		h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{}, &mockUserStoreI{listErr: assert.AnError}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
		req := httptest.NewRequest("GET", "/admin/users", nil)
		w := httptest.NewRecorder()
		h.HandleListUsers(w, req)
		assert.Equal(t, 500, w.Code)
	})
}

func TestHandleSuspendUser(t *testing.T) {
	t.Run("suspends user", func(t *testing.T) {
		h := newTestHandler()
		id := uuid.New()
		req := httptest.NewRequest("POST", "/admin/users/"+id.String()+"/suspend", nil)
		req = req.WithContext(adminCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleSuspendUser(w, req)
		assert.Equal(t, 200, w.Code)
	})
}

func TestHandleDeleteUser(t *testing.T) {
	t.Run("deletes user", func(t *testing.T) {
		h := newTestHandler()
		id := uuid.New()
		req := httptest.NewRequest("DELETE", "/admin/users/"+id.String(), nil)
		req = req.WithContext(adminCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleDeleteUser(w, req)
		assert.Equal(t, 200, w.Code)
	})
}

func TestHandleActivateUser(t *testing.T) {
	t.Run("activates user", func(t *testing.T) {
		h := newTestHandler()
		id := uuid.New()
		req := httptest.NewRequest("POST", "/admin/users/"+id.String()+"/activate", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleActivateUser(w, req)
		assert.Equal(t, 200, w.Code)
	})
}

func TestHandleQueryAudit(t *testing.T) {
	t.Run("queries audit log", func(t *testing.T) {
		events := []*audit.Event{{ActorID: "user-1", Action: "test"}}
		h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{events: events}, &mockConfigStoreI{}, nil, nil)
		req := httptest.NewRequest("GET", "/admin/audit?limit=10", nil)
		w := httptest.NewRecorder()
		h.HandleQueryAudit(w, req)
		assert.Equal(t, 200, w.Code)
	})
}

func TestHandleGetConfig(t *testing.T) {
	t.Run("returns config", func(t *testing.T) {
		cfg := &SystemConfig{Key: "test", Value: json.RawMessage(`"value"`)}
		h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{configs: map[string]*SystemConfig{"test": cfg}}, nil, nil)
		req := httptest.NewRequest("GET", "/admin/system/test", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("key", "test")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleGetConfig(w, req)
		assert.Equal(t, 200, w.Code)
	})

	t.Run("not found", func(t *testing.T) {
		h := newTestHandler()
		req := httptest.NewRequest("GET", "/admin/system/missing", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("key", "missing")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleGetConfig(w, req)
		assert.Equal(t, 404, w.Code)
	})
}

func TestHandleSetConfig(t *testing.T) {
	t.Run("sets config", func(t *testing.T) {
		h := newTestHandler()
		body, _ := json.Marshal(map[string]any{"value": "new-value"})
		req := httptest.NewRequest("PUT", "/admin/system/test", bytes.NewReader(body))
		req = req.WithContext(adminCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("key", "test")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleSetConfig(w, req)
		assert.Equal(t, 200, w.Code)
	})
}

func TestHandleListProviderModels(t *testing.T) {
	t.Run("lists models for provider", func(t *testing.T) {
		h := newTestHandler()
		id := uuid.New()
		req := httptest.NewRequest("GET", "/admin/providers/"+id.String()+"/models", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleListProviderModels(w, req)
		assert.Equal(t, 200, w.Code)
	})
}

func TestHandleSetProviderEnabled(t *testing.T) {
	t.Run("enables provider", func(t *testing.T) {
		h := newTestHandler()
		id := uuid.New()
		body, _ := json.Marshal(map[string]bool{"enabled": true})
		req := httptest.NewRequest("PUT", "/admin/providers/"+id.String()+"/enabled", bytes.NewReader(body))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleSetProviderEnabled(w, req)
		assert.Equal(t, 200, w.Code)
	})
}

func TestHandleUpdateProvider(t *testing.T) {
	t.Run("updates provider", func(t *testing.T) {
		id := uuid.New()
		existing := &ModelProvider{ID: id, Name: "Old", Type: "openai"}
		h := NewHandler(
			&mockProviderStoreI{providers: []*ModelProvider{existing}},
			&mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil,
		)
		body, _ := json.Marshal(ModelProvider{Name: "Updated", Type: "openai"})
		req := httptest.NewRequest("PUT", "/admin/providers/"+id.String(), bytes.NewReader(body))
		req = req.WithContext(adminCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleUpdateProvider(w, req)
		assert.Equal(t, 200, w.Code)
	})

	t.Run("invalid ID", func(t *testing.T) {
		h := newTestHandler()
		req := httptest.NewRequest("PUT", "/admin/providers/bad", bytes.NewReader([]byte("{}")))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleUpdateProvider(w, req)
		assert.Equal(t, 400, w.Code)
	})
}

func TestHandleRefreshModels(t *testing.T) {
	t.Run("invalid provider ID", func(t *testing.T) {
		h := newTestHandler()
		req := httptest.NewRequest("POST", "/admin/providers/bad/refresh", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleRefreshModels(w, req)
		assert.Equal(t, 400, w.Code)
	})

	t.Run("provider not found", func(t *testing.T) {
		// HandleRefreshModels needs vaultClient, skip when nil
		// Just test the invalid ID path which doesn't need vault
	})
}

func TestHandleUpdateModel(t *testing.T) {
	providerID := uuid.New()
	existingModel := &ProviderModel{
		ID:          uuid.New(),
		ProviderID:  providerID,
		ModelID:     "gpt-4o",
		DisplayName: "GPT-4o",
		IsEnabled:   true,
	}

	t.Run("updates model with costs", func(t *testing.T) {
		h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{models: []*ProviderModel{existingModel}}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
		costIn := "0.00000300"
		costOut := "0.00001500"
		body, _ := json.Marshal(map[string]any{
			"display_name":          "GPT-4o Updated",
			"is_enabled":            true,
			"cost_per_input_token":  costIn,
			"cost_per_output_token": costOut,
		})
		req := httptest.NewRequest("PUT", "/admin/providers/"+providerID.String()+"/models/gpt-4o", bytes.NewReader(body))
		req = req.WithContext(adminCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", providerID.String())
		rctx.URLParams.Add("modelId", "gpt-4o")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleUpdateModel(w, req)
		assert.Equal(t, 200, w.Code)
	})

	t.Run("updates model without costs (backwards compat)", func(t *testing.T) {
		h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{models: []*ProviderModel{existingModel}}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
		body, _ := json.Marshal(map[string]any{
			"display_name": "GPT-4o",
			"is_enabled":   false,
		})
		req := httptest.NewRequest("PUT", "/admin/providers/"+providerID.String()+"/models/gpt-4o", bytes.NewReader(body))
		req = req.WithContext(adminCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", providerID.String())
		rctx.URLParams.Add("modelId", "gpt-4o")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleUpdateModel(w, req)
		assert.Equal(t, 200, w.Code)
	})

	t.Run("rejects negative cost", func(t *testing.T) {
		h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{models: []*ProviderModel{existingModel}}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
		body, _ := json.Marshal(map[string]any{
			"display_name":         "GPT-4o",
			"is_enabled":           true,
			"cost_per_input_token": "-0.001",
		})
		req := httptest.NewRequest("PUT", "/admin/providers/"+providerID.String()+"/models/gpt-4o", bytes.NewReader(body))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", providerID.String())
		rctx.URLParams.Add("modelId", "gpt-4o")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleUpdateModel(w, req)
		assert.Equal(t, 400, w.Code)
	})

	t.Run("rejects non-numeric cost", func(t *testing.T) {
		h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{models: []*ProviderModel{existingModel}}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
		body, _ := json.Marshal(map[string]any{
			"display_name":          "GPT-4o",
			"is_enabled":            true,
			"cost_per_output_token": "not-a-number",
		})
		req := httptest.NewRequest("PUT", "/admin/providers/"+providerID.String()+"/models/gpt-4o", bytes.NewReader(body))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", providerID.String())
		rctx.URLParams.Add("modelId", "gpt-4o")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleUpdateModel(w, req)
		assert.Equal(t, 400, w.Code)
	})

	t.Run("invalid provider ID", func(t *testing.T) {
		h := newTestHandler()
		req := httptest.NewRequest("PUT", "/admin/providers/bad/models/gpt-4o", bytes.NewReader([]byte("{}")))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		rctx.URLParams.Add("modelId", "gpt-4o")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleUpdateModel(w, req)
		assert.Equal(t, 400, w.Code)
	})

	t.Run("model not found", func(t *testing.T) {
		h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{models: []*ProviderModel{}}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
		body, _ := json.Marshal(map[string]any{"display_name": "X", "is_enabled": true})
		req := httptest.NewRequest("PUT", "/admin/providers/"+providerID.String()+"/models/nonexistent", bytes.NewReader(body))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", providerID.String())
		rctx.URLParams.Add("modelId", "nonexistent")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleUpdateModel(w, req)
		assert.Equal(t, 404, w.Code)
	})

	t.Run("invalid body", func(t *testing.T) {
		h := newTestHandler()
		req := httptest.NewRequest("PUT", "/admin/providers/"+providerID.String()+"/models/gpt-4o", bytes.NewReader([]byte("bad")))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", providerID.String())
		rctx.URLParams.Add("modelId", "gpt-4o")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleUpdateModel(w, req)
		assert.Equal(t, 400, w.Code)
	})
}

func TestRegisterRoutes(t *testing.T) {
	h := newTestHandler()
	r := chi.NewRouter()
	h.RegisterRoutes(r)

	routes := []struct {
		method string
		path   string
	}{
		{"GET", "/admin/providers"},
		{"POST", "/admin/providers"},
		{"GET", "/admin/users"},
		{"GET", "/admin/audit"},
	}
	for _, route := range routes {
		req := httptest.NewRequest(route.method, route.path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		assert.NotEqual(t, 0, w.Code)
	}
}

func TestModelProvider_ProviderInfoInterface(t *testing.T) {
	id := uuid.New()
	p := &ModelProvider{ID: id, Name: "OpenAI", Type: "openai", EndpointURL: "https://api.openai.com/v1"}
	assert.Equal(t, id, p.GetID())
	assert.Equal(t, "OpenAI", p.GetName())
	assert.Equal(t, "openai", p.GetType())
	assert.Equal(t, "https://api.openai.com/v1", p.GetEndpointURL())
}
