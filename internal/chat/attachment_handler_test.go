package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAttachmentHandler_Upload(t *testing.T) {
	tmpDir := t.TempDir()
	store := &mockAttachmentStore{atts: make(map[uuid.UUID]*models.Attachment)}
	// Use a mock checker that always allows (for test isolation)
	checker := newMockChecker()
	handler := NewAttachmentHandler(store, checker, tmpDir)

	user := &models.User{
		ID:          uuid.New(),
		Email:       "test@example.com",
		DisplayName: "Test User",
	}

	t.Run("uploads file successfully", func(t *testing.T) {
		convID := uuid.New()
		body, contentType := createMultipartFile(t, "test.txt", "text/plain", []byte("file content"))

		req := httptest.NewRequest("POST", "/api/v1/conversations/"+convID.String()+"/attachments", body)
		req.Header.Set("Content-Type", contentType)
		req = req.WithContext(auth.WithUser(context.Background(), user))

		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", convID.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

		w := httptest.NewRecorder()
		handler.HandleUpload(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)

		var result struct {
			models.Attachment
			URL string `json:"url"`
		}
		require.NoError(t, json.NewDecoder(w.Body).Decode(&result))
		assert.Equal(t, "test.txt", result.Filename)
		// MIME type will be application/octet-stream until Task 5 adds detection
		assert.NotEmpty(t, result.MimeType)
		assert.Equal(t, int64(12), result.SizeBytes)
		assert.NotEmpty(t, result.StoragePath)
		assert.Contains(t, result.URL, "/api/v1/conversations/"+convID.String()+"/attachments/"+result.ID.String()+"/download")

		// Verify file was actually written
		assert.FileExists(t, filepath.Join(tmpDir, result.StoragePath))
	})

	t.Run("rejects missing file", func(t *testing.T) {
		convID := uuid.New()
		req := httptest.NewRequest("POST", "/api/v1/conversations/"+convID.String()+"/attachments", bytes.NewReader([]byte{}))
		req.Header.Set("Content-Type", "multipart/form-data")
		req = req.WithContext(auth.WithUser(context.Background(), user))

		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", convID.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

		w := httptest.NewRecorder()
		handler.HandleUpload(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("rejects unauthenticated request", func(t *testing.T) {
		convID := uuid.New()
		body, contentType := createMultipartFile(t, "test.txt", "text/plain", []byte("content"))

		req := httptest.NewRequest("POST", "/api/v1/conversations/"+convID.String()+"/attachments", body)
		req.Header.Set("Content-Type", contentType)

		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", convID.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

		w := httptest.NewRecorder()
		handler.HandleUpload(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})
}

func TestAttachmentHandler_List(t *testing.T) {
	store := &mockAttachmentStore{atts: make(map[uuid.UUID]*models.Attachment)}
	checker := newMockChecker()
	handler := NewAttachmentHandler(store, checker, "")

	convID := uuid.New()
	att1 := &models.Attachment{ID: uuid.New(), ConversationID: convID, Filename: "file1.txt"}
	att2 := &models.Attachment{ID: uuid.New(), ConversationID: convID, Filename: "file2.txt"}
	store.atts[att1.ID] = att1
	store.atts[att2.ID] = att2
	store.pending = []*models.Attachment{att1, att2}

	user := &models.User{ID: uuid.New()}

	req := httptest.NewRequest("GET", "/api/v1/conversations/"+convID.String()+"/attachments", nil)
	req = req.WithContext(auth.WithUser(context.Background(), user))

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", convID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleList(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	atts := resp["attachments"].([]interface{})
	assert.Len(t, atts, 2)
}

func TestAttachmentHandler_Delete(t *testing.T) {
	tmpDir := t.TempDir()
	convID := uuid.New()
	attID := uuid.New()

	storagePath := filepath.Join(convID.String(), attID.String(), "test.txt")
	testFile := filepath.Join(tmpDir, storagePath)
	require.NoError(t, os.MkdirAll(filepath.Dir(testFile), 0755))
	require.NoError(t, os.WriteFile(testFile, []byte("content"), 0644))

	store := &mockAttachmentStore{
		atts: map[uuid.UUID]*models.Attachment{
			attID: {
				ID:             attID,
				ConversationID: convID,
				StoragePath:    storagePath,
			},
		},
	}
	checker := newMockChecker()
	handler := NewAttachmentHandler(store, checker, tmpDir)

	user := &models.User{ID: uuid.New()}

	req := httptest.NewRequest("DELETE", "/api/v1/conversations/"+convID.String()+"/attachments/"+attID.String(), nil)
	req = req.WithContext(auth.WithUser(context.Background(), user))

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", convID.String())
	rctx.URLParams.Add("attachmentId", attID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleDelete(w, req)

	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.True(t, store.deleted)
	// File should be removed from disk
	assert.NoFileExists(t, testFile)
}

func TestAttachmentRoutes_DenyUnrelatedUser(t *testing.T) {
	convID, attID := uuid.New(), uuid.New()
	secret := "private extracted text"
	user := &models.User{ID: uuid.New()}

	for _, tc := range []struct{ method, path string }{
		{"GET", "/conversations/" + convID.String() + "/attachments"},
		{"GET", "/conversations/" + convID.String() + "/attachments/" + attID.String() + "/download"},
		{"PATCH", "/conversations/" + convID.String() + "/attachments/" + attID.String() + "/mode"},
		{"DELETE", "/conversations/" + convID.String() + "/attachments/" + attID.String()},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			att := &models.Attachment{ID: attID, ConversationID: convID, ExtractedContent: &secret, Mode: "full"}
			store := &mockAttachmentStore{atts: map[uuid.UUID]*models.Attachment{attID: att}, pending: []*models.Attachment{att}}
			handler := NewAttachmentHandler(store, &mockCheckerChat{allowed: false}, t.TempDir())
			router := chi.NewRouter()
			handler.RegisterAttachmentRoutes(router)
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(`{"mode":"rag"}`))
			req = req.WithContext(auth.WithUser(req.Context(), user))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			assert.Equal(t, http.StatusNotFound, w.Code)
			assert.NotContains(t, w.Body.String(), secret)
			assert.False(t, store.deleted)
			assert.Equal(t, "full", att.Mode)
		})
	}
}

type viewOnlyChecker struct{ *mockCheckerChat }

func (c *viewOnlyChecker) Check(_ context.Context, request rebac.CheckRequest) (bool, error) {
	return request.Permission == "view", nil
}

func TestAttachmentRoutes_ReadOnlyUserCanListButCannotModify(t *testing.T) {
	convID, attID := uuid.New(), uuid.New()
	att := &models.Attachment{ID: attID, ConversationID: convID, Mode: "full"}
	store := &mockAttachmentStore{atts: map[uuid.UUID]*models.Attachment{attID: att}, pending: []*models.Attachment{att}}
	handler := NewAttachmentHandler(store, &viewOnlyChecker{&mockCheckerChat{}}, t.TempDir())
	router := chi.NewRouter()
	handler.RegisterAttachmentRoutes(router)
	user := &models.User{ID: uuid.New()}
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/conversations/" + convID.String() + "/attachments", http.StatusOK},
		{"PATCH", "/conversations/" + convID.String() + "/attachments/" + attID.String() + "/mode", http.StatusNotFound},
		{"DELETE", "/conversations/" + convID.String() + "/attachments/" + attID.String(), http.StatusNotFound},
	} {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(`{"mode":"rag"}`))
		req = req.WithContext(auth.WithUser(req.Context(), user))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, tc.status, w.Code, "%s %s", tc.method, tc.path)
	}
	assert.False(t, store.deleted)
	assert.Equal(t, "full", att.Mode)
}

