package chat

import (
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

func TestSSEWriter_Headers(t *testing.T) {
	w := httptest.NewRecorder()
	_, err := NewSSEWriter(w)
	require.NoError(t, err)

	assert.Equal(t, "text/event-stream", w.Header().Get("Content-Type"))
	assert.Equal(t, "no-cache", w.Header().Get("Cache-Control"))
}
