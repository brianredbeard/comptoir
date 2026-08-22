package chat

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

// --- Mock implementations ---

type mockConvStore struct {
	convs     map[uuid.UUID]*models.Conversation
	listed    []*models.Conversation
	createErr error
	deleteErr error
	forkConv  *models.Conversation
	forkCount int
	forkErr   error
}

func (m *mockConvStore) Create(ctx context.Context, c *models.Conversation) error {
	if m.createErr != nil {
		return m.createErr
	}
	c.ID = uuid.New()
	return nil
}
func (m *mockConvStore) GetByID(ctx context.Context, id uuid.UUID) (*models.Conversation, error) {
	if m.convs != nil {
		return m.convs[id], nil
	}
	return nil, nil
}
func (m *mockConvStore) GetByIDs(ctx context.Context, ids []uuid.UUID) ([]*models.Conversation, error) {
	return nil, nil
}
func (m *mockConvStore) List(ctx context.Context, ownerID uuid.UUID, cursor *uuid.UUID, limit int) ([]*models.Conversation, error) {
	return m.listed, nil
}
func (m *mockConvStore) UpdateModelID(ctx context.Context, id uuid.UUID, modelID string) error {
	return nil
}
func (m *mockConvStore) UpdateTitle(ctx context.Context, id uuid.UUID, title string) error {
	return nil
}
func (m *mockConvStore) Fork(ctx context.Context, src uuid.UUID, owner uuid.UUID, from *uuid.UUID) (*models.Conversation, int, error) {
	if m.forkErr != nil {
		return nil, 0, m.forkErr
	}
	return m.forkConv, m.forkCount, nil
}
func (m *mockConvStore) SetWorkspace(ctx context.Context, cid uuid.UUID, wsid *uuid.UUID) error {
	return nil
}
func (m *mockConvStore) DeleteByID(ctx context.Context, id uuid.UUID) error {
	return m.deleteErr
}

type mockCheckerChat struct {
	allowed bool
	err     error
	ids     []string
}

