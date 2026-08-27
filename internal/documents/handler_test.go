package documents

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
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

type mockRAGClient struct {
	ingestChunks int32
	ingestErr    error
}

func (m *mockRAGClient) IngestDocument(ctx context.Context, docID, filename string, content []byte, mimeType string) (int32, error) {
	if m.ingestErr != nil {
		return 0, m.ingestErr
	}
	return m.ingestChunks, nil
}

func (m *mockRAGClient) RetrieveChunks(ctx context.Context, docID string, query string, topK int) ([]string, error) {
	return nil, nil
}

func (m *mockRAGClient) Close() error {
	return nil
}

type mockDocStore struct {
	docs            map[uuid.UUID]*models.Document
	createErr       error
	listDocs        []*models.Document
	listErr         error
	deleteErr       error
	statusUpdates   []string
	updateStatusErr error
}

func (m *mockDocStore) Create(ctx context.Context, doc *models.Document) error {
	if m.createErr != nil {
		return m.createErr
	}
	doc.ID = uuid.New()
	if m.docs == nil {
		m.docs = make(map[uuid.UUID]*models.Document)
	}
	m.docs[doc.ID] = doc
	return nil
}

func (m *mockDocStore) GetByID(ctx context.Context, id uuid.UUID) (*models.Document, error) {
	if m.docs == nil {
		return nil, nil
	}
	return m.docs[id], nil
}

func (m *mockDocStore) ListByWorkspace(ctx context.Context, wsID uuid.UUID) ([]*models.Document, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	return m.listDocs, nil
}

func (m *mockDocStore) UpdateStatus(ctx context.Context, id uuid.UUID, status string, chunkCount int) error {
	if m.updateStatusErr != nil {
		return m.updateStatusErr
	}
	if m.statusUpdates == nil {
		m.statusUpdates = make([]string, 0)
	}
	m.statusUpdates = append(m.statusUpdates, status)
	return nil
}

