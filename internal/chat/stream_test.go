package chat

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSSEWriter(t *testing.T) {
	w := httptest.NewRecorder()
	sse, err := NewSSEWriter(w)
	require.NoError(t, err)

	err = sse.WriteToken("Hello")
	require.NoError(t, err)

	err = sse.WriteToken(" world")
	require.NoError(t, err)

	err = sse.WriteDone(DoneEvent{Model: "gpt-4", TotalTokens: 10})
	require.NoError(t, err)

	body := w.Body.String()

	assert.Contains(t, body, `event: token`)
	assert.Contains(t, body, `"content":"Hello"`)
	assert.Contains(t, body, `"content":" world"`)
	assert.Contains(t, body, `event: done`)
	assert.Contains(t, body, `"model":"gpt-4"`)

	// Verify SSE format: each event ends with double newline
	events := strings.Split(body, "\n\n")
	assert.True(t, len(events) >= 3, "should have at least 3 events (token, token, done)")
}

func TestSSEWriter_Error(t *testing.T) {
	w := httptest.NewRecorder()
	sse, err := NewSSEWriter(w)
	require.NoError(t, err)

	err = sse.WriteError("STREAM_ERROR", "connection lost")
	require.NoError(t, err)

	body := w.Body.String()
	assert.Contains(t, body, `event: error`)
	assert.Contains(t, body, `"code":"STREAM_ERROR"`)
}

func TestSSEWriter_WarningAndTools(t *testing.T) {
	w := httptest.NewRecorder()
	sse, err := NewSSEWriter(w)
	require.NoError(t, err)

	require.NoError(t, sse.WriteWarning("budget nearly exhausted"))
	require.NoError(t, sse.WriteToolCall(map[string]string{"name": "search"}))
	require.NoError(t, sse.WriteToolResult(map[string]string{"result": "ok"}))

	body := w.Body.String()
	assert.Contains(t, body, "event: warning")
	assert.Contains(t, body, `"message":"budget nearly exhausted"`)
	assert.Contains(t, body, "event: tool_call")
	assert.Contains(t, body, `"name":"search"`)
	assert.Contains(t, body, "event: tool_result")
	assert.Contains(t, body, `"result":"ok"`)
}

func TestNewSSEWriter_NotAFlusher(t *testing.T) {
	// A plain ResponseWriter that does not implement http.Flusher
	sse, err := NewSSEWriter(nonFlusherWriter{})
	require.Error(t, err)
	assert.Nil(t, sse)
}

type nonFlusherWriter struct{}

func (nonFlusherWriter) Header() http.Header       { return http.Header{} }
func (nonFlusherWriter) Write([]byte) (int, error) { return 0, nil }
func (nonFlusherWriter) WriteHeader(int)           {}

func TestSSEWriter_Headers(t *testing.T) {
	w := httptest.NewRecorder()
	_, err := NewSSEWriter(w)
	require.NoError(t, err)

	assert.Equal(t, "text/event-stream", w.Header().Get("Content-Type"))
	assert.Equal(t, "no-cache", w.Header().Get("Cache-Control"))
}
