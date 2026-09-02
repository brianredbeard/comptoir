package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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
		assert.Contains(t, result.URL, "/attachments/")
		assert.Contains(t, result.URL, "/download")
		assert.Equal(t, fmt.Sprintf("/api/v1/conversations/%s/attachments/%s/download", convID, result.ID), result.URL)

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

	t.Run("allows unregistered image formats through (TM-023)", func(t *testing.T) {
		convID := uuid.New()
		// HEIC is a valid image/* type but Go has no built-in decoder
		// Should be allowed through (byte cap still applies)
		heicData := []byte("HEIC_HEADER_PLACEHOLDER_NOT_REAL")
		body, contentType := createMultipartFile(t, "iphone.heic", "image/heic", heicData)

		req := httptest.NewRequest("POST", "/api/v1/conversations/"+convID.String()+"/attachments", body)
		req.Header.Set("Content-Type", contentType)
		req = req.WithContext(auth.WithUser(context.Background(), user))

		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", convID.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

		w := httptest.NewRecorder()
		handler.HandleUpload(w, req)

		// Should NOT be rejected for being an unregistered format
		// It may fail for other reasons (invalid file), but not IMAGE_INVALID
		if w.Code == http.StatusBadRequest {
			var errResp map[string]interface{}
			json.NewDecoder(w.Body).Decode(&errResp)
			if errDetail, ok := errResp["error"].(map[string]interface{}); ok {
				assert.NotEqual(t, "IMAGE_INVALID", errDetail["code"], "unregistered format should not trigger IMAGE_INVALID")
			}
		}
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

// TM-024: listing attachments requires conversation view; a caller without it is
// denied and sees no attachment metadata.
func TestAttachmentHandler_List_ForbiddenWithoutView(t *testing.T) {
	store := &mockAttachmentStore{atts: make(map[uuid.UUID]*models.Attachment)}
	handler := NewAttachmentHandler(store, &mockChecker{allowAll: false}, "")

	convID := uuid.New()
	att := &models.Attachment{ID: uuid.New(), ConversationID: convID, Filename: "secret.txt"}
	store.atts[att.ID] = att
	store.pending = []*models.Attachment{att}

	req := httptest.NewRequest("GET", "/api/v1/conversations/"+convID.String()+"/attachments", nil)
	req = req.WithContext(auth.WithUser(context.Background(), &models.User{ID: uuid.New()}))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", convID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleList(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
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

func TestAttachmentHandler_Delete_Unauthorized(t *testing.T) {
	tmpDir := t.TempDir()
	convID := uuid.New()
	attID := uuid.New()

	storagePath := filepath.Join(convID.String(), attID.String(), "test.txt")
	testFile := filepath.Join(tmpDir, storagePath)
	require.NoError(t, os.MkdirAll(filepath.Dir(testFile), 0755))
	require.NoError(t, os.WriteFile(testFile, []byte("content"), 0644))

	store := &mockAttachmentStore{
		atts: map[uuid.UUID]*models.Attachment{
			attID: {ID: attID, ConversationID: convID, StoragePath: storagePath},
		},
	}
	// Checker denies edit — caller does not own the conversation.
	handler := NewAttachmentHandler(store, &mockChecker{allowAll: false}, tmpDir)

	user := &models.User{ID: uuid.New()}
	req := httptest.NewRequest("DELETE", "/api/v1/conversations/"+convID.String()+"/attachments/"+attID.String(), nil)
	req = req.WithContext(auth.WithUser(context.Background(), user))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", convID.String())
	rctx.URLParams.Add("attachmentId", attID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleDelete(w, req)

	// 404 (not 403) to avoid disclosing existence; the attachment must survive.
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.False(t, store.deleted, "attachment must not be deleted without edit permission")
	assert.FileExists(t, testFile, "file must not be removed without edit permission")
}

func TestAttachmentHandler_UpdateMode_Authz(t *testing.T) {
	convID := uuid.New()
	attID := uuid.New()
	newStore := func() *mockAttachmentStore {
		return &mockAttachmentStore{
			atts: map[uuid.UUID]*models.Attachment{
				attID: {ID: attID, ConversationID: convID, Mode: "full"},
			},
		}
	}
	user := &models.User{ID: uuid.New()}

	doRequest := func(h *AttachmentHandler) *httptest.ResponseRecorder {
		body := bytes.NewReader([]byte(`{"mode":"rag"}`))
		req := httptest.NewRequest("PATCH", "/api/v1/conversations/"+convID.String()+"/attachments/"+attID.String()+"/mode", body)
		req = req.WithContext(auth.WithUser(context.Background(), user))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", convID.String())
		rctx.URLParams.Add("attachmentId", attID.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		w := httptest.NewRecorder()
		h.HandleUpdateMode(w, req)
		return w
	}

	t.Run("allows update with edit permission", func(t *testing.T) {
		store := newStore()
		w := doRequest(NewAttachmentHandler(store, newMockChecker(), ""))
		assert.Equal(t, http.StatusNoContent, w.Code)
		assert.Equal(t, "rag", store.atts[attID].Mode)
	})

	t.Run("denies update without edit permission", func(t *testing.T) {
		store := newStore()
		w := doRequest(NewAttachmentHandler(store, &mockChecker{allowAll: false}, ""))
		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Equal(t, "full", store.atts[attID].Mode, "mode must not change without edit permission")
	})
}

// HandleDownload streams an attachment that belongs to the conversation, enforces
// the sub-resource binding (att.ConversationID == {id}), and guards path traversal.
// Conversation-view authz is enforced by the dispatcher and tested separately;
// these cases focus on the handler's belongs-to + streaming + traversal behaviour.
func TestAttachmentHandler_Download(t *testing.T) {
	newReq := func(convID, attID uuid.UUID) *http.Request {
		req := httptest.NewRequest("GET", "/api/v1/conversations/"+convID.String()+"/attachments/"+attID.String()+"/download", nil)
		req = req.WithContext(auth.WithUser(context.Background(), &models.User{ID: uuid.New()}))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", convID.String())
		rctx.URLParams.Add("attachmentId", attID.String())
		return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	}

	t.Run("streams file for attachment belonging to conversation", func(t *testing.T) {
		tmpDir := t.TempDir()
		convID := uuid.New()
		attID := uuid.New()
		storagePath := filepath.Join(convID.String(), attID.String(), "doc.txt")
		full := filepath.Join(tmpDir, storagePath)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0755))
		require.NoError(t, os.WriteFile(full, []byte("hello world"), 0644))

		store := &mockAttachmentStore{atts: map[uuid.UUID]*models.Attachment{
			attID: {ID: attID, ConversationID: convID, Filename: "doc.txt", MimeType: "text/plain", StoragePath: storagePath},
		}}
		handler := NewAttachmentHandler(store, newMockChecker(), tmpDir)

		w := httptest.NewRecorder()
		handler.HandleDownload(w, newReq(convID, attID))

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "text/plain", w.Header().Get("Content-Type"))
		assert.Contains(t, w.Header().Get("Content-Disposition"), "attachment")
		assert.Contains(t, w.Header().Get("Content-Disposition"), "doc.txt")
		// Authorized content must not be cached by shared caches/proxies.
		assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
		assert.Equal(t, "hello world", w.Body.String())
	})

	t.Run("serves images inline", func(t *testing.T) {
		tmpDir := t.TempDir()
		convID := uuid.New()
		attID := uuid.New()
		storagePath := filepath.Join(convID.String(), attID.String(), "pic.png")
		full := filepath.Join(tmpDir, storagePath)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0755))
		require.NoError(t, os.WriteFile(full, []byte("PNGDATA"), 0644))

		store := &mockAttachmentStore{atts: map[uuid.UUID]*models.Attachment{
			attID: {ID: attID, ConversationID: convID, Filename: "pic.png", MimeType: "image/png", StoragePath: storagePath},
		}}
		handler := NewAttachmentHandler(store, newMockChecker(), tmpDir)

		w := httptest.NewRecorder()
		handler.HandleDownload(w, newReq(convID, attID))

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "image/png", w.Header().Get("Content-Type"))
		assert.Equal(t, "inline", w.Header().Get("Content-Disposition"))
		assert.Equal(t, "default-src 'none'; sandbox", w.Header().Get("Content-Security-Policy"))
		assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	})

	// Stored-XSS guard: image/svg+xml is client-supplied and can carry script. It
	// must be forced to download (attachment, never inline) and carry the sandbox
	// CSP so it can never execute in the app origin.
	t.Run("forces svg to download with CSP (never inline)", func(t *testing.T) {
		tmpDir := t.TempDir()
		convID := uuid.New()
		attID := uuid.New()
		storagePath := filepath.Join(convID.String(), attID.String(), "evil.svg")
		full := filepath.Join(tmpDir, storagePath)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0755))
		require.NoError(t, os.WriteFile(full, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), 0644))

		store := &mockAttachmentStore{atts: map[uuid.UUID]*models.Attachment{
			attID: {ID: attID, ConversationID: convID, Filename: "evil.svg", MimeType: "image/svg+xml", StoragePath: storagePath},
		}}
		handler := NewAttachmentHandler(store, newMockChecker(), tmpDir)

		w := httptest.NewRecorder()
		handler.HandleDownload(w, newReq(convID, attID))

		assert.Equal(t, http.StatusOK, w.Code)
		disposition := w.Header().Get("Content-Disposition")
		assert.Contains(t, disposition, "attachment")
		assert.NotContains(t, disposition, "inline")
		assert.Contains(t, disposition, "evil.svg")
		assert.Equal(t, "default-src 'none'; sandbox", w.Header().Get("Content-Security-Policy"))
		assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	})

	t.Run("returns 404 when attachment belongs to a different conversation", func(t *testing.T) {
		tmpDir := t.TempDir()
		convID := uuid.New()
		otherConv := uuid.New()
		attID := uuid.New()
		storagePath := filepath.Join(otherConv.String(), attID.String(), "secret.txt")
		full := filepath.Join(tmpDir, storagePath)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0755))
		require.NoError(t, os.WriteFile(full, []byte("secret"), 0644))

		store := &mockAttachmentStore{atts: map[uuid.UUID]*models.Attachment{
			attID: {ID: attID, ConversationID: otherConv, Filename: "secret.txt", MimeType: "text/plain", StoragePath: storagePath},
		}}
		handler := NewAttachmentHandler(store, newMockChecker(), tmpDir)

		w := httptest.NewRecorder()
		// Request under convID even though the attachment lives under otherConv.
		handler.HandleDownload(w, newReq(convID, attID))

		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.NotContains(t, w.Body.String(), "secret")
	})

	t.Run("returns 404 when the file is missing on disk", func(t *testing.T) {
		tmpDir := t.TempDir()
		convID := uuid.New()
		attID := uuid.New()
		storagePath := filepath.Join(convID.String(), attID.String(), "gone.txt")

		store := &mockAttachmentStore{atts: map[uuid.UUID]*models.Attachment{
			attID: {ID: attID, ConversationID: convID, Filename: "gone.txt", MimeType: "text/plain", StoragePath: storagePath},
		}}
		handler := NewAttachmentHandler(store, newMockChecker(), tmpDir)

		w := httptest.NewRecorder()
		handler.HandleDownload(w, newReq(convID, attID))

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("rejects path-traversal StoragePath", func(t *testing.T) {
		tmpDir := t.TempDir()
		// Write a sensitive file OUTSIDE the upload dir.
		secretDir := t.TempDir()
		secretFile := filepath.Join(secretDir, "passwd")
		require.NoError(t, os.WriteFile(secretFile, []byte("root:x:0:0"), 0644))

		convID := uuid.New()
		attID := uuid.New()
		// Malicious StoragePath escaping the upload dir.
		traversal := filepath.Join("..", filepath.Base(secretDir), "passwd")

		store := &mockAttachmentStore{atts: map[uuid.UUID]*models.Attachment{
			attID: {ID: attID, ConversationID: convID, Filename: "passwd", MimeType: "text/plain", StoragePath: traversal},
		}}
		handler := NewAttachmentHandler(store, newMockChecker(), tmpDir)

		w := httptest.NewRecorder()
		handler.HandleDownload(w, newReq(convID, attID))

		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.NotContains(t, w.Body.String(), "root:x:0:0")
	})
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

// Helper to create multipart file upload request with Content-Type
func createMultipartFile(t *testing.T, filename, mimeType string, content []byte) (*bytes.Buffer, string) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	// Create form part with custom headers for Content-Type
	h := make(map[string][]string)
	h["Content-Disposition"] = []string{fmt.Sprintf(`form-data; name="file"; filename="%s"`, filename)}
	if mimeType != "" {
		h["Content-Type"] = []string{mimeType}
	}
	part, err := writer.CreatePart(h)
	require.NoError(t, err)

	_, err = io.Copy(part, bytes.NewReader(content))
	require.NoError(t, err)

	require.NoError(t, writer.Close())
	return body, writer.FormDataContentType()
}
