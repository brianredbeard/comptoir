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
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func intPtr(v int) *int { return &v }

func adminContext() context.Context {
	return auth.WithUser(context.Background(), &models.User{
		ID:     uuid.New(),
		Groups: []string{"platform-admins"},
	})
}

// mockVaultWriter implements VaultWriter for testing
type mockVaultWriter struct {
	secrets map[string]map[string]interface{}
	err     error
}

func (m *mockVaultWriter) SetSecret(path string, data map[string]interface{}) error {
	if m.err != nil {
		return m.err
	}
	if m.secrets == nil {
		m.secrets = make(map[string]map[string]interface{})
	}
	m.secrets[path] = data
	return nil
}

func TestHandleCreateProviderFull_MissingFields(t *testing.T) {
	h := &Handler{wizard: &WizardHandler{}}

	body, _ := json.Marshal(CreateProviderRequest{Name: "", Type: ""})
	req := httptest.NewRequest("POST", "/admin/providers", bytes.NewReader(body))
	req = req.WithContext(adminContext())
	w := httptest.NewRecorder()

	h.HandleCreateProviderFull(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleCreateProviderFull_InvalidBody(t *testing.T) {
	h := &Handler{wizard: &WizardHandler{}}

	req := httptest.NewRequest("POST", "/admin/providers", bytes.NewReader([]byte("bad")))
	req = req.WithContext(adminContext())
	w := httptest.NewRecorder()

	h.HandleCreateProviderFull(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleSetProviderEnabled_InvalidID(t *testing.T) {
	h := &Handler{}

	body, _ := json.Marshal(map[string]bool{"enabled": true})
	req := httptest.NewRequest("PUT", "/admin/providers/bad-uuid/enabled", bytes.NewReader(body))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "bad-uuid")
	req = req.WithContext(context.WithValue(adminContext(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()

	h.HandleSetProviderEnabled(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleSetProviderEnabled_InvalidBody(t *testing.T) {
	h := &Handler{}
	id := uuid.New()

	req := httptest.NewRequest("PUT", "/admin/providers/"+id.String()+"/enabled", bytes.NewReader([]byte("bad")))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id.String())
	req = req.WithContext(context.WithValue(adminContext(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()

	h.HandleSetProviderEnabled(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleListProviderModels_InvalidID(t *testing.T) {
	h := &Handler{}

	req := httptest.NewRequest("GET", "/admin/providers/bad/models", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "bad")
	req = req.WithContext(context.WithValue(adminContext(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()

	h.HandleListProviderModels(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestStoreCredentials_VaultSuccess(t *testing.T) {
	vault := &mockVaultWriter{}
	creds := map[string]string{"api_key": "sk-test"}

	vaultPath, encrypted, err := StoreCredentials(context.Background(), vault, "openai-prod", creds)
	require.NoError(t, err)
	assert.Equal(t, "secret/data/chatplatform/providers/openai-prod", vaultPath)
	assert.Nil(t, encrypted)
	assert.Equal(t, "sk-test", vault.secrets[vaultPath]["api_key"])
}

func TestStoreCredentials_VaultFail_FallsBackToEncrypted(t *testing.T) {
	vault := &mockVaultWriter{err: assert.AnError}
	creds := map[string]string{"api_key": "sk-test"}

	// Set encryption key for fallback
	t.Setenv("CHATPLATFORM_ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")

	vaultPath, encrypted, err := StoreCredentials(context.Background(), vault, "openai-prod", creds)
	require.NoError(t, err)
	assert.Empty(t, vaultPath)
	assert.NotNil(t, encrypted)
	assert.True(t, len(encrypted) > 0)
}

func TestStoreCredentials_NilVault_FallsBackToEncrypted(t *testing.T) {
	creds := map[string]string{"api_key": "sk-test"}

	t.Setenv("CHATPLATFORM_ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")

	vaultPath, encrypted, err := StoreCredentials(context.Background(), nil, "openai-prod", creds)
	require.NoError(t, err)
	assert.Empty(t, vaultPath)
	assert.NotNil(t, encrypted)
}

func TestHandleUpdateProvider_InvalidID(t *testing.T) {
	h := &Handler{}

	req := httptest.NewRequest("PUT", "/admin/providers/bad-uuid", bytes.NewReader([]byte("{}")))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "bad-uuid")
	req = req.WithContext(context.WithValue(adminContext(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()

	h.HandleUpdateProvider(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleUpdateProvider_InvalidBody(t *testing.T) {
	h := &Handler{}
	id := uuid.New()

	req := httptest.NewRequest("PUT", "/admin/providers/"+id.String(), bytes.NewReader([]byte("bad")))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id.String())
	req = req.WithContext(context.WithValue(adminContext(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()

	h.HandleUpdateProvider(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestRefreshModels_InternalProviderDefaultsEnabled(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &ModelStore{pool: mock}
	providerID := uuid.New()

	// vLLM provider — models should default to enabled (true)
	mock.ExpectExec("INSERT INTO provider_models").
		WithArgs(providerID, "test-model", "test-model", true).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	added, err := store.RefreshModels(context.Background(), providerID, []ModelConfig{
		{ModelID: "test-model", DisplayName: "test-model"},
	}, "vllm")

	require.NoError(t, err)
	assert.Equal(t, 1, added)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRefreshModels_ExternalProviderDefaultsDisabled(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &ModelStore{pool: mock}
	providerID := uuid.New()

	// OpenAI provider — models should default to disabled (false)
	mock.ExpectExec("INSERT INTO provider_models").
		WithArgs(providerID, "gpt-4o", "gpt-4o", false).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	added, err := store.RefreshModels(context.Background(), providerID, []ModelConfig{
		{ModelID: "gpt-4o", DisplayName: "gpt-4o"},
	}, "openai")

	require.NoError(t, err)
	assert.Equal(t, 1, added)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRefreshModels_RamalamaDefaultsEnabled(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &ModelStore{pool: mock}
	providerID := uuid.New()

	// ramalama provider — models should default to enabled (true)
	mock.ExpectExec("INSERT INTO provider_models").
		WithArgs(providerID, "tinyllama:latest", "TinyLlama", true).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	added, err := store.RefreshModels(context.Background(), providerID, []ModelConfig{
		{ModelID: "tinyllama:latest", DisplayName: "TinyLlama"},
	}, "ramalama")

	require.NoError(t, err)
	assert.Equal(t, 1, added)
	require.NoError(t, mock.ExpectationsWereMet())
}
