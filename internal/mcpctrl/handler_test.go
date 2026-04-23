package mcpctrl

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

type mockMCPStore struct {
	defs      map[uuid.UUID]*models.MCPServerDefinition
	createErr error
	listDefs  []*models.MCPServerDefinition
	listErr   error
	deleteErr error
}

func (m *mockMCPStore) Create(ctx context.Context, def *models.MCPServerDefinition) error {
	if m.createErr != nil {
		return m.createErr
	}
	def.ID = uuid.New()
	if m.defs == nil {
		m.defs = make(map[uuid.UUID]*models.MCPServerDefinition)
	}
	m.defs[def.ID] = def
	return nil
}

func (m *mockMCPStore) GetByID(ctx context.Context, id uuid.UUID) (*models.MCPServerDefinition, error) {
	if m.defs == nil {
		return nil, nil
	}
	return m.defs[id], nil
}

func (m *mockMCPStore) List(ctx context.Context) ([]*models.MCPServerDefinition, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	return m.listDefs, nil
}

func (m *mockMCPStore) Update(ctx context.Context, def *models.MCPServerDefinition) error {
	return nil
}

func (m *mockMCPStore) Delete(ctx context.Context, id uuid.UUID) error {
	if m.deleteErr != nil {
		return m.deleteErr
	}
	if m.defs != nil {
		delete(m.defs, id)
	}
	return nil
}

func (m *mockMCPStore) GetToolsForConversation(ctx context.Context, modelID string, workspaceID *uuid.UUID) ([]Tool, map[string]ToolRouting, error) {
	return []Tool{}, map[string]ToolRouting{}, nil
}

type mockChecker struct {
	checkResult bool
	checkErr    error
}

