package collab

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
)

func TestPrimaryRole(t *testing.T) {
	assert.Equal(t, "owner", primaryRole([]string{"owner", "admin"}))
	assert.Equal(t, "admin", primaryRole([]string{"admin", "editor"}))
	assert.Equal(t, "editor", primaryRole([]string{"editor", "viewer"}))
	assert.Equal(t, "viewer", primaryRole([]string{"viewer"}))
	assert.Equal(t, "", primaryRole([]string{}))
	assert.Equal(t, "", primaryRole([]string{"unknown"}))
}

func TestSortMembersByRole(t *testing.T) {
	members := []WorkspaceMember{
		{Role: "viewer"},
		{Role: "owner"},
		{Role: "editor"},
		{Role: "admin"},
	}

	sortMembersByRole(members)

	assert.Equal(t, "owner", members[0].Role)
	assert.Equal(t, "admin", members[1].Role)
	assert.Equal(t, "editor", members[2].Role)
	assert.Equal(t, "viewer", members[3].Role)
}

func TestHandleListMembers(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("GET", "/workspaces/"+uuid.New().String()+"/members", nil)
		w := httptest.NewRecorder()

		h.HandleListMembers(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("forbidden when checker denies", func(t *testing.T) {
		checker := &mockChecker{checkResult: false}
		h := NewHandler(nil, checker, nil)

		wsID := uuid.New()
		req := httptest.NewRequest("GET", "/workspaces/"+wsID.String()+"/members", nil)
		req = req.WithContext(userContext())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", wsID.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleListMembers(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("returns members when checker is nil", func(t *testing.T) {
		ownerID := uuid.New()
		ws := &models.Workspace{ID: uuid.New(), OwnerID: &ownerID, Name: "Test"}
		store := &mockWorkspaceStore{ws: ws}
		h := NewHandler(store, nil, nil)

		req := httptest.NewRequest("GET", "/workspaces/"+ws.ID.String()+"/members", nil)
		req = req.WithContext(userContext())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", ws.ID.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleListMembers(w, req)

		// Without checker, returns owner only (graceful degradation)
		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestHandleRemoveMember(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("DELETE", "/workspaces/"+uuid.New().String()+"/members/"+uuid.New().String(), nil)
		w := httptest.NewRecorder()

		h.HandleRemoveMember(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("removes member successfully when checker is nil", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		wsID := uuid.New()
		userID := uuid.New()

		req := httptest.NewRequest("DELETE", "/workspaces/"+wsID.String()+"/members/"+userID.String(), nil)
		req = req.WithContext(userContext())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", wsID.String())
		rctx.URLParams.Add("userId", userID.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleRemoveMember(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("forbidden when checker denies", func(t *testing.T) {
		checker := &mockChecker{checkResult: false}
		h := NewHandler(nil, checker, nil)

		wsID := uuid.New()
		userID := uuid.New()
		req := httptest.NewRequest("DELETE", "/workspaces/"+wsID.String()+"/members/"+userID.String(), nil)
		req = req.WithContext(userContext())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", wsID.String())
		rctx.URLParams.Add("userId", userID.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleRemoveMember(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	// TM-024: a failed SpiceDB delete must not report success (the member could
	// silently retain access).
	t.Run("does not report success when the relationship delete fails", func(t *testing.T) {
		checker := &mockChecker{checkResult: true, writeErr: errors.New("spicedb unavailable")}
		h := NewHandler(nil, checker, nil)

		wsID := uuid.New()
		userID := uuid.New()
		req := httptest.NewRequest("DELETE", "/workspaces/"+wsID.String()+"/members/"+userID.String(), nil)
		req = req.WithContext(userContext())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", wsID.String())
		rctx.URLParams.Add("userId", userID.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleRemoveMember(w, req)

		assert.Equal(t, http.StatusServiceUnavailable, w.Code)
		assert.NotEqual(t, http.StatusNoContent, w.Code)
	})
}

func TestRegisterRoutes(t *testing.T) {
	h := NewHandler(&mockWorkspaceStore{}, nil, nil)
	r := chi.NewRouter()

	h.RegisterRoutes(r, nil)

	routes := []struct {
		method string
		path   string
	}{
		{"POST", "/workspaces"},
		{"GET", "/workspaces"},
		{"GET", "/workspaces/123"},
		{"DELETE", "/workspaces/123"},
		{"PUT", "/workspaces/123"},
	}

	for _, route := range routes {
		req := httptest.NewRequest(route.method, route.path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		assert.NotEqual(t, 0, w.Code)
	}
}
