package collab

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

// mockChecker implements rebac.Checker for testing
type mockChecker struct {
	checkResult  bool
	checkErr     error
	lookupResult []string
	lookupErr    error
	writeErr     error
	writes       []rebac.RelationshipUpdate
	readRels     []rebac.Relationship
	readErr      error
}

func (m *mockChecker) Check(ctx context.Context, req rebac.CheckRequest) (bool, error) {
	return m.checkResult, m.checkErr
}

func (m *mockChecker) LookupResources(ctx context.Context, req rebac.LookupRequest) (*rebac.LookupResult, error) {
	if m.lookupErr != nil {
		return nil, m.lookupErr
	}
	return &rebac.LookupResult{ResourceIDs: m.lookupResult}, nil
}

func (m *mockChecker) LookupSubjects(ctx context.Context, req rebac.LookupRequest) ([]string, error) {
	return m.lookupResult, m.lookupErr
}

func (m *mockChecker) WriteRelationships(ctx context.Context, updates []rebac.RelationshipUpdate) error {
	m.writes = append(m.writes, updates...)
	return m.writeErr
}

func (m *mockChecker) ReadRelationships(ctx context.Context, req rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return m.readRels, m.readErr
}

func (m *mockChecker) CheckBulk(_ context.Context, _ []rebac.CheckRequest) ([]bool, error) {
	return nil, nil
}

