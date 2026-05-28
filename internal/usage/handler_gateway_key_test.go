package usage

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/models"
)

func TestHandleCreateGatewayKey_MissingUser(t *testing.T) {
	handler := &Handler{}

	body, _ := json.Marshal(map[string]interface{}{
		"workspace_id": uuid.New().String(),
		"name":         "Test Key",
	})
	req := httptest.NewRequest(http.MethodPost, "/admin/gateway-keys", bytes.NewReader(body))
	w := httptest.NewRecorder()

	handler.HandleCreateGatewayKey(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestHandleCreateGatewayKey_InvalidJSON(t *testing.T) {
	handler := &Handler{}

	req := httptest.NewRequest(http.MethodPost, "/admin/gateway-keys", bytes.NewReader([]byte("invalid")))
	user := &models.User{ID: uuid.New(), Email: "admin@example.com"}
	ctx := auth.WithUser(req.Context(), user)
	req = req.WithContext(ctx)

	w := httptest.NewRecorder()
	handler.HandleCreateGatewayKey(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestHandleCreateGatewayKey_MissingName(t *testing.T) {
	handler := &Handler{}

	body, _ := json.Marshal(map[string]interface{}{
		"workspace_id": uuid.New().String(),
		"name":         "",
	})
	req := httptest.NewRequest(http.MethodPost, "/admin/gateway-keys", bytes.NewReader(body))
	user := &models.User{ID: uuid.New(), Email: "admin@example.com"}
	ctx := auth.WithUser(req.Context(), user)
	req = req.WithContext(ctx)

	w := httptest.NewRecorder()
	handler.HandleCreateGatewayKey(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestHandleCreateGatewayKey_InvalidWorkspaceID(t *testing.T) {
	handler := &Handler{}

	body, _ := json.Marshal(map[string]interface{}{
		"workspace_id": "not-a-uuid",
		"name":         "Test Key",
	})
	req := httptest.NewRequest(http.MethodPost, "/admin/gateway-keys", bytes.NewReader(body))
	user := &models.User{ID: uuid.New(), Email: "admin@example.com"}
	ctx := auth.WithUser(req.Context(), user)
	req = req.WithContext(ctx)

	w := httptest.NewRecorder()
	handler.HandleCreateGatewayKey(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestHandleListGatewayKeys_MissingWorkspaceID(t *testing.T) {
	handler := &Handler{}

	req := httptest.NewRequest(http.MethodGet, "/admin/gateway-keys", nil)
	user := &models.User{ID: uuid.New(), Email: "admin@example.com"}
	ctx := auth.WithUser(req.Context(), user)
	req = req.WithContext(ctx)

	w := httptest.NewRecorder()
	handler.HandleListGatewayKeys(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestHandleRevokeGatewayKey_MissingUser(t *testing.T) {
	handler := &Handler{}

	req := httptest.NewRequest(http.MethodDelete, "/admin/gateway-keys/"+uuid.New().String(), nil)
	w := httptest.NewRecorder()

	handler.HandleRevokeGatewayKey(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", w.Code, http.StatusUnauthorized)
	}
}
