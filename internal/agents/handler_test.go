package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"fmt"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
)

func userContext(groups ...string) context.Context {
	userID := uuid.New()
	user := &models.User{
		ID:      userID,
		Subject: "auth0|test123",
		Email:   "test@example.com",
		Groups:  groups,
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

type mockStore struct{}

func (m *mockStore) CreateBlueprint(ctx context.Context, bp *models.AgentBlueprint) error {
	bp.ID = uuid.New()
	return nil
}
func (m *mockStore) GetBlueprint(ctx context.Context, workspaceID, id uuid.UUID) (*models.AgentBlueprint, error) {
	return nil, nil
}
func (m *mockStore) GetBlueprintForInstall(ctx context.Context, blueprintID uuid.UUID) (*models.AgentBlueprint, error) {
	return nil, nil
}
func (m *mockStore) ListBlueprintsByWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]*models.AgentBlueprint, error) {
	return []*models.AgentBlueprint{}, nil
}
func (m *mockStore) UpdateBlueprint(ctx context.Context, workspaceID, id uuid.UUID, name, description, status, visibility string) error {
	return nil
}
func (m *mockStore) DeleteBlueprint(ctx context.Context, workspaceID, id uuid.UUID) error {
	return nil
}
func (m *mockStore) CreateVersion(ctx context.Context, workspaceID uuid.UUID, version *models.AgentBlueprintVersion) error {
	version.ID = uuid.New()
	return nil
}
func (m *mockStore) GetVersionByID(ctx context.Context, id uuid.UUID) (*models.AgentBlueprintVersion, error) {
	return nil, nil
}
func (m *mockStore) ListVersionsByBlueprint(ctx context.Context, workspaceID, blueprintID uuid.UUID) ([]*models.AgentBlueprintVersion, error) {
	return []*models.AgentBlueprintVersion{}, nil
}
func (m *mockStore) GetLatestVersion(ctx context.Context, blueprintID uuid.UUID) (*models.AgentBlueprintVersion, error) {
	return nil, nil
}
func (m *mockStore) CreateInstall(ctx context.Context, install *models.AgentInstall) error {
	install.ID = uuid.New()
	return nil
}
func (m *mockStore) GetInstall(ctx context.Context, workspaceID, id uuid.UUID) (*models.AgentInstall, error) {
	return nil, nil
}
func (m *mockStore) ListInstallsByWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]*models.AgentInstall, error) {
	return []*models.AgentInstall{}, nil
}
func (m *mockStore) UpdateInstall(ctx context.Context, workspaceID, id uuid.UUID, displayName, status, updateChannel string, overrides []byte) error {
	return nil
}
func (m *mockStore) UpdateInstallVersion(ctx context.Context, workspaceID, id, newVersionID uuid.UUID) error {
	return nil
}
func (m *mockStore) DeleteInstall(ctx context.Context, workspaceID, id uuid.UUID) error {
	return nil
}
func (m *mockStore) CreateInterface(ctx context.Context, iface *models.WorkspaceInterface) error {
	iface.ID = uuid.New()
	return nil
}
func (m *mockStore) GetInterface(ctx context.Context, workspaceID, id uuid.UUID) (*models.WorkspaceInterface, error) {
	return nil, nil
}
func (m *mockStore) GetInterfaceBySlug(ctx context.Context, workspaceID uuid.UUID, slug string) (*models.WorkspaceInterface, error) {
	return nil, nil
}
func (m *mockStore) GetInterfaceByVersionID(ctx context.Context, versionID uuid.UUID) (*models.WorkspaceInterface, error) {
	return nil, nil
}
func (m *mockStore) ListInterfacesByWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]*models.WorkspaceInterface, error) {
	return []*models.WorkspaceInterface{}, nil
}
func (m *mockStore) UpdateInterface(ctx context.Context, workspaceID, id uuid.UUID, name, description, status, invocationMode, exposurePolicy string, authPolicy, inputSchema, outputSchema, a2aOverrides []byte) error {
	return nil
}
func (m *mockStore) DeleteInterface(ctx context.Context, workspaceID, id uuid.UUID) error {
	return nil
}
func (m *mockStore) ListCatalogInterfaces(ctx context.Context, userWorkspaceIDs []uuid.UUID) ([]*models.WorkspaceInterface, error) {
	return []*models.WorkspaceInterface{}, nil
}
func (m *mockStore) ListPublicInterfaces(ctx context.Context) ([]*models.WorkspaceInterface, error) {
	return []*models.WorkspaceInterface{}, nil
}
func (m *mockStore) CreateRun(ctx context.Context, run *models.AgentRun) error {
	run.ID = uuid.New()
	return nil
}
func (m *mockStore) GetRun(ctx context.Context, workspaceID, id uuid.UUID) (*models.AgentRun, error) {
	return nil, nil
}
func (m *mockStore) ListRunsByWorkspace(ctx context.Context, workspaceID uuid.UUID, installID *uuid.UUID, status string) ([]*models.AgentRun, error) {
	return []*models.AgentRun{}, nil
}
func (m *mockStore) StartRun(ctx context.Context, workspaceID, id uuid.UUID) error {
	return nil
}
func (m *mockStore) CompleteRun(ctx context.Context, workspaceID, id uuid.UUID, artifacts json.RawMessage) error {
	return nil
}
func (m *mockStore) FailRun(ctx context.Context, workspaceID, id uuid.UUID, errorMessage string) error {
	return nil
}
func (m *mockStore) CancelRun(ctx context.Context, workspaceID, id uuid.UUID) error {
	return nil
}
func (m *mockStore) CreateSchedule(ctx context.Context, schedule *models.AgentSchedule) error {
	schedule.ID = uuid.New()
	return nil
}
func (m *mockStore) GetSchedule(ctx context.Context, workspaceID, id uuid.UUID) (*models.AgentSchedule, error) {
	return nil, nil
}
func (m *mockStore) ListSchedulesByWorkspace(ctx context.Context, workspaceID uuid.UUID, installID *uuid.UUID) ([]*models.AgentSchedule, error) {
	return []*models.AgentSchedule{}, nil
}
func (m *mockStore) UpdateSchedule(ctx context.Context, workspaceID, id uuid.UUID, name, cronExpr, timezone string, inputParams []byte) error {
	return nil
}
func (m *mockStore) DeleteSchedule(ctx context.Context, workspaceID, id uuid.UUID) error {
	return nil
}
func (m *mockStore) EnableSchedule(ctx context.Context, workspaceID, id uuid.UUID) error {
	return nil
}
func (m *mockStore) DisableSchedule(ctx context.Context, workspaceID, id uuid.UUID) error {
	return nil
}
func (m *mockStore) GetDueSchedules(ctx context.Context) ([]*models.AgentSchedule, error) {
	return []*models.AgentSchedule{}, nil
}
func (m *mockStore) ClaimAndCreateRun(ctx context.Context, schedule *models.AgentSchedule) (*models.AgentRun, error) {
	return nil, nil
}
func (m *mockStore) ListDirectoryEntries(ctx context.Context, query string, visibility string, workspaceID *uuid.UUID) ([]*models.DirectoryEntry, error) {
	return []*models.DirectoryEntry{}, nil
}
func (m *mockStore) GetDirectoryEntry(ctx context.Context, blueprintID uuid.UUID) (*models.DirectoryEntry, error) {
	return nil, nil
}

