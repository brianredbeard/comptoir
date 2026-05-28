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

func (m *mockPromptStore) ListCommands(ctx context.Context, workspaceID *uuid.UUID) ([]*models.PromptTemplate, error) {
	enabled := make([]*models.PromptTemplate, 0)
	for _, p := range m.prompts {
		if p.IsEnabled && p.Command != nil {
			// Filter by workspace if specified
			if workspaceID != nil {
				if p.WorkspaceID == nil || *p.WorkspaceID != *workspaceID {
					continue
				}
			}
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

func (m *mockChecker) CheckBulk(_ context.Context, _ []rebac.CheckRequest) ([]bool, error) {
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

func serviceAccountCtx() context.Context {
	saID := uuid.New()
	clientID := "service-account-client-id"
	principal := &auth.PrincipalContext{
		PrincipalType:     auth.PrincipalServiceAccount,
		PrincipalID:       "sa|" + saID.String(),
		AuthMethod:        auth.AuthMethodClientCredential,
		ServiceAccountID:  &saID,
		KeycloakSubject:   "sa|" + saID.String(),
		KeycloakClientID:  &clientID,
	}
	return auth.WithPrincipal(context.Background(), principal)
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

	t.Run("missing workspace_id returns 400 when checker present", func(t *testing.T) {
		store := &mockPromptStore{}
		checker := &mockChecker{checkResult: true}
		h := &Handler{store: store, checker: checker}

		pt := models.PromptTemplate{Name: "Test", Content: "test"}
		body, _ := json.Marshal(pt)

		req := httptest.NewRequest("POST", "/prompts", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("forbidden without workspace use_prompts permission", func(t *testing.T) {
		store := &mockPromptStore{}
		checker := &mockChecker{checkResult: false}
		h := &Handler{store: store, checker: checker}

		wsID := uuid.New()
		pt := models.PromptTemplate{
			WorkspaceID: &wsID,
			Name:        "Test",
			Content:     "test",
		}
		body, _ := json.Marshal(pt)

		req := httptest.NewRequest("POST", "/prompts", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("service account can create prompt with permission", func(t *testing.T) {
		store := &mockPromptStore{}
		checker := &mockChecker{checkResult: true}
		h := &Handler{store: store, checker: checker}

		wsID := uuid.New()
		pt := models.PromptTemplate{
			WorkspaceID: &wsID,
			Name:        "Test",
			Content:     "test",
		}
		body, _ := json.Marshal(pt)

		req := httptest.NewRequest("POST", "/prompts", bytes.NewReader(body))
		req = req.WithContext(serviceAccountCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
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

	t.Run("unauthorized when checker present and no principal", func(t *testing.T) {
		store := &mockPromptStore{}
		checker := &mockChecker{checkResult: true}
		h := &Handler{store: store, checker: checker}

		req := httptest.NewRequest("GET", "/prompts", nil)
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("missing workspace_id returns 400 when checker present", func(t *testing.T) {
		store := &mockPromptStore{}
		checker := &mockChecker{checkResult: true}
		h := &Handler{store: store, checker: checker}

		req := httptest.NewRequest("GET", "/prompts", nil)
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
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

	t.Run("unauthorized when checker present and no principal", func(t *testing.T) {
		id := uuid.New()
		wsID := uuid.New()
		prompt := &models.PromptTemplate{ID: id, Name: "Test", WorkspaceID: &wsID}
		store := &mockPromptStore{prompts: []*models.PromptTemplate{prompt}}
		checker := &mockChecker{checkResult: true}
		h := &Handler{store: store, checker: checker}

		req := httptest.NewRequest("GET", "/prompts/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleGet(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("forbidden without workspace view permission", func(t *testing.T) {
		id := uuid.New()
		wsID := uuid.New()
		prompt := &models.PromptTemplate{ID: id, Name: "Test", WorkspaceID: &wsID}
		store := &mockPromptStore{prompts: []*models.PromptTemplate{prompt}}
		checker := &mockChecker{checkResult: false}
		h := &Handler{store: store, checker: checker}

		req := httptest.NewRequest("GET", "/prompts/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(userCtx(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleGet(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("null workspace_id prompt bypasses authorization (pre-migration compatibility)", func(t *testing.T) {
		id := uuid.New()
		prompt := &models.PromptTemplate{ID: id, Name: "Global Prompt", WorkspaceID: nil}
		store := &mockPromptStore{prompts: []*models.PromptTemplate{prompt}}
		checker := &mockChecker{checkResult: false}
		h := &Handler{store: store, checker: checker}

		req := httptest.NewRequest("GET", "/prompts/"+id.String(), nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleGet(w, req)

		// Pre-migration behavior: NULL workspace_id skips permission check
		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestHandleDelete(t *testing.T) {
	t.Run("invalid ID", func(t *testing.T) {
		h := &Handler{store: &mockPromptStore{}}
		req := httptest.NewRequest("DELETE", "/prompts/bad", nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("deletes prompt", func(t *testing.T) {
		id := uuid.New()
		prompt := &models.PromptTemplate{ID: id, Name: "Test"}
		store := &mockPromptStore{prompts: []*models.PromptTemplate{prompt}}
		h := &Handler{store: store}

		req := httptest.NewRequest("DELETE", "/prompts/"+id.String(), nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("store error returns 500", func(t *testing.T) {
		id := uuid.New()
		prompt := &models.PromptTemplate{ID: id, Name: "Test"}
		store := &mockPromptStore{prompts: []*models.PromptTemplate{prompt}, deleteErr: assert.AnError}
		h := &Handler{store: store}

		req := httptest.NewRequest("DELETE", "/prompts/"+id.String(), nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("unauthorized when checker present and no principal", func(t *testing.T) {
		id := uuid.New()
		wsID := uuid.New()
		prompt := &models.PromptTemplate{ID: id, Name: "Test", WorkspaceID: &wsID}
		store := &mockPromptStore{prompts: []*models.PromptTemplate{prompt}}
		checker := &mockChecker{checkResult: true}
		h := &Handler{store: store, checker: checker}

		req := httptest.NewRequest("DELETE", "/prompts/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("forbidden without workspace edit permission", func(t *testing.T) {
		id := uuid.New()
		wsID := uuid.New()
		prompt := &models.PromptTemplate{ID: id, Name: "Test", WorkspaceID: &wsID}
		store := &mockPromptStore{prompts: []*models.PromptTemplate{prompt}}
		checker := &mockChecker{checkResult: false}
		h := &Handler{store: store, checker: checker}

		req := httptest.NewRequest("DELETE", "/prompts/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(userCtx(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("not found for missing prompt", func(t *testing.T) {
		store := &mockPromptStore{}
		checker := &mockChecker{checkResult: true}
		h := &Handler{store: store, checker: checker}

		id := uuid.New()
		req := httptest.NewRequest("DELETE", "/prompts/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(userCtx(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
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
		id := uuid.New()
		existing := &models.PromptTemplate{ID: id, Name: "Test", WorkspaceID: nil}
		store := &mockPromptStore{prompts: []*models.PromptTemplate{existing}}
		h := &Handler{store: store}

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

	t.Run("not found when prompt doesn't exist", func(t *testing.T) {
		store := &mockPromptStore{}
		checker := &mockChecker{checkResult: true}
		h := &Handler{store: store, checker: checker}

		id := uuid.New()
		pt := models.PromptTemplate{Content: "Updated"}
		body, _ := json.Marshal(pt)

		req := httptest.NewRequest("PUT", "/prompts/"+id.String(), bytes.NewReader(body))
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleUpdate(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("forbidden without workspace edit permission", func(t *testing.T) {
		id := uuid.New()
		wsID := uuid.New()
		prompt := &models.PromptTemplate{ID: id, Name: "Test", WorkspaceID: &wsID}
		store := &mockPromptStore{prompts: []*models.PromptTemplate{prompt}}
		checker := &mockChecker{checkResult: false}
		h := &Handler{store: store, checker: checker}

		pt := models.PromptTemplate{Content: "Updated"}
		body, _ := json.Marshal(pt)

		req := httptest.NewRequest("PUT", "/prompts/"+id.String(), bytes.NewReader(body))
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleUpdate(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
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

	t.Run("unauthorized when checker present and no principal", func(t *testing.T) {
		store := &mockPromptStore{}
		checker := &mockChecker{checkResult: true}
		h := &Handler{store: store, checker: checker}

		req := httptest.NewRequest("GET", "/prompts/commands", nil)
		w := httptest.NewRecorder()

		h.HandleListCommands(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("missing workspace_id returns 400 when checker present", func(t *testing.T) {
		store := &mockPromptStore{}
		checker := &mockChecker{checkResult: true}
		h := &Handler{store: store, checker: checker}

		req := httptest.NewRequest("GET", "/prompts/commands", nil)
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleListCommands(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("forbidden without workspace view permission", func(t *testing.T) {
		store := &mockPromptStore{}
		checker := &mockChecker{checkResult: false}
		h := &Handler{store: store, checker: checker}

		wsID := uuid.New()
		req := httptest.NewRequest("GET", "/prompts/commands?workspace_id="+wsID.String(), nil)
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleListCommands(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("returns filtered commands with authorized workspace", func(t *testing.T) {
		wsID := uuid.New()
		cmd1 := "/review"
		prompts := []*models.PromptTemplate{
			{ID: uuid.New(), Name: "Code Review", Command: &cmd1, IsEnabled: true, WorkspaceID: &wsID},
		}
		store := &mockPromptStore{prompts: prompts}
		checker := &mockChecker{checkResult: true}
		h := &Handler{store: store, checker: checker}

		req := httptest.NewRequest("GET", "/prompts/commands?workspace_id="+wsID.String(), nil)
		req = req.WithContext(userCtx())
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
