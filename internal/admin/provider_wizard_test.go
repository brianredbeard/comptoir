package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandleTestProvider_Success(t *testing.T) {
	mock := &mockProviderTester{
		modelIDs: []string{"gpt-4", "gpt-3.5-turbo"},
	}
	h := NewWizardHandler(mock)

	reqBody := TestProviderRequest{
		Type: "openai",
		Credentials: map[string]string{
			"api_key": "sk-test123",
		},
	}
	body, _ := json.Marshal(reqBody)

	req := httptest.NewRequest("POST", "/admin/providers/test", bytes.NewReader(body))
	req = req.WithContext(adminContext())
	w := httptest.NewRecorder()
	h.HandleTestProvider(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp TestProviderResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	assert.True(t, resp.Success)
	assert.Len(t, resp.Models, 2)
	assert.Equal(t, "gpt-4", resp.Models[0].ID)
}

func TestHandleTestProvider_BadCredentials(t *testing.T) {
	mock := &mockProviderTester{
		err: assert.AnError,
	}
	h := NewWizardHandler(mock)

	reqBody := TestProviderRequest{
		Type: "openai",
		Credentials: map[string]string{
			"api_key": "sk-invalid",
		},
	}
	body, _ := json.Marshal(reqBody)

	req := httptest.NewRequest("POST", "/admin/providers/test", bytes.NewReader(body))
	req = req.WithContext(adminContext())
	w := httptest.NewRecorder()
	h.HandleTestProvider(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp TestProviderResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	assert.False(t, resp.Success)
	assert.Contains(t, resp.Error, "assert.AnError")
}

func TestHandleTestProvider_InvalidBody(t *testing.T) {
	h := NewWizardHandler(&mockProviderTester{})

	req := httptest.NewRequest("POST", "/admin/providers/test", bytes.NewReader([]byte("not json")))
	req = req.WithContext(adminContext())
	w := httptest.NewRecorder()
	h.HandleTestProvider(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleTestProvider_MissingType(t *testing.T) {
	h := NewWizardHandler(&mockProviderTester{})

	reqBody := TestProviderRequest{Type: ""}
	body, _ := json.Marshal(reqBody)

	req := httptest.NewRequest("POST", "/admin/providers/test", bytes.NewReader(body))
	req = req.WithContext(adminContext())
	w := httptest.NewRecorder()
	h.HandleTestProvider(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleTestProvider_NonAdmin(t *testing.T) {
	h := NewWizardHandler(&mockProviderTester{})

	reqBody := TestProviderRequest{Type: "openai"}
	body, _ := json.Marshal(reqBody)

	req := httptest.NewRequest("POST", "/admin/providers/test", bytes.NewReader(body))
	req = req.WithContext(auth.WithUser(context.Background(), &models.User{
		ID:     uuid.New(),
		Groups: []string{"users"},
	}))
	w := httptest.NewRecorder()
	AdminOnly(http.HandlerFunc(h.HandleTestProvider)).ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

// mockProviderTester implements ProviderTester for testing
type mockProviderTester struct {
	modelIDs []string
	err      error
}

func (m *mockProviderTester) TestProviderCredentials(ctx context.Context, providerType string, credentials map[string]string) ([]string, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.modelIDs, nil
}
