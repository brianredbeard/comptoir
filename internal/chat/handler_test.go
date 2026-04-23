package chat

import (
	"bytes"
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

func setupTestRouter(handler *Handler) *chi.Mux {
	r := chi.NewRouter()
	r.Route("/api/v1", func(r chi.Router) {
		handler.RegisterRoutes(r)
	})
	return r
}

func testUser() *models.User {
	return &models.User{
		ID:          uuid.MustParse("11111111-1111-1111-1111-111111111111"),
		Email:       "alice@example.com",
		DisplayName: "Alice",
	}
}

func TestHandleCreate_NoAuth(t *testing.T) {
	handler := NewHandler(nil, nil, newMockChecker(), nil /* model lister not needed - testing auth only */)
	r := setupTestRouter(handler)

	body := `{"title": "Test", "model_id": "gpt-4"}`
	req := httptest.NewRequest("POST", "/api/v1/conversations", bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandleGet_InvalidID(t *testing.T) {
	handler := NewHandler(nil, nil, newMockChecker(), nil /* model lister not needed for these tests */)
	r := setupTestRouter(handler)

	req := httptest.NewRequest("GET", "/api/v1/conversations/not-a-uuid", nil)
	req = req.WithContext(auth.WithUser(req.Context(), testUser()))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleListModels_NoSidecar(t *testing.T) {
	handler := NewHandler(nil, nil, newMockChecker(), nil /* model lister not needed for these tests */)
	r := setupTestRouter(handler)

	req := httptest.NewRequest("GET", "/api/v1/models", nil)
	req = req.WithContext(auth.WithUser(req.Context(), testUser()))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &resp)
	assert.NotNil(t, resp["models"])
}