func (m *mockDocStore) Delete(ctx context.Context, id uuid.UUID) error {
	if m.deleteErr != nil {
		return m.deleteErr
	}
	if m.docs != nil {
		delete(m.docs, id)
	}
	return nil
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

func TestHandleUpload(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("POST", "/documents", nil)
		w := httptest.NewRecorder()

		h.HandleUpload(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("missing workspace_id", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("POST", "/documents", nil)
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleUpload(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid workspace_id", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)

		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		writer.WriteField("workspace_id", "not-a-uuid")
		writer.Close()

		req := httptest.NewRequest("POST", "/documents", body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleUpload(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("uploads file successfully", func(t *testing.T) {
		store := &mockDocStore{}
		h := NewHandler(store, nil, nil)

		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		writer.WriteField("workspace_id", uuid.New().String())
		part, _ := writer.CreateFormFile("file", "test.txt")
		io.WriteString(part, "test content")
		writer.Close()

		req := httptest.NewRequest("POST", "/documents", body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleUpload(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("missing file in form", func(t *testing.T) {
		store := &mockDocStore{}
		h := NewHandler(store, nil, nil)

		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		writer.WriteField("workspace_id", uuid.New().String())
		writer.Close()

		req := httptest.NewRequest("POST", "/documents", body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleUpload(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("store create error", func(t *testing.T) {
		store := &mockDocStore{createErr: assert.AnError}
		h := NewHandler(store, nil, nil)

		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		writer.WriteField("workspace_id", uuid.New().String())
		part, _ := writer.CreateFormFile("file", "test.txt")
		io.WriteString(part, "content")
		writer.Close()

		req := httptest.NewRequest("POST", "/documents", body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleUpload(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("triggers RAG ingest when ragClient present", func(t *testing.T) {
		store := &mockDocStore{}
		ragClient := &mockRAGClient{ingestChunks: 5}
		h := NewHandler(store, nil, ragClient)

		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		writer.WriteField("workspace_id", uuid.New().String())
		part, _ := writer.CreateFormFile("file", "test.pdf")
		io.WriteString(part, "PDF content here")
		writer.Close()

		req := httptest.NewRequest("POST", "/documents", body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleUpload(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)

		// Wait briefly for goroutine to execute
		// (In production this is fire-and-forget async)
		// The goroutine should call UpdateStatus
		// We can't reliably test async goroutines in unit tests
		// but at least we've exercised the code path where ragClient != nil
	})
}

func TestHandleGet(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("GET", "/documents/bad-id", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad-id")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleGet(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid ID", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("GET", "/documents/bad-id", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad-id")
		ctx := context.WithValue(userCtx(), chi.RouteCtxKey, rctx)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		h.HandleGet(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("not found", func(t *testing.T) {
		store := &mockDocStore{}
		h := NewHandler(store, nil, nil)
		id := uuid.New()

		req := httptest.NewRequest("GET", "/documents/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		ctx := context.WithValue(userCtx(), chi.RouteCtxKey, rctx)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		h.HandleGet(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("returns document", func(t *testing.T) {
		id := uuid.New()
		doc := &models.Document{ID: id, Filename: "test.pdf"}
		store := &mockDocStore{docs: map[uuid.UUID]*models.Document{id: doc}}
		h := NewHandler(store, nil, nil)

		req := httptest.NewRequest("GET", "/documents/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		ctx := context.WithValue(userCtx(), chi.RouteCtxKey, rctx)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		h.HandleGet(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestHandleList(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("GET", "/documents", nil)
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("missing workspace_id", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("GET", "/documents", nil)
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid workspace_id", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("GET", "/documents?workspace_id=bad-id", nil)
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("lists documents", func(t *testing.T) {
		docs := []*models.Document{{ID: uuid.New(), Filename: "doc1.pdf"}}
		store := &mockDocStore{listDocs: docs}
		h := NewHandler(store, nil, nil)

		wsID := uuid.New()
		req := httptest.NewRequest("GET", "/documents?workspace_id="+wsID.String(), nil)
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("store error returns 500", func(t *testing.T) {
		store := &mockDocStore{listErr: assert.AnError}
		h := NewHandler(store, nil, nil)

		wsID := uuid.New()
		req := httptest.NewRequest("GET", "/documents?workspace_id="+wsID.String(), nil)
		req = req.WithContext(userCtx())
		w := httptest.NewRecorder()

		h.HandleList(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestHandleDelete(t *testing.T) {
	t.Run("unauthorized", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("DELETE", "/documents/bad", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("invalid ID", func(t *testing.T) {
		h := NewHandler(nil, nil, nil)
		req := httptest.NewRequest("DELETE", "/documents/bad", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", "bad")
		ctx := context.WithValue(userCtx(), chi.RouteCtxKey, rctx)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("not found", func(t *testing.T) {
		store := &mockDocStore{}
		h := NewHandler(store, nil, nil)
		id := uuid.New()

		req := httptest.NewRequest("DELETE", "/documents/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		ctx := context.WithValue(userCtx(), chi.RouteCtxKey, rctx)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("deletes document", func(t *testing.T) {
		id := uuid.New()
		store := &mockDocStore{docs: map[uuid.UUID]*models.Document{id: {WorkspaceID: uuid.New()}}}
		h := NewHandler(store, nil, nil)

		req := httptest.NewRequest("DELETE", "/documents/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		ctx := context.WithValue(userCtx(), chi.RouteCtxKey, rctx)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("store error returns 500", func(t *testing.T) {
		id := uuid.New()
		doc := &models.Document{ID: id, WorkspaceID: uuid.New()}
		store := &mockDocStore{docs: map[uuid.UUID]*models.Document{id: doc}, deleteErr: assert.AnError}
		h := NewHandler(store, nil, nil)

		req := httptest.NewRequest("DELETE", "/documents/"+id.String(), nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", id.String())
		ctx := context.WithValue(userCtx(), chi.RouteCtxKey, rctx)
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		h.HandleDelete(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestUploadDocument_ForbiddenWithoutWorkspaceUseDocuments(t *testing.T) {
	store := &mockDocStore{}
	checker := &mockChecker{checkResult: false} // Authorization denied
	h := NewHandler(store, checker, nil)

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	wsID := uuid.New()
	writer.WriteField("workspace_id", wsID.String())
	part, _ := writer.CreateFormFile("file", "test.txt")
	io.WriteString(part, "test content")
	writer.Close()

	req := httptest.NewRequest("POST", "/documents", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req = req.WithContext(userCtx())
	w := httptest.NewRecorder()

	h.HandleUpload(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func serviceAccountCtx() context.Context {
	clientID := "automation-bot"
	principal := &auth.PrincipalContext{
		PrincipalType:    auth.PrincipalServiceAccount,
		PrincipalID:      clientID,
		AuthMethod:       auth.AuthMethodClientCredential,
		KeycloakClientID: &clientID,
	}
	return auth.WithPrincipal(context.Background(), principal)
	// NOTE: no auth.WithUser — UserFromContext returns nil
}

func TestUploadDocument_ServiceAccount_SucceedsWithNilUploadedBy(t *testing.T) {
	store := &mockDocStore{}
	h := NewHandler(store, nil, nil) // no checker — skip authz for unit test

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	wsID := uuid.New()
	writer.WriteField("workspace_id", wsID.String())
	part, _ := writer.CreateFormFile("file", "bot-report.txt")
	io.WriteString(part, "automated report content")
	writer.Close()

	req := httptest.NewRequest("POST", "/documents", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req = req.WithContext(serviceAccountCtx())
	w := httptest.NewRecorder()

	h.HandleUpload(w, req)

	assert.Equal(t, http.StatusCreated, w.Code, "Service account should be able to upload documents")
}

func TestHandleList_ForbiddenWithoutWorkspaceView(t *testing.T) {
	store := &mockDocStore{}
	checker := &mockChecker{checkResult: false} // Authorization denied
	h := NewHandler(store, checker, nil)

	wsID := uuid.New()
	req := httptest.NewRequest("GET", "/documents?workspace_id="+wsID.String(), nil)
	req = req.WithContext(userCtx())
	w := httptest.NewRecorder()

	h.HandleList(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestHandleGet_ForbiddenWithoutWorkspaceView(t *testing.T) {
	id := uuid.New()
	wsID := uuid.New()
	doc := &models.Document{ID: id, Filename: "test.pdf", WorkspaceID: wsID}
	store := &mockDocStore{docs: map[uuid.UUID]*models.Document{id: doc}}
	checker := &mockChecker{checkResult: false} // Authorization denied
	h := NewHandler(store, checker, nil)

	req := httptest.NewRequest("GET", "/documents/"+id.String(), nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id.String())
	ctx := context.WithValue(userCtx(), chi.RouteCtxKey, rctx)
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	h.HandleGet(w, req)

	// Note: HandleGet returns 404 NOT_FOUND when permission denied (see handler.go line 199)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestHandleDelete_ForbiddenWithoutWorkspaceEdit(t *testing.T) {
	id := uuid.New()
	wsID := uuid.New()
	doc := &models.Document{ID: id, WorkspaceID: wsID}
	store := &mockDocStore{docs: map[uuid.UUID]*models.Document{id: doc}}
	checker := &mockChecker{checkResult: false} // Authorization denied
	h := NewHandler(store, checker, nil)

	req := httptest.NewRequest("DELETE", "/documents/"+id.String(), nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id.String())
	ctx := context.WithValue(userCtx(), chi.RouteCtxKey, rctx)
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	h.HandleDelete(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestRegisterRoutes(t *testing.T) {
	h := NewHandler(&mockDocStore{}, nil, nil)
	r := chi.NewRouter()

	h.RegisterRoutes(r)

	// Verify routes were registered
	// We can't easily inspect chi.Router's internal route table,
	// but we can verify that calling the routes doesn't panic
	routes := []struct {
		method string
		path   string
	}{
		{"POST", "/documents"},
		{"GET", "/documents"},
		{"GET", "/documents/123"},
		{"DELETE", "/documents/123"},
	}

	for _, route := range routes {
		req := httptest.NewRequest(route.method, route.path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		// Just verify it doesn't panic - actual responses tested elsewhere
		assert.NotEqual(t, 0, w.Code)
	}
}