func TestAttachmentDownload_RequiresAccessAndServesOnlyFile(t *testing.T) {
	dir := t.TempDir()
	convID, attID := uuid.New(), uuid.New()
	path := filepath.Join(convID.String(), attID.String(), "private.txt")
	require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, path), []byte("private file"), 0600))
	att := &models.Attachment{ID: attID, ConversationID: convID, StoragePath: path}
	store := &mockAttachmentStore{atts: map[uuid.UUID]*models.Attachment{attID: att}}
	handler := NewAttachmentHandler(store, &mockCheckerChat{allowed: true}, dir)
	router := chi.NewRouter()
	handler.RegisterAttachmentRoutes(router)
	url := "/conversations/" + convID.String() + "/attachments/" + attID.String() + "/download"

	unauthenticated := httptest.NewRecorder()
	router.ServeHTTP(unauthenticated, httptest.NewRequest("GET", url, nil))
	assert.Equal(t, http.StatusUnauthorized, unauthenticated.Code)

	authorized := httptest.NewRecorder()
	req := httptest.NewRequest("GET", url, nil)
	req = req.WithContext(auth.WithUser(req.Context(), &models.User{ID: uuid.New()}))
	router.ServeHTTP(authorized, req)
	assert.Equal(t, http.StatusOK, authorized.Code)
	assert.Equal(t, "private file", authorized.Body.String())
	assert.Equal(t, "private, no-store", authorized.Header().Get("Cache-Control"))
	assert.Equal(t, "attachment", authorized.Header().Get("Content-Disposition"))
}

