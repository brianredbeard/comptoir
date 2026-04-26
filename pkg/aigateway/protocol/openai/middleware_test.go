package openai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/redhat/chatplatform/pkg/api"
)

func TestErrorRewriterMiddleware_RewritesInternalError(t *testing.T) {
	// Handler that writes internal error format
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "no session or token")
	})

	wrapped := ErrorRewriterMiddleware(handler)

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	w := httptest.NewRecorder()

	wrapped.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want %d", w.Code, http.StatusUnauthorized)
	}

	// Should be rewritten to OpenAI format
	var errResp Error
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if errResp.Error.Type != "authentication_error" {
		t.Errorf("error type: got %q, want authentication_error", errResp.Error.Type)
	}
	if errResp.Error.Message != "no session or token" {
		t.Errorf("message: got %q, want 'no session or token'", errResp.Error.Message)
	}
	if errResp.Error.Param != nil {
		t.Errorf("param: got %v, want nil", errResp.Error.Param)
	}
	if errResp.Error.Code != nil {
		t.Errorf("code: got %v, want nil", errResp.Error.Code)
	}
}

func TestErrorRewriterMiddleware_PassesThroughSuccess(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	wrapped := ErrorRewriterMiddleware(handler)

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	w := httptest.NewRecorder()

	wrapped.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status: got %d, want %d", w.Code, http.StatusOK)
	}

	if body := w.Body.String(); body != `{"status":"ok"}` {
		t.Errorf("body was modified: got %q", body)
	}
}

func TestErrorRewriterMiddleware_PassesThroughNonInternalError(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"custom":"error format"}`))
	})

	wrapped := ErrorRewriterMiddleware(handler)

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	w := httptest.NewRecorder()

	wrapped.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want %d", w.Code, http.StatusBadRequest)
	}

	// Should pass through as-is since it's not api.ErrorResponse format
	if body := w.Body.String(); body != `{"custom":"error format"}` {
		t.Errorf("body was modified: got %q", body)
	}
}

func TestErrorRewriterMiddleware_ImplementsFlusher(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Try to cast to Flusher
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("wrapped writer should implement http.Flusher")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		flusher.Flush() // Should not panic
		w.WriteHeader(http.StatusOK)
	})

	wrapped := ErrorRewriterMiddleware(handler)

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	w := httptest.NewRecorder() // httptest.NewRecorder implements Flusher
	wrapped.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status: got %d, want %d (Flusher check failed)", w.Code, http.StatusOK)
	}
}

func TestErrorRewriterMiddleware_StreamingPassesThrough(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("data: {\"chunk\":1}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	})

	wrapped := ErrorRewriterMiddleware(handler)

	req := httptest.NewRequest(http.MethodGet, "/stream", nil)
	w := httptest.NewRecorder()

	wrapped.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status: got %d, want %d", w.Code, http.StatusOK)
	}

	if ct := w.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type: got %q, want text/event-stream", ct)
	}

	body := w.Body.String()
	expected := "data: {\"chunk\":1}\n\ndata: [DONE]\n\n"
	if body != expected {
		t.Errorf("streaming body:\ngot:  %q\nwant: %q", body, expected)
	}
}
