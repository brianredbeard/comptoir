package saved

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
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockSavedStore struct {
	queries map[uuid.UUID]*models.SavedQuery
}

func (m *mockSavedStore) Create(ctx context.Context, query *models.SavedQuery) error {
	if m.queries == nil {
		m.queries = make(map[uuid.UUID]*models.SavedQuery)
	}
	query.ID = uuid.New()
	m.queries[query.ID] = query
	return nil
}

func (m *mockSavedStore) ListByUser(ctx context.Context, userID uuid.UUID) ([]*models.SavedQuery, error) {
	var result []*models.SavedQuery
	for _, q := range m.queries {
		if q.UserID == userID {
			result = append(result, q)
		}
	}
	return result, nil
}

func (m *mockSavedStore) ListPinnedByUser(ctx context.Context, userID uuid.UUID) ([]*models.SavedQuery, error) {
	var result []*models.SavedQuery
	for _, q := range m.queries {
		if q.UserID == userID && q.IsPinned {
			result = append(result, q)
		}
	}
	return result, nil
}

func (m *mockSavedStore) Update(ctx context.Context, id, userID uuid.UUID, name string, isPinned bool) error {
	if q, ok := m.queries[id]; ok && q.UserID == userID {
		q.Name = name
		q.IsPinned = isPinned
	}
	return nil
}

func (m *mockSavedStore) Delete(ctx context.Context, id, userID uuid.UUID) error {
	for qid, q := range m.queries {
		if qid == id && q.UserID == userID {
			delete(m.queries, qid)
			return nil
		}
	}
	return nil
}

func authContext() context.Context {
	return auth.WithUser(context.Background(), &models.User{
		ID:          uuid.New(),
		Email:       "test@example.com",
		DisplayName: "Test User",
	})
}

func TestHandler_Create(t *testing.T) {
	store := &mockSavedStore{}
	handler := NewHandler(store)

	reqBody := CreateSavedQueryRequest{
		Name:    "Test Query",
		Content: "Test content",
	}
	body, _ := json.Marshal(reqBody)

	req := httptest.NewRequest(http.MethodPost, "/saved-queries", bytes.NewReader(body))
	req = req.WithContext(authContext())

	rr := httptest.NewRecorder()
	handler.HandleCreate(rr, req)

	assert.Equal(t, http.StatusCreated, rr.Code)

	var resp struct {
		Query *models.SavedQuery `json:"query"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, "Test Query", resp.Query.Name)
}

func TestHandler_List(t *testing.T) {
	store := &mockSavedStore{}
	handler := NewHandler(store)

	userID := uuid.New()
	query := &models.SavedQuery{
		UserID:  userID,
		Name:    "Saved",
		Content: "Content",
	}
	store.Create(context.Background(), query)

	req := httptest.NewRequest(http.MethodGet, "/saved-queries", nil)
	ctx := auth.WithUser(context.Background(), &models.User{ID: userID})

	rr := httptest.NewRecorder()
	handler.HandleList(rr, req.WithContext(ctx))

	assert.Equal(t, http.StatusOK, rr.Code)

	var resp struct {
		Queries []*models.SavedQuery `json:"queries"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Len(t, resp.Queries, 1)
}

func TestHandler_Update(t *testing.T) {
	store := &mockSavedStore{
		queries: make(map[uuid.UUID]*models.SavedQuery),
	}
	queryID := uuid.New()
	userID := uuid.New()
	store.queries[queryID] = &models.SavedQuery{
		ID:       queryID,
		UserID:   userID,
		Name:     "Old Name",
		IsPinned: false,
	}

	handler := NewHandler(store)

	reqBody := UpdateSavedQueryRequest{
		Name:     "New Name",
		IsPinned: true,
	}
	body, _ := json.Marshal(reqBody)

	req := httptest.NewRequest(http.MethodPatch, "/saved-queries/"+queryID.String(), bytes.NewReader(body))
	ctx := auth.WithUser(context.Background(), &models.User{ID: userID})

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", queryID.String())
	req = req.WithContext(context.WithValue(ctx, chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandleUpdate(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, "New Name", store.queries[queryID].Name)
	assert.True(t, store.queries[queryID].IsPinned)
}

func TestHandler_Delete(t *testing.T) {
	store := &mockSavedStore{
		queries: make(map[uuid.UUID]*models.SavedQuery),
	}
	queryID := uuid.New()
	userID := uuid.New()
	store.queries[queryID] = &models.SavedQuery{
		ID:     queryID,
		UserID: userID,
	}

	handler := NewHandler(store)

	req := httptest.NewRequest(http.MethodDelete, "/saved-queries/"+queryID.String(), nil)
	ctx := auth.WithUser(context.Background(), &models.User{ID: userID})

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", queryID.String())
	req = req.WithContext(context.WithValue(ctx, chi.RouteCtxKey, rctx))

	rr := httptest.NewRecorder()
	handler.HandleDelete(rr, req)

	assert.Equal(t, http.StatusNoContent, rr.Code)
	assert.Len(t, store.queries, 0)
}