func TestAttachmentDownload_AllowsSafeImagePreview(t *testing.T) {
	dir := t.TempDir()
	convID, attID := uuid.New(), uuid.New()
	path := filepath.Join(convID.String(), attID.String(), "image.png")
	require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, path), []byte("image bytes"), 0600))
	store := &mockAttachmentStore{atts: map[uuid.UUID]*models.Attachment{
		attID: {ID: attID, ConversationID: convID, StoragePath: path, MimeType: "image/png"},
	}}
	handler := NewAttachmentHandler(store, &mockCheckerChat{allowed: true}, dir)
	router := chi.NewRouter()
	handler.RegisterAttachmentRoutes(router)
	req := httptest.NewRequest("GET", "/conversations/"+convID.String()+"/attachments/"+attID.String()+"/download", nil)
	req = req.WithContext(auth.WithUser(req.Context(), &models.User{ID: uuid.New()}))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "image/png", w.Header().Get("Content-Type"))
	assert.Equal(t, "inline", w.Header().Get("Content-Disposition"))
}

func TestAttachmentDownload_RejectsWrongConversationAndDirectory(t *testing.T) {
	dir := t.TempDir()
	convID, attID := uuid.New(), uuid.New()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "directory"), 0755))
	att := &models.Attachment{ID: attID, ConversationID: uuid.New(), StoragePath: "directory"}
	store := &mockAttachmentStore{atts: map[uuid.UUID]*models.Attachment{attID: att}}
	handler := NewAttachmentHandler(store, &mockCheckerChat{allowed: true}, dir)
	router := chi.NewRouter()
	handler.RegisterAttachmentRoutes(router)
	url := "/conversations/" + convID.String() + "/attachments/" + attID.String() + "/download"
	user := &models.User{ID: uuid.New()}
	request := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", url, nil)
		req = req.WithContext(auth.WithUser(req.Context(), user))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	assert.Equal(t, http.StatusNotFound, request().Code)
	att.ConversationID = convID
	assert.Equal(t, http.StatusNotFound, request().Code)
	att.StoragePath = "../outside.txt"
	assert.Equal(t, http.StatusNotFound, request().Code)
}

// Mock AttachmentStore for testing
type mockAttachmentStore struct {
	atts    map[uuid.UUID]*models.Attachment
	pending []*models.Attachment
	deleted bool
}

func (m *mockAttachmentStore) Create(ctx context.Context, att *models.Attachment) error {
	att.ID = uuid.New()
	m.atts[att.ID] = att
	return nil
}

func (m *mockAttachmentStore) GetByID(ctx context.Context, id uuid.UUID) (*models.Attachment, error) {
	att, ok := m.atts[id]
	if !ok {
		return nil, nil
	}
	return att, nil
}

func (m *mockAttachmentStore) ListByMessage(ctx context.Context, messageID uuid.UUID) ([]*models.Attachment, error) {
	return nil, nil
}

func (m *mockAttachmentStore) ListPending(ctx context.Context, conversationID uuid.UUID) ([]*models.Attachment, error) {
	return m.pending, nil
}

func (m *mockAttachmentStore) LinkToMessage(ctx context.Context, attachmentIDs []uuid.UUID, messageID uuid.UUID) error {
	return nil
}

func (m *mockAttachmentStore) UpdateMode(ctx context.Context, id uuid.UUID, mode string) error {
	if att, ok := m.atts[id]; ok {
		att.Mode = mode
	}
	return nil
}

func (m *mockAttachmentStore) Delete(ctx context.Context, id uuid.UUID) error {
	m.deleted = true
	delete(m.atts, id)
	return nil
}

// Helper to create multipart file upload request
func createMultipartFile(t *testing.T, filename, _ string, content []byte) (*bytes.Buffer, string) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	part, err := writer.CreateFormFile("file", filename)
	require.NoError(t, err)

	_, err = io.Copy(part, bytes.NewReader(content))
	require.NoError(t, err)

	require.NoError(t, writer.Close())
	return body, writer.FormDataContentType()
}
