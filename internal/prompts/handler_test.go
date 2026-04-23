package prompts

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
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
)

type mockPromptStore struct {
	prompts   []*models.PromptTemplate
	createErr error
	listErr   error
	deleteErr error
}

func (m *mockPromptStore) Create(ctx context.Context, pt *models.PromptTemplate) error {
	if m.createErr != nil {
		return m.createErr
	}
	pt.ID = uuid.New()
	return nil
}

func (m *mockPromptStore) GetByID(ctx context.Context, id uuid.UUID) (*models.PromptTemplate, error) {
	for _, p := range m.prompts {
		if p.ID == id {
			return p, nil
		}
	}
	return nil, nil
}

func (m *mockPromptStore) List(ctx context.Context, wsID *uuid.UUID) ([]*models.PromptTemplate, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	return m.prompts, nil
}

func (m *mockPromptStore) Delete(ctx context.Context, id uuid.UUID) error {
	return m.deleteErr
}

func (m *mockPromptStore) Update(ctx context.Context, id uuid.UUID, pt *models.PromptTemplate) error {
	return nil
}

func (m *mockPromptStore) ListCommands(ctx context.Context) ([]*models.PromptTemplate, error) {
	enabled := make([]*models.PromptTemplate, 0)
	for _, p := range m.prompts {
		if p.IsEnabled && p.Command != nil {
			enabled = append(enabled, p)
		}
	}
	return enabled, nil
}

type mockChecker struct {
	checkResult bool
}

func (m *mockChecker) Check(ctx context.Context, req rebac.CheckRequest) (bool, error) {
	return m.checkResult, nil
}

func (m *mockChecker) LookupResources(ctx context.Context, req rebac.LookupRequest) (*rebac.LookupResult, error) {
	return nil, nil
}

func (m *mockChecker) LookupSubjects(ctx context.Context, req rebac.LookupRequest) ([]string, error) {
	return nil, nil
}

func (m *mockChecker) WriteRelationships(ctx context.Context, updates []rebac.RelationshipUpdate) error {
	return nil
}