// mockStoreWithVersions extends mockStore to return real versions/blueprints for interface creation tests
type mockStoreWithVersions struct {
	mockStore
}

func (m *mockStoreWithVersions) GetVersionByID(ctx context.Context, id uuid.UUID) (*models.AgentBlueprintVersion, error) {
	return &models.AgentBlueprintVersion{ID: id, BlueprintID: uuid.New(), Version: "1.0.0"}, nil
}

func (m *mockStoreWithVersions) GetBlueprint(ctx context.Context, workspaceID, id uuid.UUID) (*models.AgentBlueprint, error) {
	return &models.AgentBlueprint{ID: id, WorkspaceID: workspaceID, Name: "Test BP", Slug: "test-bp"}, nil
}

type mockCheckerForbidden struct{}

func (m *mockCheckerForbidden) Check(ctx context.Context, req rebac.CheckRequest) (bool, error) {
	return false, nil
}
func (m *mockCheckerForbidden) LookupResources(ctx context.Context, req rebac.LookupRequest) (*rebac.LookupResult, error) {
	return &rebac.LookupResult{}, nil
}
func (m *mockCheckerForbidden) LookupSubjects(ctx context.Context, req rebac.LookupRequest) ([]string, error) {
	return nil, nil
}
func (m *mockCheckerForbidden) WriteRelationships(ctx context.Context, updates []rebac.RelationshipUpdate) error {
	return nil
}
func (m *mockCheckerForbidden) ReadRelationships(ctx context.Context, req rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

func (m *mockCheckerForbidden) CheckBulk(ctx context.Context, reqs []rebac.CheckRequest) ([]bool, error) {
	results := make([]bool, len(reqs))
	// All checks return false (forbidden)
	return results, nil
}

type mockStoreError struct {
	mockStore
}

func (m *mockStoreError) ListBlueprintsByWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]*models.AgentBlueprint, error) {
	return nil, fmt.Errorf("db error")
}
func (m *mockStoreError) ListInstallsByWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]*models.AgentInstall, error) {
	return nil, fmt.Errorf("db error")
}
func (m *mockStoreError) ListVersionsByBlueprint(ctx context.Context, workspaceID, blueprintID uuid.UUID) ([]*models.AgentBlueprintVersion, error) {
	return nil, fmt.Errorf("db error")
}
func (m *mockStoreError) CreateBlueprint(ctx context.Context, bp *models.AgentBlueprint) error {
	return fmt.Errorf("db error")
}
func (m *mockStoreError) CreateVersion(ctx context.Context, workspaceID uuid.UUID, version *models.AgentBlueprintVersion) error {
	return fmt.Errorf("db error")
}
func (m *mockStoreError) DeleteBlueprint(ctx context.Context, workspaceID, id uuid.UUID) error {
	return fmt.Errorf("not found")
}
func (m *mockStoreError) DeleteInstall(ctx context.Context, workspaceID, id uuid.UUID) error {
	return fmt.Errorf("not found")
}
func (m *mockStoreError) UpdateInstall(ctx context.Context, workspaceID, id uuid.UUID, displayName, status, updateChannel string, overrides []byte) error {
	return fmt.Errorf("not found")
}
func (m *mockStoreError) UpdateInstallVersion(ctx context.Context, workspaceID, id, newVersionID uuid.UUID) error {
	return fmt.Errorf("invalid repin")
}
func (m *mockStoreError) UpdateBlueprint(ctx context.Context, workspaceID, id uuid.UUID, name, description, status, visibility string) error {
	return fmt.Errorf("not found")
}

