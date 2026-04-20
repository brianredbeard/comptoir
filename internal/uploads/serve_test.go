package uploads

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnsureDir(t *testing.T) {
	tmpDir := t.TempDir()
	uploadDir := filepath.Join(tmpDir, "uploads", "nested")

	err := EnsureDir(uploadDir)
	require.NoError(t, err)

	// Verify directory was created
	stat, err := os.Stat(uploadDir)
	require.NoError(t, err)
	assert.True(t, stat.IsDir())
}

func TestHandler(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.txt")
	require.NoError(t, os.WriteFile(testFile, []byte("hello world"), 0644))

	handler := Handler(tmpDir)

	t.Run("serves existing file", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test.txt", nil)
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "hello world", w.Body.String())
		assert.Contains(t, w.Header().Get("Cache-Control"), "public")
	})

	t.Run("returns 404 for missing file", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/missing.txt", nil)
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("rejects path traversal", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/../etc/passwd", nil)
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}