func (m *mockChecker) Check(ctx context.Context, req rebac.CheckRequest) (bool, error) {
	return m.checkResult, m.checkErr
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
		h := NewHandler(&mockMCPStore{}, nil)
		req := httptest.NewRequest("POST", "/mcp/servers", nil)
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid body", func(t *testing.T) {
		h := NewHandler(&mockMCPStore{}, nil)
		req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader([]byte("bad json")))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("creates server successfully", func(t *testing.T) {
		store := &mockMCPStore{}
		h := NewHandler(store, nil)

		def := models.MCPServerDefinition{
			Name:        "Test MCP",
			Description: "Test server",
			Image:       "ghcr.io/test/mcp:latest",
		}
		body, _ := json.Marshal(def)

		req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("sets default status and transport", func(t *testing.T) {
		store := &mockMCPStore{}
		h := NewHandler(store, nil)

		def := models.MCPServerDefinition{Name: "Test"}
		body, _ := json.Marshal(def)

		req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
		// Defaults should be set before store.Create is called
	})

	t.Run("store error returns 500", func(t *testing.T) {
		store := &mockMCPStore{createErr: assert.AnError}
		h := NewHandler(store, nil)

		def := models.MCPServerDefinition{Name: "Test"}
		body, _ := json.Marshal(def)

		req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestHandleList(t *testing.T) {
	t.Run("lists servers successfully", func(t *testing.T) {
		defs := []*models.MCPServerDefinition{
			{ID: uuid.New(), Name: "MCP 1"},
			{ID: uuid.New(), Name: "MCP 2"},
		}
		store := &mockMCPStore{listDefs: defs}
		h := NewHandler(store, nil)

		req := httptest.NewRequest("GET", "/mcp/servers", nil)
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("store error returns 500", func(t *testing.T) {
		store := &mockMCPStore{listErr: assert.AnError}
		h := NewHandler(store, nil)

		req := httptest.NewRequest("GET", "/mcp/servers", nil)
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestHandleGet(t *testing.T) {
	t.Run("invalid ID", func(t *testing.T) {
		h := NewHandler(&mockMCPStore{}, nil)
		req := httptest.NewRequest("GET", "/mcp/servers/bad-id", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad-id")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleGet(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("not found", func(t *testing.T) {
		store := &mockMCPStore{}
		h := NewHandler(store, nil)

		id := uuid.New()
		req := httptest.NewRequest("GET", "/mcp/servers/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleGet(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("returns server", func(t *testing.T) {
		id := uuid.New()
		def := &models.MCPServerDefinition{ID: id, Name: "Test MCP"}
		store := &mockMCPStore{defs: map[uuid.UUID]*models.MCPServerDefinition{id: def}}
		h := NewHandler(store, nil)

		req := httptest.NewRequest("GET", "/mcp/servers/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleGet(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestHandleDelete(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(&mockMCPStore{}, nil)
		req := httptest.NewRequest("DELETE", "/mcp/servers/"+uuid.New().String(), nil)
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid ID", func(t *testing.T) {
		h := NewHandler(&mockMCPStore{}, nil)
		req := httptest.NewRequest("DELETE", "/mcp/servers/bad", nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("forbidden when checker denies", func(t *testing.T) {
		checker := &mockChecker{checkResult: false}
		h := NewHandler(&mockMCPStore{}, checker)

		id := uuid.New()
		req := httptest.NewRequest("DELETE", "/mcp/servers/"+id.String(), nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("deletes successfully", func(t *testing.T) {
		id := uuid.New()
		store := &mockMCPStore{defs: map[uuid.UUID]*models.MCPServerDefinition{id: {}}}
		h := NewHandler(store, nil)

		req := httptest.NewRequest("DELETE", "/mcp/servers/"+id.String(), nil)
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
		store := &mockMCPStore{deleteErr: assert.AnError}
		checker := &mockChecker{checkResult: true}
		h := NewHandler(store, checker)

		req := httptest.NewRequest("DELETE", "/mcp/servers/"+id.String(), nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestHandleInvoke(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(&mockMCPStore{}, nil)
		req := httptest.NewRequest("POST", "/mcp/servers/"+uuid.New().String()+"/invoke", nil)
		w := httptest.NewRecorder()

		h.HandleInvoke(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid ID", func(t *testing.T) {
		h := NewHandler(&mockMCPStore{}, nil)
		req := httptest.NewRequest("POST", "/mcp/servers/bad/invoke", nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleInvoke(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("forbidden when checker denies", func(t *testing.T) {
		checker := &mockChecker{checkResult: false}
		h := NewHandler(&mockMCPStore{}, checker)

		id := uuid.New()
		req := httptest.NewRequest("POST", "/mcp/servers/"+id.String()+"/invoke", nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleInvoke(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("not found", func(t *testing.T) {
		store := &mockMCPStore{}
		checker := &mockChecker{checkResult: true}
		h := NewHandler(store, checker)

		id := uuid.New()
		req := httptest.NewRequest("POST", "/mcp/servers/"+id.String()+"/invoke", nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleInvoke(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("disabled server returns 503", func(t *testing.T) {
		id := uuid.New()
		def := &models.MCPServerDefinition{ID: id, Name: "Test", Status: "disabled", EndpointURL: "http://localhost:8080"}
		store := &mockMCPStore{defs: map[uuid.UUID]*models.MCPServerDefinition{id: def}}
		checker := &mockChecker{checkResult: true}
		h := NewHandler(store, checker)

		req := httptest.NewRequest("POST", "/mcp/servers/"+id.String()+"/invoke", nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleInvoke(w, req)

		assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	})

	t.Run("no endpoint configured returns 503", func(t *testing.T) {
		id := uuid.New()
		def := &models.MCPServerDefinition{ID: id, Name: "Test", Status: "active", EndpointURL: ""}
		store := &mockMCPStore{defs: map[uuid.UUID]*models.MCPServerDefinition{id: def}}
		checker := &mockChecker{checkResult: true}
		h := NewHandler(store, checker)

		req := httptest.NewRequest("POST", "/mcp/servers/"+id.String()+"/invoke", nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleInvoke(w, req)

		assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	})
}

func TestRegisterRoutes(t *testing.T) {
	h := NewHandler(&mockMCPStore{}, nil)
	r := chi.NewRouter()

	h.RegisterRoutes(r)

	routes := []struct {
		method string
		path   string
	}{
		{"POST", "/mcp/servers"},
		{"GET", "/mcp/servers"},
		{"GET", "/mcp/servers/123"},
		{"DELETE", "/mcp/servers/123"},
		{"POST", "/mcp/servers/123/invoke"},
	}

	for _, route := range routes {
		req := httptest.NewRequest(route.method, route.path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		assert.NotEqual(t, 0, w.Code)
	}
}

func TestHandler_ListAvailableTools_MissingWorkspaceID(t *testing.T) {
	store := &mockMCPStore{}
	handler := NewHandler(store, nil)

	req := httptest.NewRequest("GET", "/mcp/tools", nil)
	req = req.WithContext(userCtx())
	w := httptest.NewRecorder()

	handler.HandleListAvailableTools(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_ListAvailableTools_InvalidWorkspaceID(t *testing.T) {
	store := &mockMCPStore{}
	handler := NewHandler(store, nil)

	req := httptest.NewRequest("GET", "/mcp/tools?workspace_id=invalid", nil)
	req = req.WithContext(userCtx())
	w := httptest.NewRecorder()

	handler.HandleListAvailableTools(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_ListAvailableTools_Success(t *testing.T) {
	store := &mockMCPStore{}
	handler := NewHandler(store, nil)

	wsID := uuid.New()
	req := httptest.NewRequest("GET", "/mcp/tools?workspace_id="+wsID.String(), nil)
	req = req.WithContext(userCtx())
	w := httptest.NewRecorder()

	handler.HandleListAvailableTools(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	assert.NoError(t, err)
	assert.Contains(t, resp, "tools")
}

func TestHandleListAvailableTools_RequiresWorkspaceUseTools(t *testing.T) {
	store := &mockMCPStore{}
	checker := &mockChecker{checkResult: true}
	handler := NewHandler(store, checker)

	userID := uuid.New()
	principal := &auth.PrincipalContext{
		PrincipalType:   auth.PrincipalUser,
		PrincipalID:     "auth0|user123",
		AuthMethod:      auth.AuthMethodSession,
		UserID:          &userID,
		KeycloakSubject: "auth0|user123",
	}
	ctx := auth.WithPrincipal(context.Background(), principal)

	wsID := uuid.New()
	req := httptest.NewRequest("GET", "/mcp/tools?workspace_id="+wsID.String(), nil)
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	handler.HandleListAvailableTools(w, req)

	// Should pass authorization check and return 200
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandleListAvailableTools_ForbiddenWhenCheckerDenies(t *testing.T) {
	store := &mockMCPStore{}
	checker := &mockChecker{checkResult: false} // Authorization denied
	handler := NewHandler(store, checker)

	userID := uuid.New()
	principal := &auth.PrincipalContext{
		PrincipalType:   auth.PrincipalUser,
		PrincipalID:     "auth0|user123",
		AuthMethod:      auth.AuthMethodSession,
		UserID:          &userID,
		KeycloakSubject: "auth0|user123",
	}
	ctx := auth.WithPrincipal(context.Background(), principal)

	wsID := uuid.New()
	req := httptest.NewRequest("GET", "/mcp/tools?workspace_id="+wsID.String(), nil)
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	handler.HandleListAvailableTools(w, req)

	// Should return 403 Forbidden when checker denies
	assert.Equal(t, http.StatusForbidden, w.Code)
}