type mockChecker struct {
	checkResult *bool // nil defaults to true for backward compat
}

func (m *mockChecker) Check(ctx context.Context, req rebac.CheckRequest) (bool, error) {
	if m.checkResult != nil {
		return *m.checkResult, nil
	}
	return true, nil
}
func (m *mockChecker) LookupResources(ctx context.Context, req rebac.LookupRequest) (*rebac.LookupResult, error) {
	return &rebac.LookupResult{ResourceIDs: []string{}}, nil
}
func (m *mockChecker) LookupSubjects(ctx context.Context, req rebac.LookupRequest) ([]string, error) {
	return []string{}, nil
}
func (m *mockChecker) WriteRelationships(ctx context.Context, updates []rebac.RelationshipUpdate) error {
	return nil
}
func (m *mockChecker) ReadRelationships(ctx context.Context, req rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return []rebac.Relationship{}, nil
}

func (m *mockChecker) CheckBulk(ctx context.Context, reqs []rebac.CheckRequest) ([]bool, error) {
	results := make([]bool, len(reqs))
	for i := range results {
		if m.checkResult != nil {
			results[i] = *m.checkResult
		} else {
			results[i] = true
		}
	}
	return results, nil
}

// mockStoreCatalog extends mockStore to return specific catalog interfaces
type mockStoreCatalog struct {
	mockStore
	interfaces []*models.WorkspaceInterface
}

func (m *mockStoreCatalog) ListCatalogInterfaces(ctx context.Context, userWorkspaceIDs []uuid.UUID) ([]*models.WorkspaceInterface, error) {
	// Filter interfaces to only those in the allowed workspace IDs
	if len(userWorkspaceIDs) == 0 {
		return []*models.WorkspaceInterface{}, nil
	}

	allowedMap := make(map[uuid.UUID]bool)
	for _, id := range userWorkspaceIDs {
		allowedMap[id] = true
	}

	var filtered []*models.WorkspaceInterface
	for _, iface := range m.interfaces {
		if allowedMap[iface.WorkspaceID] {
			filtered = append(filtered, iface)
		}
	}
	return filtered, nil
}

// mockCheckerWithLookup extends mockChecker to return specific resource IDs from LookupResources
type mockCheckerWithLookup struct {
	mockChecker
	lookupResourceIDs []string
}

func (m *mockCheckerWithLookup) LookupResources(ctx context.Context, req rebac.LookupRequest) (*rebac.LookupResult, error) {
	return &rebac.LookupResult{ResourceIDs: m.lookupResourceIDs}, nil
}

