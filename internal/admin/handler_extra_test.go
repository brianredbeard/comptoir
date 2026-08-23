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
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
)

// encryptionKeyForTest sets a deterministic key so the encrypted-DB credential
// fallback path in StoreCredentials succeeds without a live Vault.
func encryptionKeyForTest(t *testing.T) {
	t.Helper()
	t.Setenv("CHATPLATFORM_ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
}

func TestHandleListProviders_StoreError(t *testing.T) {
	h := NewHandler(&mockProviderStoreI{listErr: assert.AnError}, &mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
	req := httptest.NewRequest("GET", "/admin/providers", nil)
	w := httptest.NewRecorder()
	h.HandleListProviders(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandleSuspendUser_StoreError(t *testing.T) {
	h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{}, &mockUserStoreI{statusErr: assert.AnError}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
	id := uuid.New()
	req := requestWithID("POST", "/admin/users/"+id.String()+"/suspend", nil, "id", id.String())
	w := httptest.NewRecorder()
	h.HandleSuspendUser(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandleSuspendUser_InvalidID(t *testing.T) {
	h := newTestHandler()
	req := requestWithID("POST", "/admin/users/bad/suspend", nil, "id", "bad")
	w := httptest.NewRecorder()
	h.HandleSuspendUser(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleDeleteUser_StoreError(t *testing.T) {
	h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{}, &mockUserStoreI{deleteErr: assert.AnError}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
	id := uuid.New()
	req := requestWithID("DELETE", "/admin/users/"+id.String(), nil, "id", id.String())
	w := httptest.NewRecorder()
	h.HandleDeleteUser(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandleActivateUser_StoreError(t *testing.T) {
	h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{}, &mockUserStoreI{statusErr: assert.AnError}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
	id := uuid.New()
	req := requestWithID("POST", "/admin/users/"+id.String()+"/activate", nil, "id", id.String())
	w := httptest.NewRecorder()
	h.HandleActivateUser(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandleActivateUser_InvalidID(t *testing.T) {
	h := newTestHandler()
	req := requestWithID("POST", "/admin/users/bad/activate", nil, "id", "bad")
	w := httptest.NewRecorder()
	h.HandleActivateUser(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleDeleteUser_InvalidID(t *testing.T) {
	h := newTestHandler()
	req := requestWithID("DELETE", "/admin/users/bad", nil, "id", "bad")
	w := httptest.NewRecorder()
	h.HandleDeleteUser(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleQueryAudit_StoreError(t *testing.T) {
	h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{err: assert.AnError}, &mockConfigStoreI{}, nil, nil)
	req := httptest.NewRequest("GET", "/admin/audit", nil)
	w := httptest.NewRecorder()
	h.HandleQueryAudit(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandleSetConfig_Unauthorized(t *testing.T) {
	h := newTestHandler()
	req := requestWithID("PUT", "/admin/system/k", bytes.NewReader([]byte(`{"value":1}`)), "key", "k")
	// no user in context
	w := httptest.NewRecorder()
	h.HandleSetConfig(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandleSetConfig_InvalidBody(t *testing.T) {
	h := newTestHandler()
	req := requestWithID("PUT", "/admin/system/k", bytes.NewReader([]byte("bad")), "key", "k")
	req = req.WithContext(withAdmin(req.Context()))
	w := httptest.NewRecorder()
	h.HandleSetConfig(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleSetConfig_StoreError(t *testing.T) {
	h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{setErr: assert.AnError}, nil, nil)
	req := requestWithID("PUT", "/admin/system/k", bytes.NewReader([]byte(`{"value":1}`)), "key", "k")
	req = req.WithContext(withAdmin(req.Context()))
	w := httptest.NewRecorder()
	h.HandleSetConfig(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandleGetConfig_StoreError(t *testing.T) {
	h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{getErr: assert.AnError}, nil, nil)
	req := requestWithID("GET", "/admin/system/k", nil, "key", "k")
	w := httptest.NewRecorder()
	h.HandleGetConfig(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestHandleSetProviderEnabled_StoreError(t *testing.T) {
	h := NewHandler(&mockProviderStoreI{enabledErr: assert.AnError}, &mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
	id := uuid.New()
	body, _ := json.Marshal(map[string]bool{"enabled": true})
	req := requestWithID("PUT", "/admin/providers/"+id.String()+"/enabled", bytes.NewReader(body), "id", id.String())
	w := httptest.NewRecorder()
	h.HandleSetProviderEnabled(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandleUpdateProvider_StoreError(t *testing.T) {
	id := uuid.New()
	h := NewHandler(&mockProviderStoreI{updateErr: assert.AnError}, &mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
	body, _ := json.Marshal(ModelProvider{Name: "x", Type: "openai"})
	req := requestWithID("PUT", "/admin/providers/"+id.String(), bytes.NewReader(body), "id", id.String())
	w := httptest.NewRecorder()
	h.HandleUpdateProvider(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandleDeleteProvider_StoreError(t *testing.T) {
	id := uuid.New()
	h := NewHandler(&mockProviderStoreI{deleteErr: assert.AnError}, &mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
	req := requestWithID("DELETE", "/admin/providers/"+id.String(), nil, "id", id.String())
	w := httptest.NewRecorder()
	h.HandleDeleteProvider(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandleListProviderModels_StoreError(t *testing.T) {
	id := uuid.New()
	h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{listModelsErr: assert.AnError}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
	req := requestWithID("GET", "/admin/providers/"+id.String()+"/models", nil, "id", id.String())
	w := httptest.NewRecorder()
	h.HandleListProviderModels(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandleCreateProviderFull_Success(t *testing.T) {
	encryptionKeyForTest(t)
	h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, &WizardHandler{}, nil)

	cin := "0.000003"
	req := CreateProviderRequest{
		Name: "openai-prod",
		Type: "openai",
		Models: []ModelConfigWire{
			{ModelID: "gpt-4o", DisplayName: "GPT-4o", IsEnabled: true, CostPerInputToken: &cin},
		},
	}
	body, _ := json.Marshal(req)
	r := httptest.NewRequest("POST", "/admin/providers", bytes.NewReader(body))
	r = r.WithContext(withAdmin(r.Context()))
	w := httptest.NewRecorder()
	h.HandleCreateProviderFull(w, r)
	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestHandleCreateProviderFull_InvalidCost(t *testing.T) {
	encryptionKeyForTest(t)
	h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, &WizardHandler{}, nil)

	bad := "not-a-number"
	req := CreateProviderRequest{
		Name:   "openai-prod",
		Type:   "openai",
		Models: []ModelConfigWire{{ModelID: "gpt-4o", DisplayName: "GPT-4o", CostPerInputToken: &bad}},
	}
	body, _ := json.Marshal(req)
	r := httptest.NewRequest("POST", "/admin/providers", bytes.NewReader(body))
	r = r.WithContext(withAdmin(r.Context()))
	w := httptest.NewRecorder()
	h.HandleCreateProviderFull(w, r)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleCreateProviderFull_CreateError(t *testing.T) {
	encryptionKeyForTest(t)
	h := NewHandler(&mockProviderStoreI{createErr: assert.AnError}, &mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, &WizardHandler{}, nil)

	req := CreateProviderRequest{Name: "openai-prod", Type: "openai"}
	body, _ := json.Marshal(req)
	r := httptest.NewRequest("POST", "/admin/providers", bytes.NewReader(body))
	r = r.WithContext(withAdmin(r.Context()))
	w := httptest.NewRecorder()
	h.HandleCreateProviderFull(w, r)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandleCreateProviderFull_CreateModelsError(t *testing.T) {
	encryptionKeyForTest(t)
	h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{createErr: assert.AnError}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, &WizardHandler{}, nil)

	req := CreateProviderRequest{
		Name:   "openai-prod",
		Type:   "openai",
		Models: []ModelConfigWire{{ModelID: "gpt-4o", DisplayName: "GPT-4o"}},
	}
	body, _ := json.Marshal(req)
	r := httptest.NewRequest("POST", "/admin/providers", bytes.NewReader(body))
	r = r.WithContext(withAdmin(r.Context()))
	w := httptest.NewRecorder()
	h.HandleCreateProviderFull(w, r)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandleRefreshModels_Success(t *testing.T) {
	id := uuid.New()
	provider := &ModelProvider{ID: id, Name: "openai-prod", Type: "openai"}
	wizard := NewWizardHandler(&mockProviderTester{modelIDs: []string{"gpt-4o", "gpt-4o-mini"}})
	h := NewHandler(
		&mockProviderStoreI{providers: []*ModelProvider{provider}},
		&mockModelStoreI{refreshAdded: 2},
		&mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, wizard, nil,
	)
	req := requestWithID("POST", "/admin/providers/"+id.String()+"/refresh", nil, "id", id.String())
	req = req.WithContext(withAdmin(req.Context()))
	w := httptest.NewRecorder()
	h.HandleRefreshModels(w, req)
	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	assert.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	assert.EqualValues(t, 2, resp["added"])
	assert.EqualValues(t, 2, resp["total_models"])
}

func TestHandleRefreshModels_CredsError(t *testing.T) {
	id := uuid.New()
	provider := &ModelProvider{ID: id, Name: "openai-prod", Type: "openai"}
	wizard := NewWizardHandler(&mockProviderTester{})
	h := NewHandler(
		&mockProviderStoreI{providers: []*ModelProvider{provider}, credsErr: assert.AnError},
		&mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, wizard, nil,
	)
	req := requestWithID("POST", "/admin/providers/"+id.String()+"/refresh", nil, "id", id.String())
	req = req.WithContext(withAdmin(req.Context()))
	w := httptest.NewRecorder()
	h.HandleRefreshModels(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandleRefreshModels_NoTester(t *testing.T) {
	id := uuid.New()
	provider := &ModelProvider{ID: id, Name: "openai-prod", Type: "openai"}
	h := NewHandler(
		&mockProviderStoreI{providers: []*ModelProvider{provider}},
		&mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{},
		&WizardHandler{}, nil, // wizard with nil tester
	)
	req := requestWithID("POST", "/admin/providers/"+id.String()+"/refresh", nil, "id", id.String())
	req = req.WithContext(withAdmin(req.Context()))
	w := httptest.NewRecorder()
	h.HandleRefreshModels(w, req)
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestHandleRefreshModels_DiscoveryError(t *testing.T) {
	id := uuid.New()
	provider := &ModelProvider{ID: id, Name: "openai-prod", Type: "openai"}
	wizard := NewWizardHandler(&mockProviderTester{err: assert.AnError})
	h := NewHandler(
		&mockProviderStoreI{providers: []*ModelProvider{provider}},
		&mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, wizard, nil,
	)
	req := requestWithID("POST", "/admin/providers/"+id.String()+"/refresh", nil, "id", id.String())
	req = req.WithContext(withAdmin(req.Context()))
	w := httptest.NewRecorder()
	h.HandleRefreshModels(w, req)
	assert.Equal(t, http.StatusBadGateway, w.Code)
}

func TestHandleRefreshModels_RefreshStoreError(t *testing.T) {
	id := uuid.New()
	provider := &ModelProvider{ID: id, Name: "openai-prod", Type: "openai"}
	wizard := NewWizardHandler(&mockProviderTester{modelIDs: []string{"gpt-4o"}})
	h := NewHandler(
		&mockProviderStoreI{providers: []*ModelProvider{provider}},
		&mockModelStoreI{refreshErr: assert.AnError},
		&mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, wizard, nil,
	)
	req := requestWithID("POST", "/admin/providers/"+id.String()+"/refresh", nil, "id", id.String())
	req = req.WithContext(withAdmin(req.Context()))
	w := httptest.NewRecorder()
	h.HandleRefreshModels(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandleUpdateModel_MissingModelID(t *testing.T) {
	id := uuid.New()
	h := newTestHandler()
	req := requestWithID("PUT", "/admin/providers/"+id.String()+"/models/", bytes.NewReader([]byte("{}")), "id", id.String())
	// modelId param intentionally empty
	w := httptest.NewRecorder()
	h.HandleUpdateModel(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleUpdateModel_UpdateStoreError(t *testing.T) {
	providerID := uuid.New()
	existing := &ProviderModel{ID: uuid.New(), ProviderID: providerID, ModelID: "gpt-4o", DisplayName: "GPT-4o", IsEnabled: true}
	h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{models: []*ProviderModel{existing}, updateErr: assert.AnError}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, nil, nil)
	body, _ := json.Marshal(map[string]any{"display_name": "X", "is_enabled": true})
	r := httptest.NewRequest("PUT", "/admin/providers/"+providerID.String()+"/models/gpt-4o", bytes.NewReader(body))
	r = r.WithContext(withAdmin(r.Context()))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", providerID.String())
	rctx.URLParams.Add("modelId", "gpt-4o")
	r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	h.HandleUpdateModel(w, r)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

// --- profile handler ---

func TestHandleAdminUpdateProfile(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		store := &mockProfileStore{}
		h := NewProfileHandler(store)
		userID := uuid.New()
		body, _ := json.Marshal(map[string]string{"default_cost_center": "ENG-1"})
		req := requestWithID("PUT", "/admin/users/"+userID.String()+"/profile", bytes.NewReader(body), "userId", userID.String())
		req = req.WithContext(withAdmin(req.Context()))
		w := httptest.NewRecorder()
		h.HandleAdminUpdateProfile(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, userID, store.updatedUserID)
		assert.Equal(t, "ENG-1", store.updatedCostCenter)
	})

	t.Run("invalid id", func(t *testing.T) {
		h := NewProfileHandler(&mockProfileStore{})
		req := requestWithID("PUT", "/admin/users/bad/profile", bytes.NewReader([]byte("{}")), "userId", "bad")
		w := httptest.NewRecorder()
		h.HandleAdminUpdateProfile(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid body", func(t *testing.T) {
		h := NewProfileHandler(&mockProfileStore{})
		userID := uuid.New()
		req := requestWithID("PUT", "/admin/users/"+userID.String()+"/profile", bytes.NewReader([]byte("bad")), "userId", userID.String())
		w := httptest.NewRecorder()
		h.HandleAdminUpdateProfile(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("store error", func(t *testing.T) {
		h := NewProfileHandler(&mockProfileStore{updateErr: assert.AnError})
		userID := uuid.New()
		body, _ := json.Marshal(map[string]string{"default_cost_center": "ENG-1"})
		req := requestWithID("PUT", "/admin/users/"+userID.String()+"/profile", bytes.NewReader(body), "userId", userID.String())
		req = req.WithContext(withAdmin(req.Context()))
		w := httptest.NewRecorder()
		h.HandleAdminUpdateProfile(w, req)
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestProfileHandler_RegisterRoutes(t *testing.T) {
	h := NewProfileHandler(&mockProfileStore{})
	r := chi.NewRouter()
	h.RegisterRoutes(r)

	// PATCH /users/me is registered and reachable
	req := httptest.NewRequest("PATCH", "/users/me", bytes.NewReader([]byte(`{"default_cost_center":"X"}`)))
	req = req.WithContext(auth.WithUser(req.Context(), &models.User{ID: uuid.New()}))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

// --- helpers ---

func withAdmin(ctx context.Context) context.Context {
	return auth.WithUser(ctx, &models.User{ID: uuid.New(), Groups: []string{"platform-admins"}})
}

func requestWithID(method, target string, body *bytes.Reader, key, val string) *http.Request {
	var req *http.Request
	if body != nil {
		req = httptest.NewRequest(method, target, body)
	} else {
		req = httptest.NewRequest(method, target, nil)
	}
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add(key, val)
	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}

// TestHandleCreateProviderFull_SeedsGatewayTuples verifies a provider created at
// runtime seeds gateway ReBAC tuples so it is servable without a server restart.
func TestHandleCreateProviderFull_SeedsGatewayTuples(t *testing.T) {
	encryptionKeyForTest(t)
	seeded := false
	h := NewHandler(&mockProviderStoreI{}, &mockModelStoreI{}, &mockUserStoreI{}, &mockAuditStoreI{}, &mockConfigStoreI{}, &WizardHandler{}, nil).
		WithGatewaySeeder(GatewaySeederFunc(func(context.Context) error { seeded = true; return nil }))

	cin := "0"
	req := CreateProviderRequest{
		Name: "ollama-local", Type: "openai",
		Models: []ModelConfigWire{{ModelID: "llama3.1:latest", DisplayName: "Llama", IsEnabled: true, CostPerInputToken: &cin}},
	}
	body, _ := json.Marshal(req)
	r := httptest.NewRequest("POST", "/admin/providers", bytes.NewReader(body))
	r = r.WithContext(withAdmin(r.Context()))
	w := httptest.NewRecorder()

	h.HandleCreateProviderFull(w, r)

	assert.Equal(t, http.StatusCreated, w.Code)
	assert.True(t, seeded, "provider create must seed gateway tuples so it serves without a restart")
}
