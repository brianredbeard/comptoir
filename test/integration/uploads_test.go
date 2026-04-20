//go:build integration

package integration

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/redhat/chatplatform/internal/assets"
	"github.com/redhat/chatplatform/internal/uploads"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPublicUploadsRoute(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.txt")
	require.NoError(t, os.WriteFile(testFile, []byte("upload content"), 0644))

	// Build router mimicking cmd/server/main.go route order
	r := chi.NewRouter()

	// Register /public BEFORE /*
	r.Handle("/public/uploads/*", http.StripPrefix("/public/uploads", uploads.Handler(tmpDir)))
	r.Handle("/*", assets.Handler())

	t.Run("/public/uploads/test.txt serves uploaded file", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/public/uploads/test.txt", nil)
		w := httptest.NewRecorder()

		r.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "upload content", w.Body.String())
		assert.NotContains(t, w.Body.String(), "<!doctype html>") // Not index.html
	})

	t.Run("SPA routes still work", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/admin", nil)
		w := httptest.NewRecorder()

		r.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		// Should serve index.html for SPA routes
		assert.Contains(t, w.Body.String(), "<!doctype html>")
	})

	t.Run("/public/uploads/missing.txt returns 404", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/public/uploads/missing.txt", nil)
		w := httptest.NewRecorder()

		r.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})
}
