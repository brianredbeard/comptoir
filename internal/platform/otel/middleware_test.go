package otel

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHTTPMiddleware(t *testing.T) {
	t.Run("wraps handler and passes through requests", func(t *testing.T) {
		called := false
		testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("success"))
		})

		middleware := HTTPMiddleware(testHandler)
		req := httptest.NewRequest("GET", "/test", nil)
		w := httptest.NewRecorder()

		middleware.ServeHTTP(w, req)

		assert.True(t, called, "wrapped handler should be called")
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "success", w.Body.String())
	})

	t.Run("records different status codes", func(t *testing.T) {
		testCases := []struct {
			name   string
			status int
		}{
			{"200 OK", http.StatusOK},
			{"201 Created", http.StatusCreated},
			{"400 Bad Request", http.StatusBadRequest},
			{"401 Unauthorized", http.StatusUnauthorized},
			{"404 Not Found", http.StatusNotFound},
			{"500 Internal Error", http.StatusInternalServerError},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(tc.status)
				})

				middleware := HTTPMiddleware(testHandler)
				req := httptest.NewRequest("GET", "/test", nil)
				w := httptest.NewRecorder()

				middleware.ServeHTTP(w, req)

				assert.Equal(t, tc.status, w.Code)
			})
		}
	})

	t.Run("handles different HTTP methods", func(t *testing.T) {
		methods := []string{"GET", "POST", "PUT", "DELETE", "PATCH"}

		for _, method := range methods {
			t.Run(method, func(t *testing.T) {
				capturedMethod := ""
				testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					capturedMethod = r.Method
					w.WriteHeader(http.StatusOK)
				})

				middleware := HTTPMiddleware(testHandler)
				req := httptest.NewRequest(method, "/test", nil)
				w := httptest.NewRecorder()

				middleware.ServeHTTP(w, req)

				assert.Equal(t, method, capturedMethod)
			})
		}
	})
}

func TestStatusWriter(t *testing.T) {
	t.Run("WriteHeader captures status code", func(t *testing.T) {
		w := httptest.NewRecorder()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}

		sw.WriteHeader(http.StatusCreated)

		assert.Equal(t, http.StatusCreated, sw.status)
		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("default status is 200", func(t *testing.T) {
		w := httptest.NewRecorder()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}

		assert.Equal(t, http.StatusOK, sw.status)
	})

	t.Run("Flush delegates to underlying flusher", func(t *testing.T) {
		// Create a mock ResponseWriter that implements Flusher
		flushed := false
		mockFlusher := &mockResponseWriter{
			ResponseWriter: httptest.NewRecorder(),
			flushFunc: func() {
				flushed = true
			},
		}

		sw := &statusWriter{ResponseWriter: mockFlusher, status: http.StatusOK}
		sw.Flush()

		assert.True(t, flushed, "Flush should delegate to underlying flusher")
	})

	t.Run("Flush is safe when underlying ResponseWriter does not implement Flusher", func(t *testing.T) {
		// httptest.NewRecorder does not implement Flusher
		// But statusWriter.Flush should not panic
		w := httptest.NewRecorder()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}

		// Should not panic
		assert.NotPanics(t, func() {
			sw.Flush()
		})
	})
}

// mockResponseWriter implements http.ResponseWriter and http.Flusher for testing
type mockResponseWriter struct {
	http.ResponseWriter
	flushFunc func()
}

func (m *mockResponseWriter) Flush() {
	if m.flushFunc != nil {
		m.flushFunc()
	}
}
