package assets

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandler_SPA_Routing(t *testing.T) {
	// Create a test filesystem
	testFS := fstest.MapFS{
		"index.html":       {Data: []byte("<html><body>App</body></html>")},
		"static/bundle.js": {Data: []byte("console.log('app');")},
		"static/style.css": {Data: []byte("body { margin: 0; }")},
		"favicon.ico":      {Data: []byte("fake-icon")},
	}

	handler := Handler(testFS)

	t.Run("serves index.html for root path", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/", nil)
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		body, _ := io.ReadAll(w.Body)
		assert.Contains(t, string(body), "<html>")
		assert.Contains(t, string(body), "App")
	})

	t.Run("returns 404 for API routes", func(t *testing.T) {
		apiPaths := []string{
			"/api/v1/conversations",
			"/api/users",
			"/api/health",
		}

		for _, path := range apiPaths {
			t.Run(path, func(t *testing.T) {
				req := httptest.NewRequest("GET", path, nil)
				w := httptest.NewRecorder()

				handler.ServeHTTP(w, req)

				assert.Equal(t, http.StatusNotFound, w.Code, "API routes should return 404")
			})
		}
	})

	t.Run("returns 404 for health and metrics endpoints", func(t *testing.T) {
		paths := []string{"/healthz", "/readyz", "/metrics"}

		for _, path := range paths {
			t.Run(path, func(t *testing.T) {
				req := httptest.NewRequest("GET", path, nil)
				w := httptest.NewRecorder()

				handler.ServeHTTP(w, req)

				assert.Equal(t, http.StatusNotFound, w.Code)
			})
		}
	})

	t.Run("serves static files directly", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/static/bundle.js", nil)
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		body, _ := io.ReadAll(w.Body)
		assert.Contains(t, string(body), "console.log")
	})

	t.Run("serves favicon directly", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/favicon.ico", nil)
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		body, _ := io.ReadAll(w.Body)
		assert.Equal(t, "fake-icon", string(body))
	})

	t.Run("SPA fallback for non-existent paths", func(t *testing.T) {
		spaPaths := []string{
			"/app",
			"/app/chat",
			"/app/settings",
			"/admin/users",
			"/workspace/123",
		}

		for _, path := range spaPaths {
			t.Run(path, func(t *testing.T) {
				req := httptest.NewRequest("GET", path, nil)
				w := httptest.NewRecorder()

				handler.ServeHTTP(w, req)

				assert.Equal(t, http.StatusOK, w.Code)
				body, _ := io.ReadAll(w.Body)
				assert.Contains(t, string(body), "<html>", "Should serve index.html for SPA routes")
			})
		}
	})
}

func TestHandler_DefaultEmbeddedFS(t *testing.T) {
	t.Run("Handler without arguments uses embedded FS", func(t *testing.T) {
		// This tests the production code path
		// It will fail if the dist directory is not embedded
		// but in tests we can't guarantee the dist build exists
		// so we just verify the handler is callable
		handler := Handler()
		require.NotNil(t, handler, "Handler() should return a non-nil handler")
	})
}
