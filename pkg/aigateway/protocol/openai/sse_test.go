package openai

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewSSEWriter(t *testing.T) {
	t.Run("succeeds with Flusher support", func(t *testing.T) {
		w := httptest.NewRecorder()
		writer, err := NewSSEWriter(w)
		if err != nil {
			t.Fatalf("NewSSEWriter failed: %v", err)
		}
		if writer == nil {
			t.Fatal("expected non-nil writer")
		}

		// Verify headers were set
		if ct := w.Header().Get("Content-Type"); ct != "text/event-stream" {
			t.Errorf("Content-Type: got %q, want text/event-stream", ct)
		}
		if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("Cache-Control: got %q, want no-cache", cc)
		}
		if conn := w.Header().Get("Connection"); conn != "keep-alive" {
			t.Errorf("Connection: got %q, want keep-alive", conn)
		}
		if buf := w.Header().Get("X-Accel-Buffering"); buf != "no" {
			t.Errorf("X-Accel-Buffering: got %q, want no", buf)
		}
	})

	t.Run("fails without Flusher and does not modify headers", func(t *testing.T) {
		// httptest.NewRecorder implements Flusher, so we need a non-Flusher writer
		nonFlusher := &nonFlusherWriter{}
		_, err := NewSSEWriter(nonFlusher)
		if err == nil {
			t.Fatal("expected error for non-Flusher writer")
		}

		// Verify no headers were set before failure
		if nonFlusher.header.Get("Content-Type") != "" {
			t.Error("headers should not be set when NewSSEWriter fails")
		}
	})
}

func TestSSEWriter_WriteChunk(t *testing.T) {
	w := httptest.NewRecorder()
	writer, err := NewSSEWriter(w)
	if err != nil {
		t.Fatalf("NewSSEWriter: %v", err)
	}

	chunk := map[string]interface{}{
		"id":     "chatcmpl-123",
		"object": "chat.completion.chunk",
		"model":  "gpt-4",
		"choices": []map[string]interface{}{
			{"index": 0, "delta": map[string]string{"role": "assistant", "content": "Hello"}},
		},
	}

	if err := writer.WriteChunk(chunk); err != nil {
		t.Fatalf("WriteChunk: %v", err)
	}

	output := w.Body.String()
	if !strings.HasPrefix(output, "data: ") {
		t.Errorf("expected output to start with 'data: ', got %q", output)
	}
	if !strings.HasSuffix(output, "\n\n") {
		t.Errorf("expected output to end with \\n\\n, got %q", output)
	}

	// Verify JSON is valid
	jsonStr := strings.TrimPrefix(strings.TrimSuffix(output, "\n\n"), "data: ")
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(jsonStr), &decoded); err != nil {
		t.Errorf("WriteChunk produced invalid JSON: %v", err)
	}
}

func TestSSEWriter_WriteStreamError(t *testing.T) {
	w := httptest.NewRecorder()
	writer, err := NewSSEWriter(w)
	if err != nil {
		t.Fatalf("NewSSEWriter: %v", err)
	}

	testErr := errors.New("stream interrupted")
	if err := writer.WriteStreamError(testErr); err != nil {
		t.Fatalf("WriteStreamError: %v", err)
	}

	output := w.Body.String()
	if !strings.HasPrefix(output, "data: ") {
		t.Errorf("expected output to start with 'data: ', got %q", output)
	}
	if !strings.Contains(output, "stream interrupted") {
		t.Errorf("expected error message in output, got %q", output)
	}
	if !strings.Contains(output, "error") {
		t.Errorf("expected 'error' key in output, got %q", output)
	}
}

func TestSSEWriter_WriteDone(t *testing.T) {
	w := httptest.NewRecorder()
	writer, err := NewSSEWriter(w)
	if err != nil {
		t.Fatalf("NewSSEWriter: %v", err)
	}

	if err := writer.WriteDone(); err != nil {
		t.Fatalf("WriteDone: %v", err)
	}

	output := w.Body.String()
	expected := "data: [DONE]\n\n"
	if output != expected {
		t.Errorf("WriteDone output:\ngot:  %q\nwant: %q", output, expected)
	}
}

func TestSSEWriter_WriteTypedEvent(t *testing.T) {
	w := httptest.NewRecorder()
	writer, err := NewSSEWriter(w)
	if err != nil {
		t.Fatalf("NewSSEWriter: %v", err)
	}

	eventData := map[string]interface{}{
		"id":     "resp_123",
		"status": "in_progress",
	}

	if err := writer.WriteTypedEvent("response.created", eventData); err != nil {
		t.Fatalf("WriteTypedEvent: %v", err)
	}

	output := w.Body.String()

	// Should have event: line, data: line, and blank line
	lines := strings.Split(output, "\n")
	if len(lines) < 3 {
		t.Fatalf("expected at least 3 lines (event, data, blank), got %d", len(lines))
	}

	// Verify event: line
	if lines[0] != "event: response.created" {
		t.Errorf("event line: got %q, want 'event: response.created'", lines[0])
	}

	// Verify data: line
	if !strings.HasPrefix(lines[1], "data: ") {
		t.Errorf("data line: expected to start with 'data: ', got %q", lines[1])
	}

	// Verify JSON is valid
	jsonStr := strings.TrimPrefix(lines[1], "data: ")
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(jsonStr), &decoded); err != nil {
		t.Errorf("WriteTypedEvent produced invalid JSON: %v", err)
	}

	// Verify blank line
	if lines[2] != "" {
		t.Errorf("expected blank line, got %q", lines[2])
	}
}

// nonFlusherWriter is a test helper that does NOT implement http.Flusher
type nonFlusherWriter struct {
	header http.Header
	code   int
	body   []byte
}

func (w *nonFlusherWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *nonFlusherWriter) Write(b []byte) (int, error) {
	w.body = append(w.body, b...)
	return len(b), nil
}

func (w *nonFlusherWriter) WriteHeader(code int) {
	w.code = code
}