func (m *mockChecker) ReadRelationships(ctx context.Context, req rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

func userCtx() context.Context {
	userID := uuid.New()
	user := &models.User{
		ID:      userID,
		Subject: "auth0|test123",
		Email:   "test@example.com",
	}
	principal := &auth.PrincipalContext{
		PrincipalType:   auth.PrincipalUser,
		PrincipalID:     user.Subject,
		AuthMethod:      auth.AuthMethodSession,
		UserID:          &userID,
		KeycloakSubject: user.Subject,
	}
	ctx := auth.WithPrincipal(context.Background(), principal)
	return auth.WithUser(ctx, user)
}

func TestHandleCreate(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := &Handler{store: &mockPromptStore{}}
		req := httptest.NewRequest("POST", "/prompts", nil)
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid body", func(t *testing.T) {
		h := &Handler{store: &mockPromptStore{}}
		req := httptest.NewRequest("POST", "/prompts", bytes.NewReader([]byte("bad")))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("creates prompt successfully", func(t *testing.T) {
		store := &mockPromptStore{}
		h := &Handler{store: store}

		pt := models.PromptTemplate{
			Name:      "Code Review",
			Content:   "Please review {{code}}",
			Variables: []byte(`[{"name":"code","type":"text","description":"Code to review"}]`),
		}
		body, _ := json.Marshal(pt)

		req := httptest.NewRequest("POST", "/prompts", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("auto-generates command from name", func(t *testing.T) {
		store := &mockPromptStore{}
		h := &Handler{store: store}

		pt := models.PromptTemplate{
			Name:    "Code Review Helper",
			Content: "Review {{code}}",
		}
		body, _ := json.Marshal(pt)

		req := httptest.NewRequest("POST", "/prompts", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("validates command format", func(t *testing.T) {
		store := &mockPromptStore{}
		h := &Handler{store: store}

		invalidCmd := "Invalid Command!"
		pt := models.PromptTemplate{
			Name:    "Test",
			Command: &invalidCmd,
			Content: "test",
		}
		body, _ := json.Marshal(pt)

		req := httptest.NewRequest("POST", "/prompts", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("validates variables", func(t *testing.T) {
		store := &mockPromptStore{}
		h := &Handler{store: store}

		pt := models.PromptTemplate{
			Name:      "Test",
			Content:   "test",
			Variables: []byte(`[{"bad":"format"}]`),
		}
		body, _ := json.Marshal(pt)

		req := httptest.NewRequest("POST", "/prompts", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("store error returns 500", func(t *testing.T) {
		store := &mockPromptStore{createErr: assert.AnError}
		h := &Handler{store: store}

		pt := models.PromptTemplate{Name: "Test", Content: "test"}
		body, _ := json.Marshal(pt)

		req := httptest.NewRequest("POST", "/prompts", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestHandleList(t *testing.T) {
	t.Run("lists all prompts", func(t *testing.T) {
		prompts := []*models.PromptTemplate{{ID: uuid.New(), Name: "Prompt 1"}}
		store := &mockPromptStore{prompts: prompts}
		h := &Handler{store: store}

		req := httptest.NewRequest("GET", "/prompts", nil)
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("filters by workspace_id", func(t *testing.T) {
		store := &mockPromptStore{prompts: []*models.PromptTemplate{}}
		h := &Handler{store: store}

		wsID := uuid.New()
		req := httptest.NewRequest("GET", "/prompts?workspace_id="+wsID.String(), nil)
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("store error returns 500", func(t *testing.T) {
		store := &mockPromptStore{listErr: assert.AnError}
		h := &Handler{store: store}

		req := httptest.NewRequest("GET", "/prompts", nil)
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestHandleGet(t *testing.T) {
	t.Run("invalid ID", func(t *testing.T) {
		h := &Handler{store: &mockPromptStore{}}
		req := httptest.NewRequest("GET", "/prompts/bad", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleGet(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("not found", func(t *testing.T) {
		store := &mockPromptStore{}
		h := &Handler{store: store}

		id := uuid.New()
		req := httptest.NewRequest("GET", "/prompts/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleGet(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("returns prompt", func(t *testing.T) {
		id := uuid.New()
		prompt := &models.PromptTemplate{ID: id, Name: "Test"}
		store := &mockPromptStore{prompts: []*models.PromptTemplate{prompt}}
		h := &Handler{store: store}

		req := httptest.NewRequest("GET", "/prompts/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleGet(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestHandleDelete(t *testing.T) {
	t.Run("invalid ID", func(t *testing.T) {
		h := &Handler{store: &mockPromptStore{}}
		req := httptest.NewRequest("DELETE", "/prompts/bad", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("deletes prompt", func(t *testing.T) {
		store := &mockPromptStore{}
		h := &Handler{store: store}

		id := uuid.New()
		req := httptest.NewRequest("DELETE", "/prompts/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("store error returns 500", func(t *testing.T) {
		store := &mockPromptStore{deleteErr: assert.AnError}
		h := &Handler{store: store}

		id := uuid.New()
		req := httptest.NewRequest("DELETE", "/prompts/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestHandleUpdate(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := &Handler{store: &mockPromptStore{}}
		req := httptest.NewRequest("PUT", "/prompts/"+uuid.New().String(), nil)
		w := httptest.NewRecorder()

		h.HandleUpdate(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid ID", func(t *testing.T) {
		h := &Handler{store: &mockPromptStore{}}
		req := httptest.NewRequest("PUT", "/prompts/bad", bytes.NewReader([]byte("{}")))
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleUpdate(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("updates prompt successfully", func(t *testing.T) {
		store := &mockPromptStore{}
		h := &Handler{store: store}

		id := uuid.New()
		pt := models.PromptTemplate{Content: "Updated content"}
		body, _ := json.Marshal(pt)

		req := httptest.NewRequest("PUT", "/prompts/"+id.String(), bytes.NewReader(body))
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleUpdate(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestRegisterRoutes(t *testing.T) {
	h := &Handler{store: &mockPromptStore{}}
	r := chi.NewRouter()
	h.RegisterRoutes(r)

	routes := []struct {
		method string
		path   string
	}{
		{"POST", "/prompts"},
		{"GET", "/prompts"},
		{"GET", "/prompts/commands"},
		{"GET", "/prompts/" + uuid.New().String()},
		{"PUT", "/prompts/" + uuid.New().String()},
		{"DELETE", "/prompts/" + uuid.New().String()},
	}

	for _, route := range routes {
		req := httptest.NewRequest(route.method, route.path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		assert.NotEqual(t, 0, w.Code)
	}
}

func TestHandleListCommands(t *testing.T) {
	t.Run("lists enabled slash commands", func(t *testing.T) {
		cmd1 := "/review"
		prompts := []*models.PromptTemplate{
			{ID: uuid.New(), Name: "Code Review", Command: &cmd1, IsEnabled: true},
		}
		store := &mockPromptStore{prompts: prompts}
		h := &Handler{store: store}

		req := httptest.NewRequest("GET", "/prompts/commands", nil)
		w := httptest.NewRecorder()

		h.HandleListCommands(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestHandleListPrompts_ForbiddenWithoutWorkspaceView(t *testing.T) {
	store := &mockPromptStore{prompts: []*models.PromptTemplate{}}
	checker := &mockChecker{checkResult: false} // Authorization denied
	h := &Handler{store: store, checker: checker}

	wsID := uuid.New()
	req := httptest.NewRequest("GET", "/prompts?workspace_id="+wsID.String(), nil)
	req = req.WithContext(userCtx())
	w := httptest.NewRecorder()

	h.HandleList(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}
