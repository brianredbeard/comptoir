//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/chat"
	"github.com/redhat/chatplatform/internal/platform/db"
	"github.com/redhat/chatplatform/internal/rebac"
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
	// Provide an allow-all checker (this test exercises MIME detection, not
	// authorization) rather than nil, which would nil-panic in the handler.
	handler := chat.NewAttachmentHandler(store, allowAllChecker{}, tmpDir)

	user := &models.User{ID: uuid.New(), Email: uuid.NewString() + "@example.com"}
	convID := uuid.New()

	// Seed the user + conversation the attachment record's FKs require.
	_, err = pool.Exec(ctx, `INSERT INTO users (id, keycloak_sub, email, display_name) VALUES ($1, $2, $3, $4)`,
		user.ID, "test|"+user.ID.String(), user.Email, "Test User")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO conversations (id, owner_id, title) VALUES ($1, $2, $3)`,
		convID, user.ID, "Test Conversation")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM conversations WHERE id = $1`, convID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, user.ID)
	})

	tests := []struct {
		filename    string
		content     []byte
		mimeType    string // Content-Type the client sends (browsers set this)
		expectedCat string
	}{
		{"photo.png", []byte("\x89PNG\r\n\x1a\n"), "image/png", "image"},
		{"document.pdf", []byte("%PDF-1.4"), "application/pdf", "pdf"},
		{"script.py", []byte("print('hello')"), "application/octet-stream", "code"}, // by extension
		{"app.ts", []byte("const x = 1;"), "application/octet-stream", "code"},      // by extension
	}

	for _, tt := range tests {
		t.Run(tt.filename, func(t *testing.T) {
			body, contentType := createMultipartUpload(t, tt.filename, tt.content, tt.mimeType)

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

func createMultipartUpload(t *testing.T, filename string, content []byte, mimeType string) (*bytes.Buffer, string) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	// Set the part's Content-Type explicitly (CreateFormFile forces
	// octet-stream), mirroring how a browser uploads a typed file.
	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, filename))
	if mimeType != "" {
		hdr.Set("Content-Type", mimeType)
	}
	part, err := writer.CreatePart(hdr)
	require.NoError(t, err)

	_, err = io.Copy(part, bytes.NewReader(content))
	require.NoError(t, err)

	require.NoError(t, writer.Close())
	return body, writer.FormDataContentType()
}

// allowAllChecker is a rebac.Checker that authorizes everything — used by tests
// that exercise non-authorization behavior.
type allowAllChecker struct{}

func (allowAllChecker) Check(context.Context, rebac.CheckRequest) (bool, error) { return true, nil }
func (allowAllChecker) CheckBulk(_ context.Context, reqs []rebac.CheckRequest) ([]bool, error) {
	out := make([]bool, len(reqs))
	for i := range out {
		out[i] = true
	}
	return out, nil
}
func (allowAllChecker) LookupResources(context.Context, rebac.LookupRequest) (*rebac.LookupResult, error) {
	return &rebac.LookupResult{}, nil
}
func (allowAllChecker) LookupSubjects(context.Context, rebac.LookupRequest) ([]string, error) {
	return nil, nil
}
func (allowAllChecker) WriteRelationships(context.Context, []rebac.RelationshipUpdate) error {
	return nil
}
func (allowAllChecker) ReadRelationships(context.Context, rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}
