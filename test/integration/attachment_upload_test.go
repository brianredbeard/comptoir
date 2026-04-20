//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/chat"
	"github.com/redhat/chatplatform/internal/platform/db"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAttachmentUpload_MIMEDetection(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, cfg.dbConnString())
	if err != nil {
		t.Skipf("Database not available: %v", err)
	}
	defer pool.Close()

	// Run migrations
	if err := db.RunMigrations(cfg.dbConnString(), "../../internal/platform/db/migrations"); err != nil {
		t.Skipf("Migrations failed: %v", err)
	}

	tmpDir := t.TempDir()
	store := chat.NewAttachmentStore(pool)
	handler := chat.NewAttachmentHandler(store, nil, tmpDir)

	user := &models.User{ID: uuid.New(), Email: "test@example.com"}
	convID := uuid.New()

	tests := []struct {
		filename     string
		content      []byte
		expectedCat  string
	}{
		{"photo.png", []byte("\x89PNG\r\n\x1a\n"), "image"},
		{"document.pdf", []byte("%PDF-1.4"), "pdf"},
		{"script.py", []byte("print('hello')"), "code"},
		{"app.ts", []byte("const x = 1;"), "code"},
	}

	for _, tt := range tests {
		t.Run(tt.filename, func(t *testing.T) {
			body, contentType := createMultipartUpload(t, tt.filename, tt.content)

			req := httptest.NewRequest("POST", "/api/v1/conversations/"+convID.String()+"/attachments", body)
			req.Header.Set("Content-Type", contentType)
			req = req.WithContext(auth.WithUser(ctx, user))

			rctx := chi.NewRouteContext()
			rctx.URLParams.Add("id", convID.String())
			req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

			w := httptest.NewRecorder()
			handler.HandleUpload(w, req)

			assert.Equal(t, http.StatusCreated, w.Code)

			var result struct {
				Category string `json:"category"`
			}
			require.NoError(t, json.NewDecoder(w.Body).Decode(&result))
			assert.Equal(t, tt.expectedCat, result.Category, "Category mismatch for "+tt.filename)
		})
	}
}

func createMultipartUpload(t *testing.T, filename string, content []byte) (*bytes.Buffer, string) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	part, err := writer.CreateFormFile("file", filename)
	require.NoError(t, err)

	_, err = io.Copy(part, bytes.NewReader(content))
	require.NoError(t, err)

	require.NoError(t, writer.Close())
	return body, writer.FormDataContentType()
}
