package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
)

type mockPATStore struct {
	pats      []*PAT
	createPAT *PATWithToken
	createErr error
	deleteErr error
	listErr   error
}

func (m *mockPATStore) Create(ctx context.Context, userID uuid.UUID, name string, scopes []string, expiresAt *time.Time) (*PATWithToken, error) {
	if m.createErr != nil {
		return nil, m.createErr
	}
	return m.createPAT, nil
}

func (m *mockPATStore) ListByUser(ctx context.Context, userID uuid.UUID) ([]*PAT, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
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
				Scopes: []string{"chat:read"},
			},
			Token: "cpat_test",
		}
		store := &mockPATStore{createPAT: pat}
		h := &PATHandler{store: store}

		body, _ := json.Marshal(map[string]any{
			"name":   "Test Token",
			"scopes": []string{"chat:read"},
		})

		req := httptest.NewRequest("POST", "/auth/tokens", bytes.NewReader(body))
		req = req.WithContext(WithUser(context.Background(), &models.User{ID: uuid.New()}))
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("missing name returns 400", func(t *testing.T) {
		h := &PATHandler{store: &mockPATStore{}}
		body, _ := json.Marshal(map[string]any{"scopes": []string{"chat:read"}})
		req := httptest.NewRequest("POST", "/auth/tokens", bytes.NewReader(body))
		req = req.WithContext(WithUser(context.Background(), &models.User{ID: uuid.New()}))
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("honors expires_in_days", func(t *testing.T) {
		days := 30
		store := &mockPATStore{createPAT: &PATWithToken{PAT: PAT{Name: "Exp"}, Token: "cpat_x"}}
		h := &PATHandler{store: store}
		body, _ := json.Marshal(map[string]any{"name": "Exp", "scopes": []string{"chat:read"}, "expires_in_days": days})
		req := httptest.NewRequest("POST", "/auth/tokens", bytes.NewReader(body))
		req = req.WithContext(WithUser(context.Background(), &models.User{ID: uuid.New()}))
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("store error returns 500", func(t *testing.T) {
		store := &mockPATStore{createErr: errors.New("db down")}
		h := &PATHandler{store: store}
		body, _ := json.Marshal(map[string]any{"name": "Test", "scopes": []string{"chat:read"}})
		req := httptest.NewRequest("POST", "/auth/tokens", bytes.NewReader(body))
		req = req.WithContext(WithUser(context.Background(), &models.User{ID: uuid.New()}))
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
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

	t.Run("store error returns 500", func(t *testing.T) {
		store := &mockPATStore{listErr: errors.New("db down")}
		h := &PATHandler{store: store}
		req := httptest.NewRequest("GET", "/auth/tokens", nil)
		req = req.WithContext(WithUser(context.Background(), &models.User{ID: uuid.New()}))
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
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

	deleteWithErr := func(t *testing.T, err error) int {
		store := &mockPATStore{deleteErr: err}
		h := &PATHandler{store: store}
		id := uuid.New()
		req := httptest.NewRequest("DELETE", "/auth/tokens/"+id.String(), nil)
		req = req.WithContext(WithUser(context.Background(), &models.User{ID: uuid.New()}))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleDelete(w, req)
		return w.Code
	}

	t.Run("not found returns 404", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, deleteWithErr(t, pgx.ErrNoRows))
	})

	t.Run("generic store error returns 500", func(t *testing.T) {
		assert.Equal(t, http.StatusInternalServerError, deleteWithErr(t, errors.New("db down")))
	})
}

func TestNewPATHandler(t *testing.T) {
	assert.NotNil(t, NewPATHandler(&mockPATStore{}))
}

func TestPATHandler_RegisterPATRoutes(t *testing.T) {
	h := NewPATHandler(&mockPATStore{})
	r := chi.NewRouter()
	// Should mount without panicking.
	h.RegisterPATRoutes(r)

	// Verify the routes are registered by walking them.
	var paths []string
	_ = chi.Walk(r, func(method, route string, handler http.Handler, middlewares ...func(http.Handler) http.Handler) error {
		paths = append(paths, method+" "+route)
		return nil
	})
	assert.Contains(t, paths, "POST /auth/tokens")
	assert.Contains(t, paths, "GET /auth/tokens")
	assert.Contains(t, paths, "DELETE /auth/tokens/{id}")
}

func TestPATHandler_ScopeEscalation(t *testing.T) {
	newReq := func(scopes []string) *http.Request {
		body, _ := json.Marshal(map[string]any{"name": "child", "scopes": scopes})
		req := httptest.NewRequest("POST", "/auth/tokens", bytes.NewReader(body))
		ctx := WithUser(context.Background(), &models.User{ID: uuid.New()})
		ctx = WithPrincipal(ctx, &PrincipalContext{
			PrincipalType: PrincipalUser,
			AuthMethod:    AuthMethodPAT,
			Scopes:        []string{"chat:read"},
		})
		return req.WithContext(ctx)
	}

	t.Run("cannot mint a scope the PAT does not hold", func(t *testing.T) {
		h := &PATHandler{store: &mockPATStore{}}
		w := httptest.NewRecorder()
		h.HandleCreate(w, newReq([]string{"chat:write"}))
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("can mint a scope the PAT holds", func(t *testing.T) {
		pat := &PATWithToken{PAT: PAT{ID: uuid.New(), Scopes: []string{"chat:read"}}, Token: "cpat_child"}
		h := &PATHandler{store: &mockPATStore{createPAT: pat}}
		w := httptest.NewRecorder()
		h.HandleCreate(w, newReq([]string{"chat:read"}))
		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("rejects unknown scopes", func(t *testing.T) {
		h := &PATHandler{store: &mockPATStore{}}
		w := httptest.NewRecorder()
		h.HandleCreate(w, newReq([]string{"root"}))
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}