func (m *mockCheckerChat) Check(ctx context.Context, req rebac.CheckRequest) (bool, error) {
	return m.allowed, m.err
}
func (m *mockCheckerChat) LookupResources(ctx context.Context, req rebac.LookupRequest) (*rebac.LookupResult, error) {
	return &rebac.LookupResult{ResourceIDs: m.ids}, nil
}
func (m *mockCheckerChat) LookupSubjects(ctx context.Context, req rebac.LookupRequest) ([]string, error) {
	return nil, nil
}
func (m *mockCheckerChat) WriteRelationships(ctx context.Context, updates []rebac.RelationshipUpdate) error {
	return nil
}
func (m *mockCheckerChat) ReadRelationships(ctx context.Context, req rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

func (m *mockCheckerChat) CheckBulk(_ context.Context, _ []rebac.CheckRequest) ([]bool, error) {
	return nil, nil
}

func chatUserCtx() context.Context {
	return auth.WithUser(context.Background(), &models.User{
		ID:    uuid.New(),
		Email: "test@example.com",
	})
}

// --- Handler Tests ---

func TestHandleCreate_Full(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, newMockChecker(), nil)
		req := httptest.NewRequest("POST", "/conversations", nil)
		w := httptest.NewRecorder()
		h.HandleCreate(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid body", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, newMockChecker(), nil)
		req := httptest.NewRequest("POST", "/conversations", bytes.NewReader([]byte("bad")))
		req = req.WithContext(chatUserCtx())
		w := httptest.NewRecorder()
		h.HandleCreate(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("creates conversation", func(t *testing.T) {
		store := &mockConvStore{}
		h := NewHandler(store, nil, newMockChecker(), nil)
		body, _ := json.Marshal(CreateConversationRequest{Title: "Test", ModelID: "openai/gpt-4"})
		req := httptest.NewRequest("POST", "/conversations", bytes.NewReader(body))
		req = req.WithContext(chatUserCtx())
		w := httptest.NewRecorder()
		h.HandleCreate(w, req)
		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("store error", func(t *testing.T) {
		store := &mockConvStore{createErr: assert.AnError}
		h := NewHandler(store, nil, newMockChecker(), nil)
		body, _ := json.Marshal(CreateConversationRequest{Title: "Test", ModelID: "gpt-4"})
		req := httptest.NewRequest("POST", "/conversations", bytes.NewReader(body))
		req = req.WithContext(chatUserCtx())
		w := httptest.NewRecorder()
		h.HandleCreate(w, req)
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestHandleGet_Full(t *testing.T) {
	t.Run("invalid ID", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, newMockChecker(), nil)
		req := httptest.NewRequest("GET", "/conversations/bad", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(chatUserCtx(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleGet(w, req)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("not found", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, &mockCheckerChat{allowed: true}, nil)
		id := uuid.New()
		req := httptest.NewRequest("GET", "/conversations/"+id.String(), nil)
		req = req.WithContext(chatUserCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleGet(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("returns conversation", func(t *testing.T) {
		id := uuid.New()
		conv := &models.Conversation{ID: id, Title: "Test", ModelID: "gpt-4"}
		store := &mockConvStore{convs: map[uuid.UUID]*models.Conversation{id: conv}}
		h := NewHandler(store, nil, &mockCheckerChat{allowed: true}, nil)
		req := httptest.NewRequest("GET", "/conversations/"+id.String(), nil)
		req = req.WithContext(chatUserCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleGet(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestHandleList_Full(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, newMockChecker(), nil)
		req := httptest.NewRequest("GET", "/conversations", nil)
		w := httptest.NewRecorder()
		h.HandleList(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("lists conversations", func(t *testing.T) {
		convs := []*models.Conversation{{ID: uuid.New(), Title: "Test"}}
		store := &mockConvStore{listed: convs}
		h := NewHandler(store, nil, newMockChecker(), nil)
		req := httptest.NewRequest("GET", "/conversations", nil)
		req = req.WithContext(chatUserCtx())
		w := httptest.NewRecorder()
		h.HandleList(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestHandleDelete_Full(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, newMockChecker(), nil)
		req := httptest.NewRequest("DELETE", "/conversations/"+uuid.New().String(), nil)
		w := httptest.NewRecorder()
		h.HandleDelete(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("deletes conversation", func(t *testing.T) {
		id := uuid.New()
		conv := &models.Conversation{ID: id}
		store := &mockConvStore{convs: map[uuid.UUID]*models.Conversation{id: conv}}
		checker := &mockCheckerChat{allowed: true}
		h := NewHandler(store, nil, checker, nil)
		req := httptest.NewRequest("DELETE", "/conversations/"+id.String(), nil)
		req = req.WithContext(chatUserCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleDelete(w, req)
		assert.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("forbidden", func(t *testing.T) {
		id := uuid.New()
		checker := &mockCheckerChat{allowed: false}
		h := NewHandler(&mockConvStore{}, nil, checker, nil)
		req := httptest.NewRequest("DELETE", "/conversations/"+id.String(), nil)
		req = req.WithContext(chatUserCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleDelete(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})
}

func TestHandleUpdateModel(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(&mockConvStore{}, nil, newMockChecker(), nil)
		req := httptest.NewRequest("PUT", "/conversations/"+uuid.New().String()+"/model", nil)
		w := httptest.NewRecorder()
		h.HandleUpdateModel(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("updates model", func(t *testing.T) {
		id := uuid.New()
		conv := &models.Conversation{ID: id}
		store := &mockConvStore{convs: map[uuid.UUID]*models.Conversation{id: conv}}
		checker := &mockCheckerChat{allowed: true}
		h := NewHandler(store, nil, checker, nil)
		body, _ := json.Marshal(map[string]string{"model_id": "anthropic/claude-3"})
		req := httptest.NewRequest("PUT", "/conversations/"+id.String()+"/model", bytes.NewReader(body))
		req = req.WithContext(chatUserCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleUpdateModel(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("forbidden without edit permission", func(t *testing.T) {
		id := uuid.New()
		conv := &models.Conversation{ID: id, ModelID: "original"}
		store := &mockConvStore{convs: map[uuid.UUID]*models.Conversation{id: conv}}
		checker := &mockCheckerChat{allowed: false}
		h := NewHandler(store, nil, checker, nil)
		body, _ := json.Marshal(map[string]string{"model_id": "anthropic/claude-3"})
		req := httptest.NewRequest("PUT", "/conversations/"+id.String()+"/model", bytes.NewReader(body))
		req = req.WithContext(chatUserCtx())
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleUpdateModel(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code, "must not allow editing another user's conversation")
		assert.Equal(t, "original", store.convs[id].ModelID, "model must be unchanged on denial")
	})
}
