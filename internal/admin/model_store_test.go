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