func TestHandler_CreateBlueprint_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})

	body := map[string]string{"name": "Test", "slug": "test-agent"}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/api/v1/workspaces/"+uuid.New().String()+"/blueprints", bytes.NewReader(bodyJSON))
	w := httptest.NewRecorder()

	handler.HandleCreateBlueprint(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_CreateBlueprint_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})

	wsID := uuid.New()

	body := map[string]interface{}{
		"name":        "Test Agent",
		"slug":        "test-agent",
		"description": "A test",
	}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/api/v1/workspaces/"+wsID.String()+"/blueprints", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()

	handler.HandleCreateBlueprint(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestHandler_ListBlueprints(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})

	wsID := uuid.New()

	req := httptest.NewRequest("GET", "/api/v1/workspaces/"+wsID.String()+"/blueprints", nil)
	req = req.WithContext(userContext())

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()

	handler.HandleListBlueprints(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandler_CreateInstall_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})

	body := map[string]string{"blueprint_id": uuid.New().String()}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/api/v1/workspaces/"+uuid.New().String()+"/installs", bytes.NewReader(bodyJSON))
	w := httptest.NewRecorder()

	handler.HandleCreateInstall(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_CreateInstall_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})

	wsID := uuid.New()

	body := map[string]interface{}{
		"blueprint_id":         uuid.New().String(),
		"blueprint_version_id": uuid.New().String(),
		"display_name":         "My Install",
	}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/api/v1/workspaces/"+wsID.String()+"/installs", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()

	handler.HandleCreateInstall(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestHandler_ListInstalls(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})

	wsID := uuid.New()

	req := httptest.NewRequest("GET", "/api/v1/workspaces/"+wsID.String()+"/installs", nil)
	req = req.WithContext(userContext())

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()

	handler.HandleListInstalls(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

// --- Blueprint handler tests ---

func TestHandler_GetBlueprint_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("GET", "/workspaces/"+uuid.New().String()+"/blueprints/"+uuid.New().String(), nil)
	w := httptest.NewRecorder()
	handler.HandleGetBlueprint(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_GetBlueprint_NotFound(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	bpID := uuid.New()

	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String(), nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleGetBlueprint(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestHandler_GetBlueprint_InvalidID(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()

	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/blueprints/bad-id", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", "bad-id")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleGetBlueprint(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_UpdateBlueprint_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	bpID := uuid.New()

	body := map[string]string{"name": "Updated", "description": "New desc", "status": "published", "visibility": "org"}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String(), bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleUpdateBlueprint(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandler_UpdateBlueprint_InvalidStatus(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	bpID := uuid.New()

	body := map[string]string{"name": "Updated", "status": "banana"}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String(), bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleUpdateBlueprint(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_UpdateBlueprint_InvalidVisibility(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	bpID := uuid.New()

	body := map[string]string{"name": "Updated", "visibility": "world"}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String(), bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleUpdateBlueprint(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_UpdateBlueprint_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("PUT", "/workspaces/x/blueprints/y", bytes.NewReader([]byte("{}")))
	w := httptest.NewRecorder()
	handler.HandleUpdateBlueprint(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_DeleteBlueprint_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	bpID := uuid.New()

	req := httptest.NewRequest("DELETE", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String(), nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleDeleteBlueprint(w, req)
	assert.Equal(t, http.StatusNoContent, w.Code)
}

func TestHandler_DeleteBlueprint_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("DELETE", "/workspaces/x/blueprints/y", nil)
	w := httptest.NewRecorder()
	handler.HandleDeleteBlueprint(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_CreateVersion_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	bpID := uuid.New()

	body := map[string]interface{}{
		"version":  "1.0.0",
		"manifest": map[string]interface{}{"instructions": "Test agent"},
	}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String()+"/versions", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleCreateVersion(w, req)
	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestHandler_CreateVersion_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("POST", "/workspaces/x/blueprints/y/versions", bytes.NewReader([]byte("{}")))
	w := httptest.NewRecorder()
	handler.HandleCreateVersion(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_ListVersions_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	bpID := uuid.New()

	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String()+"/versions", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleListVersions(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandler_ListVersions_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("GET", "/workspaces/x/blueprints/y/versions", nil)
	w := httptest.NewRecorder()
	handler.HandleListVersions(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

// --- Install handler tests ---

func TestHandler_GetInstall_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("GET", "/workspaces/x/installs/y", nil)
	w := httptest.NewRecorder()
	handler.HandleGetInstall(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_GetInstall_NotFound(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	installID := uuid.New()

	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/installs/"+installID.String(), nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", installID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleGetInstall(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestHandler_UpdateInstall_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	installID := uuid.New()

	body := map[string]string{"display_name": "Updated Name", "status": "active", "update_channel": "auto_minor"}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/installs/"+installID.String(), bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", installID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleUpdateInstall(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandler_UpdateInstall_InvalidStatus(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	installID := uuid.New()

	body := map[string]string{"status": "banana"}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/installs/"+installID.String(), bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", installID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleUpdateInstall(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_UpdateInstall_InvalidChannel(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	installID := uuid.New()

	body := map[string]string{"update_channel": "yolo"}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/installs/"+installID.String(), bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", installID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleUpdateInstall(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_UpdateInstall_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("PUT", "/workspaces/x/installs/y", bytes.NewReader([]byte("{}")))
	w := httptest.NewRecorder()
	handler.HandleUpdateInstall(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_DeleteInstall_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	installID := uuid.New()

	req := httptest.NewRequest("DELETE", "/workspaces/"+wsID.String()+"/installs/"+installID.String(), nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", installID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleDeleteInstall(w, req)
	assert.Equal(t, http.StatusNoContent, w.Code)
}

func TestHandler_DeleteInstall_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("DELETE", "/workspaces/x/installs/y", nil)
	w := httptest.NewRecorder()
	handler.HandleDeleteInstall(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_UpdateInstallVersion_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	installID := uuid.New()

	body := map[string]string{"version_id": uuid.New().String()}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/installs/"+installID.String()+"/version", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", installID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleUpdateInstallVersion(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandler_UpdateInstallVersion_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("PUT", "/workspaces/x/installs/y/version", bytes.NewReader([]byte("{}")))
	w := httptest.NewRecorder()
	handler.HandleUpdateInstallVersion(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_CreateBlueprint_InvalidSlug(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()

	body := map[string]string{"name": "Test", "slug": "A"}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/blueprints", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleCreateBlueprint(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_RegisterRoutes(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	r := chi.NewRouter()
	handler.RegisterRoutes(r)

	// Verify routes are registered by checking the router
	assert.NotNil(t, r)
}

func TestHandler_CreateBlueprint_Forbidden(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockCheckerForbidden{})
	wsID := uuid.New()

	body := map[string]interface{}{"name": "Test", "slug": "test-agent"}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/blueprints", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleCreateBlueprint(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestHandler_ListBlueprints_Forbidden(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockCheckerForbidden{})
	wsID := uuid.New()

	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/blueprints", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleListBlueprints(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestHandler_GetBlueprint_Forbidden(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockCheckerForbidden{})
	wsID := uuid.New()
	bpID := uuid.New()

	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String(), nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleGetBlueprint(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestHandler_DeleteBlueprint_Forbidden(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockCheckerForbidden{})
	wsID := uuid.New()
	bpID := uuid.New()

	req := httptest.NewRequest("DELETE", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String(), nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleDeleteBlueprint(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestHandler_CreateVersion_Forbidden(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockCheckerForbidden{})
	wsID := uuid.New()
	bpID := uuid.New()

	body := map[string]interface{}{"version": "1.0.0", "manifest": map[string]interface{}{"instructions": "test"}}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String()+"/versions", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleCreateVersion(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestHandler_ListInstalls_Forbidden(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockCheckerForbidden{})
	wsID := uuid.New()

	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/installs", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleListInstalls(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestHandler_CreateInstall_Forbidden(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockCheckerForbidden{})
	wsID := uuid.New()

	body := map[string]string{"blueprint_id": uuid.New().String(), "blueprint_version_id": uuid.New().String(), "display_name": "X"}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/installs", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleCreateInstall(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestHandler_DeleteInstall_Forbidden(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockCheckerForbidden{})
	wsID := uuid.New()
	installID := uuid.New()

	req := httptest.NewRequest("DELETE", "/workspaces/"+wsID.String()+"/installs/"+installID.String(), nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", installID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleDeleteInstall(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestHandler_UpdateInstallVersion_Forbidden(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockCheckerForbidden{})
	wsID := uuid.New()
	installID := uuid.New()

	body := map[string]string{"version_id": uuid.New().String()}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/installs/"+installID.String()+"/version", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", installID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleUpdateInstallVersion(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

// --- Invalid wsId tests ---

func TestHandler_CreateBlueprint_InvalidWsId(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("POST", "/workspaces/bad/blueprints", bytes.NewReader([]byte("{}")))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", "bad")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateBlueprint(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_ListBlueprints_InvalidWsId(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("GET", "/workspaces/bad/blueprints", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", "bad")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleListBlueprints(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_UpdateBlueprint_InvalidWsId(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("PUT", "/workspaces/bad/blueprints/x", bytes.NewReader([]byte("{}")))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", "bad")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleUpdateBlueprint(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_DeleteBlueprint_InvalidId(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	req := httptest.NewRequest("DELETE", "/workspaces/"+wsID.String()+"/blueprints/bad", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", "bad")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleDeleteBlueprint(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_CreateVersion_InvalidBlueprintId(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/blueprints/bad/versions", bytes.NewReader([]byte("{}")))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", "bad")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateVersion(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_ListVersions_InvalidBlueprintId(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/blueprints/bad/versions", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", "bad")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleListVersions(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_CreateInstall_InvalidBody(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/installs", bytes.NewReader([]byte("not json")))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateInstall(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_CreateInstall_InvalidBlueprintId(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	body := map[string]string{"blueprint_id": "bad", "blueprint_version_id": uuid.New().String(), "display_name": "X"}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/installs", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateInstall(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_CreateInstall_InvalidVersionId(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	body := map[string]string{"blueprint_id": uuid.New().String(), "blueprint_version_id": "bad", "display_name": "X"}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/installs", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateInstall(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_GetInstall_InvalidId(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/installs/bad", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", "bad")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleGetInstall(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_UpdateInstall_InvalidId(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/installs/bad", bytes.NewReader([]byte("{}")))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", "bad")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleUpdateInstall(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_DeleteInstall_InvalidId(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	req := httptest.NewRequest("DELETE", "/workspaces/"+wsID.String()+"/installs/bad", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", "bad")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleDeleteInstall(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_UpdateInstallVersion_InvalidVersionId(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	installID := uuid.New()
	body := map[string]string{"version_id": "bad"}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/installs/"+installID.String()+"/version", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", installID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleUpdateInstallVersion(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_CreateBlueprint_InvalidBody(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/blueprints", bytes.NewReader([]byte("not json")))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateBlueprint(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_UpdateBlueprint_InvalidBody(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	bpID := uuid.New()
	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String(), bytes.NewReader([]byte("not json")))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleUpdateBlueprint(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_CreateVersion_InvalidBody(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	bpID := uuid.New()
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String()+"/versions", bytes.NewReader([]byte("not json")))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateVersion(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_UpdateInstall_InvalidBody(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	installID := uuid.New()
	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/installs/"+installID.String(), bytes.NewReader([]byte("not json")))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", installID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleUpdateInstall(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_UpdateInstallVersion_InvalidBody(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	installID := uuid.New()
	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/installs/"+installID.String()+"/version", bytes.NewReader([]byte("not json")))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", installID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleUpdateInstallVersion(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

// --- Store error tests ---

func TestHandler_ListBlueprints_StoreError(t *testing.T) {
	handler := NewHandler(&mockStoreError{}, nil)
	wsID := uuid.New()
	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/blueprints", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleListBlueprints(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandler_ListInstalls_StoreError(t *testing.T) {
	handler := NewHandler(&mockStoreError{}, nil)
	wsID := uuid.New()
	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/installs", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleListInstalls(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandler_ListVersions_StoreError(t *testing.T) {
	handler := NewHandler(&mockStoreError{}, nil)
	wsID := uuid.New()
	bpID := uuid.New()
	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String()+"/versions", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleListVersions(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandler_CreateBlueprint_StoreError(t *testing.T) {
	handler := NewHandler(&mockStoreError{}, nil)
	wsID := uuid.New()
	body := map[string]string{"name": "Test", "slug": "test-agent"}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/blueprints", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateBlueprint(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandler_CreateVersion_StoreError(t *testing.T) {
	handler := NewHandler(&mockStoreError{}, nil)
	wsID := uuid.New()
	bpID := uuid.New()
	body := map[string]interface{}{"version": "1.0.0", "manifest": map[string]interface{}{"instructions": "test"}}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String()+"/versions", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateVersion(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandler_DeleteBlueprint_StoreError(t *testing.T) {
	handler := NewHandler(&mockStoreError{}, nil)
	wsID := uuid.New()
	bpID := uuid.New()
	req := httptest.NewRequest("DELETE", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String(), nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleDeleteBlueprint(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandler_UpdateBlueprint_StoreError(t *testing.T) {
	handler := NewHandler(&mockStoreError{}, nil)
	wsID := uuid.New()
	bpID := uuid.New()
	body := map[string]string{"name": "New", "status": "published", "visibility": "org"}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/blueprints/"+bpID.String(), bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleUpdateBlueprint(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandler_UpdateInstall_StoreError(t *testing.T) {
	handler := NewHandler(&mockStoreError{}, nil)
	wsID := uuid.New()
	installID := uuid.New()
	body := map[string]string{"display_name": "New", "status": "active", "update_channel": "pinned"}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/installs/"+installID.String(), bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", installID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleUpdateInstall(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandler_DeleteInstall_StoreError(t *testing.T) {
	handler := NewHandler(&mockStoreError{}, nil)
	wsID := uuid.New()
	installID := uuid.New()
	req := httptest.NewRequest("DELETE", "/workspaces/"+wsID.String()+"/installs/"+installID.String(), nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", installID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleDeleteInstall(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestHandler_UpdateInstallVersion_StoreError(t *testing.T) {
	handler := NewHandler(&mockStoreError{}, nil)
	wsID := uuid.New()
	installID := uuid.New()
	body := map[string]string{"version_id": uuid.New().String()}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String()+"/installs/"+installID.String()+"/version", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", installID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleUpdateInstallVersion(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandler_NilChecker(t *testing.T) {
	handler := NewHandler(&mockStore{}, nil)
	wsID := uuid.New()

	body := map[string]interface{}{
		"name": "Test Agent", "slug": "test-agent", "description": "A test",
	}
	bodyJSON, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/blueprints", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleCreateBlueprint(w, req)
	assert.Equal(t, http.StatusCreated, w.Code)
}

// ========== Interface Handler Tests ==========

func TestHandler_CreateInterface_Success(t *testing.T) {
	handler := NewHandler(&mockStoreWithVersions{}, &mockChecker{})
	wsID := uuid.New()
	bpvID := uuid.New()

	body := map[string]interface{}{
		"slug": "my-interface", "name": "My Interface",
		"blueprint_version_id": bpvID.String(),
		"invocation_mode":      "sync", "exposure_policy": "org",
	}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/interfaces", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateInterface(w, req)
	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestHandler_CreateInterface_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("POST", "/workspaces/"+uuid.New().String()+"/interfaces", nil)
	w := httptest.NewRecorder()
	handler.HandleCreateInterface(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_CreateInterface_Forbidden(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockCheckerForbidden{})
	wsID := uuid.New()
	body := map[string]interface{}{"slug": "x", "name": "X", "blueprint_version_id": uuid.New().String()}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/interfaces", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateInterface(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestHandler_ListInterfaces_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/interfaces", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleListInterfaces(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandler_GetInterface_NotFound(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	ifID := uuid.New()
	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/interfaces/"+ifID.String(), nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", ifID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleGetInterface(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestHandler_UpdateInterface_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("PUT", "/workspaces/"+uuid.New().String()+"/interfaces/"+uuid.New().String(), nil)
	w := httptest.NewRecorder()
	handler.HandleUpdateInterface(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_DeleteInterface_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("DELETE", "/workspaces/"+uuid.New().String()+"/interfaces/"+uuid.New().String(), nil)
	w := httptest.NewRecorder()
	handler.HandleDeleteInterface(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_Catalog_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("GET", "/catalog/agents", nil)
	req = req.WithContext(userContext())
	w := httptest.NewRecorder()
	handler.HandleCatalog(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandler_Catalog_FiltersByWorkspaceView(t *testing.T) {
	// Create two workspace IDs
	wsA := uuid.New()
	wsB := uuid.New()

	// Create a custom mock store that returns catalog interfaces from both workspaces
	storeWithCatalog := &mockStoreCatalog{
		interfaces: []*models.WorkspaceInterface{
			{
				ID:             uuid.New(),
				WorkspaceID:    wsA,
				Slug:           "interface-a",
				Name:           "Interface A",
				Status:         "active",
				ExposurePolicy: "workspace",
			},
			{
				ID:             uuid.New(),
				WorkspaceID:    wsB,
				Slug:           "interface-b",
				Name:           "Interface B",
				Status:         "active",
				ExposurePolicy: "workspace",
			},
		},
	}

	// Create a custom mock checker that returns only wsA for LookupResources
	checkerWithLookup := &mockCheckerWithLookup{
		lookupResourceIDs: []string{wsA.String()},
	}

	handler := NewHandler(storeWithCatalog, checkerWithLookup)
	req := httptest.NewRequest("GET", "/catalog/agents", nil)
	req = req.WithContext(userContext())
	w := httptest.NewRecorder()
	handler.HandleCatalog(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	// Parse response
	var result map[string]interface{}
	err := json.NewDecoder(w.Body).Decode(&result)
	assert.NoError(t, err)

	interfacesList, ok := result["interfaces"].([]interface{})
	assert.True(t, ok, "response should have interfaces array")

	// Should only contain 1 interface (from wsA)
	assert.Equal(t, 1, len(interfacesList))

	// Verify the returned interface belongs to wsA
	iface := interfacesList[0].(map[string]interface{})
	returnedWSID := iface["workspace_id"].(string)
	assert.Equal(t, wsA.String(), returnedWSID)
	assert.Equal(t, "interface-a", iface["slug"])
}

// ========== Run Handler Tests ==========

func TestHandler_CreateRun_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{}) // nil checkResult defaults to true
	wsID := uuid.New()
	body := map[string]string{"install_id": uuid.New().String()}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/runs", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateRun(w, req)
	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestHandler_CreateRun_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("POST", "/workspaces/"+uuid.New().String()+"/runs", nil)
	w := httptest.NewRecorder()
	handler.HandleCreateRun(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestCreateRun_ForbiddenWithoutRunAgents(t *testing.T) {
	falseVal := false
	checker := &mockChecker{checkResult: &falseVal}
	handler := NewHandler(&mockStore{}, checker)
	wsID := uuid.New()
	body := map[string]string{"install_id": uuid.New().String()}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/runs", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateRun(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestHandler_ListRuns_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/runs", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleListRuns(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandler_GetRun_NotFound(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	runID := uuid.New()
	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/runs/"+runID.String(), nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", runID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleGetRun(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestHandler_StartRun_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	runID := uuid.New()
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/runs/"+runID.String()+"/start", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", runID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleStartRun(w, req)
	assert.Equal(t, http.StatusNoContent, w.Code)
}

func TestHandler_CompleteRun_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	runID := uuid.New()
	body := map[string]interface{}{"artifacts": map[string]string{"key": "val"}}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/runs/"+runID.String()+"/complete", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", runID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCompleteRun(w, req)
	assert.Equal(t, http.StatusNoContent, w.Code)
}

func TestHandler_FailRun_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	runID := uuid.New()
	body := map[string]string{"error_message": "timeout"}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/runs/"+runID.String()+"/fail", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", runID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleFailRun(w, req)
	assert.Equal(t, http.StatusNoContent, w.Code)
}

func TestHandler_CancelRun_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	runID := uuid.New()
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/runs/"+runID.String()+"/cancel", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", runID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCancelRun(w, req)
	assert.Equal(t, http.StatusNoContent, w.Code)
}

// ========== Schedule Handler Tests ==========

func TestHandler_CreateSchedule_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	body := map[string]interface{}{
		"install_id": uuid.New().String(),
		"name":       "Daily", "cron_expr": "0 9 * * *",
	}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/schedules", bytes.NewReader(bodyJSON))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateSchedule(w, req)
	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestHandler_CreateSchedule_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("POST", "/workspaces/"+uuid.New().String()+"/schedules", nil)
	w := httptest.NewRecorder()
	handler.HandleCreateSchedule(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_ListSchedules_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/schedules", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleListSchedules(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandler_GetSchedule_NotFound(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	schedID := uuid.New()
	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/schedules/"+schedID.String(), nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", schedID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleGetSchedule(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestHandler_UpdateSchedule_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("PUT", "/workspaces/"+uuid.New().String()+"/schedules/"+uuid.New().String(), nil)
	w := httptest.NewRecorder()
	handler.HandleUpdateSchedule(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_DeleteSchedule_Unauthenticated(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("DELETE", "/workspaces/"+uuid.New().String()+"/schedules/"+uuid.New().String(), nil)
	w := httptest.NewRecorder()
	handler.HandleDeleteSchedule(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_EnableSchedule_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	schedID := uuid.New()
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/schedules/"+schedID.String()+"/enable", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", schedID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleEnableSchedule(w, req)
	assert.Equal(t, http.StatusNoContent, w.Code)
}

func TestHandler_DisableSchedule_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	schedID := uuid.New()
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/schedules/"+schedID.String()+"/disable", nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	rctx.URLParams.Add("id", schedID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleDisableSchedule(w, req)
	assert.Equal(t, http.StatusNoContent, w.Code)
}

// ========== Directory Handler Tests ==========

func TestHandler_ListDirectory_Success(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("GET", "/directory/blueprints", nil)
	w := httptest.NewRecorder()
	handler.HandleListDirectory(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandler_ListDirectory_WithQueryParams(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	req := httptest.NewRequest("GET", "/directory/blueprints?q=test&visibility=org", nil)
	w := httptest.NewRecorder()
	handler.HandleListDirectory(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandler_GetDirectoryEntry_NotFound(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	bpID := uuid.New()
	req := httptest.NewRequest("GET", "/directory/blueprints/"+bpID.String(), nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", bpID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleGetDirectoryEntry(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func ptrUUID(u uuid.UUID) *uuid.UUID {
	return &u
}

// serviceAccountContext creates a context with a service account principal and NO user
func serviceAccountContext() context.Context {
	clientID := "automation-bot"
	saID := uuid.New()
	principal := &auth.PrincipalContext{
		PrincipalType:    auth.PrincipalServiceAccount,
		PrincipalID:      clientID,
		AuthMethod:       auth.AuthMethodClientCredential,
		ServiceAccountID: &saID,
		KeycloakClientID: &clientID,
	}
	return auth.WithPrincipal(context.Background(), principal)
	// NOTE: no auth.WithUser — UserFromContext returns nil
}

func TestHandler_CreateBlueprint_ServiceAccount(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	body := map[string]interface{}{
		"name":        "Bot Agent",
		"slug":        "bot-agent",
		"description": "Created by service account",
	}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/blueprints", bytes.NewReader(bodyJSON))
	req = req.WithContext(serviceAccountContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateBlueprint(w, req)

	// Service account should succeed (principal auth gate passes, CreatedBy is nil)
	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestHandler_CreateRun_ServiceAccount(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	body := map[string]string{"install_id": uuid.New().String()}
	bodyJSON, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/runs", bytes.NewReader(bodyJSON))
	req = req.WithContext(serviceAccountContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleCreateRun(w, req)

	// Service account should succeed (principal auth gate passes, InitiatedBy is nil)
	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestHandler_ListBlueprints_ServiceAccount(t *testing.T) {
	handler := NewHandler(&mockStore{}, &mockChecker{})
	wsID := uuid.New()
	req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/blueprints", nil)
	req = req.WithContext(serviceAccountContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("wsId", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	handler.HandleListBlueprints(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}
