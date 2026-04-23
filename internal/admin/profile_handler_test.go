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
)

func TestHandleUpdateProfile_Unauthorized(t *testing.T) {
	h := NewProfileHandler(nil)
	req := httptest.NewRequest("PATCH", "/users/me", nil)
	w := httptest.NewRecorder()

	h.HandleUpdateProfile(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandleUpdateProfile_InvalidBody(t *testing.T) {
	h := NewProfileHandler(nil)
	req := httptest.NewRequest("PATCH", "/users/me", bytes.NewReader([]byte("invalid-json")))
	req = req.WithContext(auth.WithUser(context.Background(), &models.User{ID: uuid.New()}))
	w := httptest.NewRecorder()

	h.HandleUpdateProfile(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleUpdateProfile_Success(t *testing.T) {
	store := &mockProfileStore{}
	h := NewProfileHandler(store)

	userID := uuid.New()
	reqBody := map[string]string{"default_cost_center": "ENG-2026-AI"}
	bodyBytes, _ := json.Marshal(reqBody)

	req := httptest.NewRequest("PATCH", "/users/me", bytes.NewReader(bodyBytes))
	req = req.WithContext(auth.WithUser(context.Background(), &models.User{ID: userID}))
	w := httptest.NewRecorder()

	h.HandleUpdateProfile(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, userID, store.updatedUserID)
	assert.Equal(t, "ENG-2026-AI", store.updatedCostCenter)
}

type mockProfileStore struct {
	updatedUserID     uuid.UUID
	updatedCostCenter string
	updateErr         error
}

func (m *mockProfileStore) UpdateUserProfile(ctx context.Context, userID uuid.UUID, defaultCostCenter string) error {
	if m.updateErr != nil {
		return m.updateErr
	}
	m.updatedUserID = userID
	m.updatedCostCenter = defaultCostCenter
	return nil
}