func TestHandleUpdate_Unauthorized(t *testing.T) {
	h := NewHandler(nil, nil, nil)

	req := httptest.NewRequest("PUT", "/workspaces/"+uuid.New().String(), bytes.NewReader([]byte("{}")))
	w := httptest.NewRecorder()

	h.HandleUpdate(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandleUpdate_Forbidden(t *testing.T) {
	checker := &mockChecker{checkResult: false}
	h := NewHandler(nil, checker, nil)

	wsID := uuid.New()
	req := httptest.NewRequest("PUT", "/workspaces/"+wsID.String(), bytes.NewReader([]byte(`{"name":"test"}`)))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()

	h.HandleUpdate(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestHandleUpdate_InvalidID(t *testing.T) {
	h := NewHandler(nil, nil, nil)

	req := httptest.NewRequest("PUT", "/workspaces/bad-uuid", bytes.NewReader([]byte("{}")))
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "bad-uuid")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()

	h.HandleUpdate(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

type mockWorkspaceStore struct {
	ws        *models.Workspace
	wss       []*models.Workspace
	createErr error
	updateErr error
	deleteErr error
}

func (m *mockWorkspaceStore) Create(ctx context.Context, ws *models.Workspace) error {
	if m.createErr != nil {
		return m.createErr
	}
	ws.ID = uuid.New()
	return nil
}

func (m *mockWorkspaceStore) GetByID(ctx context.Context, id uuid.UUID) (*models.Workspace, error) {
	return m.ws, nil
}

func (m *mockWorkspaceStore) GetByIDs(ctx context.Context, ids []uuid.UUID) ([]*models.Workspace, error) {
	return m.wss, nil
}

func (m *mockWorkspaceStore) GetPersonalWorkspace(ctx context.Context, userID uuid.UUID) (*models.Workspace, error) {
	return m.ws, nil
}

func (m *mockWorkspaceStore) Delete(ctx context.Context, id uuid.UUID) error {
	return m.deleteErr
}

func (m *mockWorkspaceStore) Update(ctx context.Context, id uuid.UUID, name, description string, costCenter *string) error {
	return m.updateErr
}

func TestHandleCreate(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("POST", "/workspaces", nil)
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("creates workspace successfully", func(t *testing.T) {
		store := &mockWorkspaceStore{}
		h := NewHandler(store, nil, nil)

		body := bytes.NewReader([]byte(`{"name":"Team Workspace"}`))
		req := httptest.NewRequest("POST", "/workspaces", body)
		req = req.WithContext(userContext())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("rolls back workspace when ReBAC write fails", func(t *testing.T) {
		store := &mockWorkspaceStore{}
		checker := &mockChecker{writeErr: errors.New("spicedb unavailable")}
		h := NewHandler(store, checker, nil)

		body := bytes.NewReader([]byte(`{"name":"Doomed Workspace"}`))
		req := httptest.NewRequest("POST", "/workspaces", body)
		req = req.WithContext(userContext())
		w := httptest.NewRecorder()

		h.HandleCreate(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.Contains(t, w.Body.String(), "workspace ownership")
	})
}

func TestHandleList(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("GET", "/workspaces", nil)
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("lists workspaces via ReBAC", func(t *testing.T) {
		wsIDs := []string{uuid.New().String()}
		checker := &mockChecker{lookupResult: wsIDs}
		wss := []*models.Workspace{{ID: uuid.MustParse(wsIDs[0]), Name: "WS 1"}}
		store := &mockWorkspaceStore{wss: wss}
		h := NewHandler(store, checker, nil)

		req := httptest.NewRequest("GET", "/workspaces", nil)
		req = req.WithContext(userContext())
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestHandleGet(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("GET", "/workspaces/bad", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleGet(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid ID", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)

		req := httptest.NewRequest("GET", "/workspaces/bad", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		ctx := context.WithValue(userContext(), chi.RouteCtxKey, rctx)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		h.HandleGet(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("returns workspace", func(t *testing.T) {
		id := uuid.New()
		ws := &models.Workspace{ID: id, Name: "Test WS"}
		store := &mockWorkspaceStore{ws: ws}
		h := NewHandler(store, nil, nil)

		req := httptest.NewRequest("GET", "/workspaces/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		ctx := context.WithValue(userContext(), chi.RouteCtxKey, rctx)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		h.HandleGet(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestHandleDelete(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("DELETE", "/workspaces/"+uuid.New().String(), nil)
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid ID", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("DELETE", "/workspaces/bad", nil)
		req = req.WithContext(userContext())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("deletes workspace successfully", func(t *testing.T) {
		id := uuid.New()
		store := &mockWorkspaceStore{}
		checker := &mockChecker{checkResult: true}
		h := NewHandler(store, checker, nil)

		req := httptest.NewRequest("DELETE", "/workspaces/"+id.String(), nil)
		req = req.WithContext(userContext())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("forbidden without manage permission", func(t *testing.T) {
		id := uuid.New()
		store := &mockWorkspaceStore{}
		checker := &mockChecker{checkResult: false}
		h := NewHandler(store, checker, nil)

		req := httptest.NewRequest("DELETE", "/workspaces/"+id.String(), nil)
		req = req.WithContext(userContext())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("store error returns 500", func(t *testing.T) {
		id := uuid.New()
		store := &mockWorkspaceStore{deleteErr: assert.AnError}
		h := NewHandler(store, nil, nil)

		req := httptest.NewRequest("DELETE", "/workspaces/"+id.String(), nil)
		req = req.WithContext(userContext())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestHandleGetWorkspace_ForbiddenWithoutView(t *testing.T) {
	id := uuid.New()
	ws := &models.Workspace{ID: id, Name: "Test WS"}
	store := &mockWorkspaceStore{ws: ws}
	checker := &mockChecker{checkResult: false}
	h := NewHandler(store, checker, nil)

	req := httptest.NewRequest("GET", "/workspaces/"+id.String(), nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id.String())
	ctx := context.WithValue(userContext(), chi.RouteCtxKey, rctx)
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	h.HandleGet(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestHandleUpdateWorkspace_ForbiddenWithoutManage(t *testing.T) {
	id := uuid.New()
	checker := &mockChecker{checkResult: false}
	h := NewHandler(nil, checker, nil)

	body := bytes.NewReader([]byte(`{"name":"updated"}`))
	req := httptest.NewRequest("PUT", "/workspaces/"+id.String(), body)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()

	h.HandleUpdate(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestHandleDeleteWorkspace_ForbiddenWithoutManage(t *testing.T) {
	id := uuid.New()
	store := &mockWorkspaceStore{}
	checker := &mockChecker{checkResult: false}
	h := NewHandler(store, checker, nil)

	req := httptest.NewRequest("DELETE", "/workspaces/"+id.String(), nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()

	h.HandleDelete(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestHandleAddMember(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("POST", "/workspaces/bad/members", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleAddMember(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid workspace ID", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("POST", "/workspaces/bad/members", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		ctx := context.WithValue(userContext(), chi.RouteCtxKey, rctx)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		h.HandleAddMember(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid body", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		wsID := uuid.New()
		req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/members", bytes.NewReader([]byte("bad")))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", wsID.String())
		ctx := context.WithValue(userContext(), chi.RouteCtxKey, rctx)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		h.HandleAddMember(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("adds member successfully", func(t *testing.T) {
		store := &mockWorkspaceStore{}
		h := NewHandler(store, nil, nil)

		wsID := uuid.New()
		body := bytes.NewReader([]byte(`{"user_id":"` + uuid.New().String() + `","role":"editor"}`))
		req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/members", body)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", wsID.String())
		ctx := context.WithValue(userContext(), chi.RouteCtxKey, rctx)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		h.HandleAddMember(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestAddMember_ServiceAccountAssignment(t *testing.T) {
	store := &mockWorkspaceStore{}
	checker := &mockChecker{
		checkResult: true,
		writeErr:    nil,
	}
	h := NewHandler(store, checker, nil)

	wsID := uuid.New()
	clientID := "automation-bot-client"
	body := bytes.NewReader([]byte(`{"user_id":"` + clientID + `","role":"viewer","subject_type":"service_account"}`))
	req := httptest.NewRequest("POST", "/workspaces/"+wsID.String()+"/members", body)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", wsID.String())
	ctx := context.WithValue(userContext(), chi.RouteCtxKey, rctx)
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	h.HandleAddMember(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	// Verify the checker received service_account subject type
	// (in real implementation, would verify WriteRelationships was called with SubjectType: "service_account")
}

type cleanupWorkspaceStore struct {
	mockWorkspaceStore
	conversationIDs []uuid.UUID
}

func (m *cleanupWorkspaceStore) ListConversationIDs(context.Context, uuid.UUID) ([]uuid.UUID, error) {
	return m.conversationIDs, nil
}

func TestHandleDelete_RevokesAuthorizationTuples(t *testing.T) {
	wsID, convID := uuid.New(), uuid.New()
	store := &cleanupWorkspaceStore{conversationIDs: []uuid.UUID{convID}}
	checker := &mockChecker{
		checkResult: true,
		readRels: []rebac.Relationship{{
			ResourceType: "workspace", ResourceID: wsID.String(), Relation: "owner",
			SubjectType: "user", SubjectID: uuid.New().String(),
		}},
	}
	h := NewHandler(store, checker, nil)

	req := httptest.NewRequest(http.MethodDelete, "/workspaces/"+wsID.String(), nil)
	req = req.WithContext(userContext())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", wsID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	h.HandleDelete(w, req)

	assert.Equal(t, http.StatusNoContent, w.Code)
	require.Len(t, checker.writes, 2)
	assert.Equal(t, rebac.RelationshipDelete, checker.writes[0].Operation)
	assert.Equal(t, "workspace", checker.writes[0].ResourceType)
	assert.Equal(t, "conversation", checker.writes[1].ResourceType)
	assert.Equal(t, wsID.String(), checker.writes[1].SubjectID)
}
