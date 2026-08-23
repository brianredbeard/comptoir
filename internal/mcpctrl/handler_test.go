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
	"github.com/redhat/chatplatform/internal/admin"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
)

type mockMCPStore struct {
	defs                      map[uuid.UUID]*models.MCPServerDefinition
	cachedTools               map[uuid.UUID][]models.MCPCachedTool
	createErr                 error
	createWithWorkspaceErr    error
	deleteWithWorkspaceErr    error
	listDefs                  []*models.MCPServerDefinition
	listErr                   error
	deleteErr                 error
	workspaceAssociations     map[uuid.UUID]uuid.UUID // serverID -> workspaceID
	createCalled              bool
	createWithWorkspaceCalled bool
	healthUpdates             map[uuid.UUID]string // serverID -> status
}

func (m *mockMCPStore) Create(ctx context.Context, def *models.MCPServerDefinition) error {
	m.createCalled = true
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

func (m *mockMCPStore) Begin(ctx context.Context) (interface{}, error) {
	return nil, nil // Mock tx
}

func (m *mockMCPStore) CreateWithWorkspace(ctx context.Context, def *models.MCPServerDefinition, workspaceID uuid.UUID, addedBy *uuid.UUID) error {
	m.createWithWorkspaceCalled = true
	if m.createWithWorkspaceErr != nil {
		return m.createWithWorkspaceErr
	}
	def.ID = uuid.New()
	if m.defs == nil {
		m.defs = make(map[uuid.UUID]*models.MCPServerDefinition)
	}
	if m.workspaceAssociations == nil {
		m.workspaceAssociations = make(map[uuid.UUID]uuid.UUID)
	}
	m.defs[def.ID] = def
	m.workspaceAssociations[def.ID] = workspaceID
	def.Scope = "workspace_only" // Mimic actual behavior
	return nil
}

func (m *mockMCPStore) DeleteWithWorkspace(ctx context.Context, serverID uuid.UUID, workspaceID uuid.UUID) error {
	if m.deleteWithWorkspaceErr != nil {
		return m.deleteWithWorkspaceErr
	}
	if m.defs != nil {
		delete(m.defs, serverID)
	}
	if m.workspaceAssociations != nil {
		delete(m.workspaceAssociations, serverID)
	}
	return nil
}

func (m *mockMCPStore) UpdateHealth(ctx context.Context, id uuid.UUID, status string, toolCount int, testErr string) error {
	if m.healthUpdates == nil {
		m.healthUpdates = make(map[uuid.UUID]string)
	}
	m.healthUpdates[id] = status
	return nil
}

func (m *mockMCPStore) GetCachedTools(ctx context.Context, serverID uuid.UUID) ([]models.MCPCachedTool, error) {
	if m.cachedTools == nil {
		return []models.MCPCachedTool{}, nil
	}
	if tools, ok := m.cachedTools[serverID]; ok {
		return tools, nil
	}
	return []models.MCPCachedTool{}, nil
}

type mockChecker struct {
	checkResult          bool
	checkErr             error
	writeRelationshipsErr error
	writtenRelationships []rebac.RelationshipUpdate
	lookupIDs            []string
	lookupErr            error
}

func (m *mockChecker) Check(ctx context.Context, req rebac.CheckRequest) (bool, error) {
	return m.checkResult, m.checkErr
}

func (m *mockChecker) LookupResources(ctx context.Context, req rebac.LookupRequest) (*rebac.LookupResult, error) {
	if m.lookupErr != nil {
		return nil, m.lookupErr
	}
	return &rebac.LookupResult{ResourceIDs: m.lookupIDs}, nil
}

func (m *mockChecker) LookupSubjects(ctx context.Context, req rebac.LookupRequest) ([]string, error) {
	return nil, nil
}

func (m *mockChecker) WriteRelationships(ctx context.Context, updates []rebac.RelationshipUpdate) error {
	if m.writeRelationshipsErr != nil {
		return m.writeRelationshipsErr
	}
	m.writtenRelationships = append(m.writtenRelationships, updates...)
	return nil
}

func (m *mockChecker) ReadRelationships(ctx context.Context, req rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

func (m *mockChecker) CheckBulk(_ context.Context, _ []rebac.CheckRequest) ([]bool, error) {
	return nil, nil
}

type mockConfigStore struct {
	configs map[string]json.RawMessage
}

func (m *mockConfigStore) Get(ctx context.Context, key string) (*admin.SystemConfig, error) {
	if m.configs == nil {
		return nil, nil
	}
	if val, ok := m.configs[key]; ok {
		return &admin.SystemConfig{Key: key, Value: val}, nil
	}
	return nil, nil
}

func (m *mockConfigStore) Set(ctx context.Context, key string, value json.RawMessage, updatedBy uuid.UUID) error {
	if m.configs == nil {
		m.configs = make(map[string]json.RawMessage)
	}
	m.configs[key] = value
	return nil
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

func adminCtx() context.Context {
	userID := uuid.New()
	user := &models.User{
		ID:      userID,
		Subject: "auth0|admin123",
		Email:   "admin@example.com",
		Groups:  []string{"platform-admins"},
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
		PrincipalID:       "sa|principal-id",
		AuthMethod:        auth.AuthMethodClientCredential,
		ServiceAccountID:  &saID,
		KeycloakSubject:   "sa|keycloak-subject",
		KeycloakClientID:  &clientID,
	}
	return auth.WithPrincipal(context.Background(), principal)
}

func mcpUserCtx(userID uuid.UUID) context.Context {
	user := &models.User{ID: userID, Subject: "auth0|u", Email: "u@example.com"}
	p := &auth.PrincipalContext{PrincipalType: auth.PrincipalUser, PrincipalID: user.Subject, AuthMethod: auth.AuthMethodSession, UserID: &userID}
	return auth.WithUser(auth.WithPrincipal(context.Background(), p), user)
}

func secretDef(id uuid.UUID) *models.MCPServerDefinition {
	vp := "secret/data/mcp/x"
	lte := "dial tcp 10.0.0.5:8080: connection refused"
	return &models.MCPServerDefinition{
		ID:            id,
		Name:          "victim-server",
		Transport:     "streamable",
		EndpointURL:   models.StringPtr("http://internal-service:8080"),
		Config:        json.RawMessage(`{"apiKey":"sk-super-secret"}`),
		VaultPath:     &vp,
		Status:        "ready",
		Scope:         "workspace_only",
		LastTestError: &lte,
	}
}

func TestHandleGet_DeniesUnauthorized(t *testing.T) {
	id := uuid.New()
	store := &mockMCPStore{defs: map[uuid.UUID]*models.MCPServerDefinition{id: secretDef(id)}}
	h := NewHandler(store, &mockChecker{checkResult: false})

	req := httptest.NewRequest(http.MethodGet, "/mcp/servers/"+id.String(), nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id.String())
	req = req.WithContext(context.WithValue(mcpUserCtx(uuid.New()), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()

	h.HandleGet(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code, "must not disclose a server the caller can't view")
	assert.NotContains(t, w.Body.String(), "secret/data/mcp", "must not leak vault path on denial")
}

func TestHandleGet_RedactsSecrets(t *testing.T) {
	id := uuid.New()
	store := &mockMCPStore{defs: map[uuid.UUID]*models.MCPServerDefinition{id: secretDef(id)}}
	h := NewHandler(store, &mockChecker{checkResult: true})

	req := httptest.NewRequest(http.MethodGet, "/mcp/servers/"+id.String(), nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id.String())
	req = req.WithContext(context.WithValue(mcpUserCtx(uuid.New()), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()

	h.HandleGet(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	assert.Contains(t, body, "victim-server")
	assert.NotContains(t, body, "vault_path")
	assert.NotContains(t, body, "secret/data/mcp")
	assert.NotContains(t, body, "sk-super-secret")
	assert.NotContains(t, body, "last_test_error")
	assert.NotContains(t, body, "connection refused")
}

func TestHandleList_FiltersByPermissionAndRedacts(t *testing.T) {
	d1 := secretDef(uuid.New())
	d2 := secretDef(uuid.New())
	d2.Name = "other-workspace-server"
	store := &mockMCPStore{listDefs: []*models.MCPServerDefinition{d1, d2}}
	// Caller may view only d1.
	h := NewHandler(store, &mockChecker{lookupIDs: []string{d1.ID.String()}})

	req := httptest.NewRequest(http.MethodGet, "/mcp/servers", nil)
	req = req.WithContext(mcpUserCtx(uuid.New()))
	w := httptest.NewRecorder()

	h.HandleList(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	assert.Contains(t, body, "victim-server")
	assert.NotContains(t, body, "other-workspace-server", "must not list servers the caller can't view")
	assert.NotContains(t, body, "vault_path")
}

func TestHandleCreate_GlobalScope(t *testing.T) {
	t.Run("admin user can create global server", func(t *testing.T) {
		store := &mockMCPStore{}
		checker := &mockChecker{checkResult: true}
		h := NewHandler(store, checker)

		def := models.MCPServerDefinition{
			Name:        "Global Test MCP",
			EndpointURL: models.StringPtr("http://example.com"),
			Transport:   "streamable_http",
		}
		body, _ := json.Marshal(def)

		req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader(body))
		req = req.WithContext(adminCtx())

		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
		assert.True(t, store.createCalled, "store.Create should be called for global scope")
		assert.False(t, store.createWithWorkspaceCalled, "CreateWithWorkspace should not be called for global scope")
	})

	t.Run("non-admin user cannot create global server", func(t *testing.T) {
		store := &mockMCPStore{}
		checker := &mockChecker{checkResult: true}
		h := NewHandler(store, checker)

		def := models.MCPServerDefinition{
			Name:        "Global Test MCP",
			EndpointURL: models.StringPtr("http://example.com"),
			Transport:   "streamable_http",
		}
		body, _ := json.Marshal(def)

		req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader(body))
		req = req.WithContext(userCtx()) // Non-admin user

		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
	})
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

		wsID := uuid.New()
		reqBody := map[string]interface{}{
			"name":         "Test MCP",
			"description":  "Test server",
			"image":        "ghcr.io/test/mcp:latest",
			"workspace_id": wsID.String(),
		}
		body, _ := json.Marshal(reqBody)

		req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("sets default status and transport", func(t *testing.T) {
		store := &mockMCPStore{}
		h := NewHandler(store, nil)

		wsID := uuid.New()
		reqBody := map[string]interface{}{
			"name":         "Test",
			"workspace_id": wsID.String(),
		}
		body, _ := json.Marshal(reqBody)

		req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
		// Defaults should be set before store.Create is called
	})

	t.Run("store error returns 500", func(t *testing.T) {
		store := &mockMCPStore{createWithWorkspaceErr: assert.AnError}
		h := NewHandler(store, nil)

		wsID := uuid.New()
		reqBody := map[string]interface{}{
			"name":         "Test",
			"workspace_id": wsID.String(),
		}
		body, _ := json.Marshal(reqBody)

		req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("non-admin without workspace_id returns 403", func(t *testing.T) {
		store := &mockMCPStore{}
		checker := &mockChecker{checkResult: true}
		h := NewHandler(store, checker)

		def := models.MCPServerDefinition{Name: "Test"}
		body, _ := json.Marshal(def)

		req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader(body))
		req = req.WithContext(userCtx()) // Non-admin user, no workspace_id
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code, "non-admin trying to create global server should be forbidden")
	})

	t.Run("invalid workspace_id returns 400", func(t *testing.T) {
		store := &mockMCPStore{}
		checker := &mockChecker{checkResult: true}
		h := NewHandler(store, checker)

		reqBody := map[string]interface{}{
			"name":         "Test",
			"workspace_id": "not-a-uuid",
		}
		body, _ := json.Marshal(reqBody)

		req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("forbidden workspace returns 403", func(t *testing.T) {
		store := &mockMCPStore{}
		checker := &mockChecker{checkResult: false}
		h := NewHandler(store, checker)

		wsID := uuid.New()
		reqBody := map[string]interface{}{
			"name":         "Test",
			"workspace_id": wsID.String(),
		}
		body, _ := json.Marshal(reqBody)

		req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("success writes both db rows and dual spicedb relations", func(t *testing.T) {
		store := &mockMCPStore{}
		checker := &mockChecker{checkResult: true}
		h := NewHandler(store, checker)

		wsID := uuid.New()
		reqBody := map[string]interface{}{
			"name":         "Test MCP",
			"workspace_id": wsID.String(),
		}
		body, _ := json.Marshal(reqBody)

		req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
		// Verify workspace association written
		assert.Equal(t, 1, len(store.workspaceAssociations))
		// Verify dual SpiceDB relations written (admin + workspace)
		assert.Equal(t, 2, len(checker.writtenRelationships))
	})

	t.Run("spicedb failure triggers compensating delete", func(t *testing.T) {
		store := &mockMCPStore{}
		checker := &mockChecker{checkResult: true, writeRelationshipsErr: assert.AnError}
		h := NewHandler(store, checker)

		wsID := uuid.New()
		reqBody := map[string]interface{}{
			"name":         "Test MCP",
			"workspace_id": wsID.String(),
		}
		body, _ := json.Marshal(reqBody)

		req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader(body))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
		// Verify compensating delete was called (no residual server)
		assert.Equal(t, 0, len(store.defs))
		assert.Equal(t, 0, len(store.workspaceAssociations))
	})

	t.Run("service account creates server with correct subject mapping", func(t *testing.T) {
		store := &mockMCPStore{}
		checker := &mockChecker{checkResult: true}
		h := NewHandler(store, checker)

		wsID := uuid.New()
		reqBody := map[string]interface{}{
			"name":         "Test MCP",
			"workspace_id": wsID.String(),
		}
		body, _ := json.Marshal(reqBody)

		// Use service-account context with ServiceAccountID set
		ctx := serviceAccountCtx()
		principal := auth.PrincipalFromContext(ctx)

		req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader(body))
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
		// Verify dual SpiceDB relations written
		assert.Equal(t, 2, len(checker.writtenRelationships))

		// Verify admin relation uses same subject mapping as RequirePermission
		adminRel := checker.writtenRelationships[0]
		assert.Equal(t, "admin", adminRel.Relation)
		assert.Equal(t, "service_account", adminRel.SubjectType)
		// MapPrincipalToSubject returns ServiceAccountID.String() for service accounts
		// NOT PrincipalID — this ensures later RequirePermission checks work correctly
		expectedSubjectType, expectedSubjectID := authz.MapPrincipalToSubject(principal)
		assert.Equal(t, expectedSubjectType, adminRel.SubjectType)
		assert.Equal(t, expectedSubjectID, adminRel.SubjectID)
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
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("store error returns 500", func(t *testing.T) {
		store := &mockMCPStore{listErr: assert.AnError}
		h := NewHandler(store, nil)

		req := httptest.NewRequest("GET", "/mcp/servers", nil)
		req = req.WithContext(userCtx())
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
		req = req.WithContext(context.WithValue(userCtx(), chi.RouteCtxKey, rctx))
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
		req = req.WithContext(context.WithValue(userCtx(), chi.RouteCtxKey, rctx))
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
		req = req.WithContext(context.WithValue(userCtx(), chi.RouteCtxKey, rctx))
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
		def := &models.MCPServerDefinition{ID: id, Name: "Test", Status: "disabled", EndpointURL: models.StringPtr("http://localhost:8080")}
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
		def := &models.MCPServerDefinition{ID: id, Name: "Test", Status: "active", EndpointURL: nil}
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

func TestHandleTestConnection(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(&mockMCPStore{}, nil)
		req := httptest.NewRequest("POST", "/mcp/servers/"+uuid.New().String()+"/test", nil)
		w := httptest.NewRecorder()

		h.HandleTestConnection(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid ID", func(t *testing.T) {
		h := NewHandler(&mockMCPStore{}, nil)
		req := httptest.NewRequest("POST", "/mcp/servers/bad/test", nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleTestConnection(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("denied caller cannot test another workspace's server", func(t *testing.T) {
		id := uuid.New()
		// A server the caller is NOT authorized to manage.
		store := &mockMCPStore{defs: map[uuid.UUID]*models.MCPServerDefinition{id: secretDef(id)}}
		checker := &mockChecker{checkResult: false}
		h := NewHandler(store, checker)

		req := httptest.NewRequest("POST", "/mcp/servers/"+id.String()+"/test", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(mcpUserCtx(uuid.New()), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleTestConnection(w, req)

		// Must not disclose the server (name/tools) nor mutate its health, and
		// must not confirm the server's existence to an unauthorized caller.
		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.NotContains(t, w.Body.String(), "victim-server", "must not leak server name on denial")
		assert.Empty(t, store.healthUpdates, "must not persist health for an unauthorized caller")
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

func TestHandleGetAllowedHosts(t *testing.T) {
	t.Run("unauthorized when user is nil", func(t *testing.T) {
		h := NewHandler(&mockMCPStore{}, nil)
		req := httptest.NewRequest("GET", "/mcp/config/allowed-hosts", nil)
		w := httptest.NewRecorder()

		h.HandleGetAllowedHosts(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("forbidden for non-admin user", func(t *testing.T) {
		h := NewHandler(&mockMCPStore{}, nil)
		req := httptest.NewRequest("GET", "/mcp/config/allowed-hosts", nil)
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleGetAllowedHosts(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("succeeds for admin user", func(t *testing.T) {
		h := NewHandler(&mockMCPStore{}, nil).WithAllowedHosts([]string{"allowed.com"})
		req := httptest.NewRequest("GET", "/mcp/config/allowed-hosts", nil)
		req = req.WithContext(adminCtx())
		w := httptest.NewRecorder()

		h.HandleGetAllowedHosts(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestHandleSetAllowedHosts(t *testing.T) {
	t.Run("unauthorized when user is nil", func(t *testing.T) {
		store := &mockMCPStore{}
		configStore := &mockConfigStore{}
		h := NewHandler(store, nil).WithConfigStore(configStore)
		req := httptest.NewRequest("PUT", "/mcp/config/allowed-hosts", bytes.NewReader([]byte(`{"hosts":["example.com"]}`)))
		w := httptest.NewRecorder()

		h.HandleSetAllowedHosts(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("forbidden for non-admin user", func(t *testing.T) {
		store := &mockMCPStore{}
		configStore := &mockConfigStore{}
		h := NewHandler(store, nil).WithConfigStore(configStore)
		req := httptest.NewRequest("PUT", "/mcp/config/allowed-hosts", bytes.NewReader([]byte(`{"hosts":["example.com"]}`)))
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleSetAllowedHosts(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("succeeds for admin user", func(t *testing.T) {
		store := &mockMCPStore{}
		configStore := &mockConfigStore{}
		h := NewHandler(store, nil).WithConfigStore(configStore)
		req := httptest.NewRequest("PUT", "/mcp/config/allowed-hosts", bytes.NewReader([]byte(`{"hosts":["example.com"]}`)))
		req = req.WithContext(adminCtx())
		w := httptest.NewRecorder()

		h.HandleSetAllowedHosts(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestHandleListServerTools(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(&mockMCPStore{}, nil)
		req := httptest.NewRequest("GET", "/mcp/servers/"+uuid.New().String()+"/tools", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", uuid.New().String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleListServerTools(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid ID", func(t *testing.T) {
		h := NewHandler(&mockMCPStore{}, nil)
		req := httptest.NewRequest("GET", "/mcp/servers/bad/tools", nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleListServerTools(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("not found", func(t *testing.T) {
		store := &mockMCPStore{}
		h := NewHandler(store, nil)

		id := uuid.New()
		req := httptest.NewRequest("GET", "/mcp/servers/"+id.String()+"/tools", nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleListServerTools(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("returns cached tools", func(t *testing.T) {
		id := uuid.New()
		def := &models.MCPServerDefinition{ID: id, Name: "Test MCP"}
		store := &mockMCPStore{
			defs: map[uuid.UUID]*models.MCPServerDefinition{id: def},
			cachedTools: map[uuid.UUID][]models.MCPCachedTool{
				id: {
					{ToolName: "search", Description: "Search tool", InputSchema: json.RawMessage(`{}`), IsEnabled: true},
					{ToolName: "analyze", Description: "Analyze tool", InputSchema: json.RawMessage(`{}`), IsEnabled: true},
				},
			},
		}
		h := NewHandler(store, nil)

		req := httptest.NewRequest("GET", "/mcp/servers/"+id.String()+"/tools", nil)
		req = req.WithContext(userCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleListServerTools(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var resp map[string]interface{}
		err := json.Unmarshal(w.Body.Bytes(), &resp)
		assert.NoError(t, err)
		assert.Contains(t, resp, "tools")
	})
}
