package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
)

type mockPATStore struct {
	pats      []*PAT
	createPAT *PATWithToken
	createErr error
	deleteErr error
}

func (m *mockPATStore) Create(ctx context.Context, userID uuid.UUID, name string, scopes []string, expiresAt *time.Time) (*PATWithToken, error) {
	if m.createErr != nil {
		return nil, m.createErr
	}
	return m.createPAT, nil
}

func (m *mockPATStore) ListByUser(ctx context.Context, userID uuid.UUID) ([]*PAT, error) {
	return m.pats, nil
}

func (m *mockPATStore) Delete(ctx context.Context, id, userID uuid.UUID) error {
	return m.deleteErr
}

func (m *mockPATStore) ValidateToken(ctx context.Context, plaintext string) (uuid.UUID, []string, error) {
	return uuid.Nil, nil, nil
}

func TestPATHandler_HandleCreate(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := &PATHandler{store: &mockPATStore{}}
		req := httptest.NewRequest("POST", "/auth/tokens", nil)
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid body", func(t *testing.T) {
		h := &PATHandler{store: &mockPATStore{}}
		req := httptest.NewRequest("POST", "/auth/tokens", bytes.NewReader([]byte("bad")))
		req = req.WithContext(WithUser(context.Background(), &models.User{ID: uuid.New()}))
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("rejects empty scopes", func(t *testing.T) {
		h := &PATHandler{store: &mockPATStore{}}
		body, _ := json.Marshal(map[string]any{"name": "No Scopes", "scopes": []string{}})
		req := httptest.NewRequest("POST", "/auth/tokens", bytes.NewReader(body))
		req = req.WithContext(WithUser(context.Background(), &models.User{ID: uuid.New()}))
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code, "a scopeless token must be rejected")
	})

	t.Run("creates PAT successfully", func(t *testing.T) {
		pat := &PATWithToken{
			PAT: PAT{
				ID:     uuid.New(),
				UserID: uuid.New(),
				Name:   "Test Token",
				Scopes: []string{"read"},
			},
			Token: "cpat_test",
		}
		store := &mockPATStore{createPAT: pat}
		h := &PATHandler{store: store}

		body, _ := json.Marshal(map[string]any{
			"name":   "Test Token",
			"scopes": []string{"read"},
		})

		req := httptest.NewRequest("POST", "/auth/tokens", bytes.NewReader(body))
		req = req.WithContext(WithUser(context.Background(), &models.User{ID: uuid.New()}))
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
	})
}

func TestPATHandler_HandleList(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := &PATHandler{store: &mockPATStore{}}
		req := httptest.NewRequest("GET", "/auth/tokens", nil)
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("lists PATs", func(t *testing.T) {
		pats := []*PAT{{ID: uuid.New(), Name: "Token 1"}}
		store := &mockPATStore{pats: pats}
		h := &PATHandler{store: store}

		req := httptest.NewRequest("GET", "/auth/tokens", nil)
		req = req.WithContext(WithUser(context.Background(), &models.User{ID: uuid.New()}))
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestPATHandler_HandleDelete(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := &PATHandler{store: &mockPATStore{}}
		req := httptest.NewRequest("DELETE", "/auth/tokens/"+uuid.New().String(), nil)
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid ID", func(t *testing.T) {
		h := &PATHandler{store: &mockPATStore{}}
		req := httptest.NewRequest("DELETE", "/auth/tokens/bad", nil)
		req = req.WithContext(WithUser(context.Background(), &models.User{ID: uuid.New()}))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("deletes PAT", func(t *testing.T) {
		store := &mockPATStore{}
		h := &PATHandler{store: store}

		id := uuid.New()
		req := httptest.NewRequest("DELETE", "/auth/tokens/"+id.String(), nil)
		req = req.WithContext(WithUser(context.Background(), &models.User{ID: uuid.New()}))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)
	})
}
