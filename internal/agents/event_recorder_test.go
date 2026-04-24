package agents

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunEventRecorder_WriteToken(t *testing.T) {
	recorder := NewRunEventRecorder()

	err := recorder.WriteToken("hello")
	require.NoError(t, err)
	err = recorder.WriteToken(" world")
	require.NoError(t, err)

	// No events appended for tokens (buffered only)
	assert.Empty(t, recorder.Events())
}

func TestRunEventRecorder_WriteToolCall(t *testing.T) {
	recorder := NewRunEventRecorder()

	toolCallData := map[string]interface{}{
		"id":        "call_123",
		"name":      "search_web",
		"arguments": `{"query":"test"}`,
	}

	err := recorder.WriteToolCall(toolCallData)
	require.NoError(t, err)

	events := recorder.Events()
	require.Len(t, events, 1)
	assert.Equal(t, "tool_call", events[0].Status)
	assert.Equal(t, "search_web", events[0].Detail)
	assert.Equal(t, "call_123", events[0].Data["id"])
	assert.Equal(t, "search_web", events[0].Data["name"])
}

func TestRunEventRecorder_WriteToolResult(t *testing.T) {
	recorder := NewRunEventRecorder()

	resultData := map[string]interface{}{
		"tool_call_id": "call_123",
		"name":         "search_web",
		"content":      "Lorem ipsum dolor sit amet, consectetur adipiscing elit. " + string(make([]byte, 600)), // >500 chars
	}

	err := recorder.WriteToolResult(resultData)
	require.NoError(t, err)

	events := recorder.Events()
	require.Len(t, events, 1)
	assert.Equal(t, "tool_result", events[0].Status)
	assert.Equal(t, "search_web", events[0].Detail)
	assert.Equal(t, "call_123", events[0].Data["tool_call_id"])
	// Content should be truncated to 500 chars
	content := events[0].Data["content"].(string)
	assert.LessOrEqual(t, len(content), 500)
}

func TestRunEventRecorder_WriteWarning(t *testing.T) {
	recorder := NewRunEventRecorder()

	err := recorder.WriteWarning("approaching max iterations")
	require.NoError(t, err)

	events := recorder.Events()
	require.Len(t, events, 1)
	assert.Equal(t, "warning", events[0].Status)
	assert.Equal(t, "approaching max iterations", events[0].Detail)
}

func TestRunEventRecorder_WriteError(t *testing.T) {
	recorder := NewRunEventRecorder()

	err := recorder.WriteError("TIMEOUT", "request timed out")
	require.NoError(t, err)

	events := recorder.Events()
	require.Len(t, events, 1)
	assert.Equal(t, "error", events[0].Status)
	assert.Equal(t, "TIMEOUT: request timed out", events[0].Detail)
}

func TestRunEventRecorder_WriteDone(t *testing.T) {
	recorder := NewRunEventRecorder()

	err := recorder.WriteDone(map[string]interface{}{"final": true})
	require.NoError(t, err)

	// WriteDone is a no-op
	assert.Empty(t, recorder.Events())
}

func TestRunEventRecorder_FlushTo(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	recorder := NewRunEventRecorder()

	wsID := uuid.New()
	runID := uuid.New()

	// Add some events
	recorder.WriteToolCall(map[string]interface{}{"id": "call_1", "name": "tool_a", "arguments": "{}"})
	recorder.WriteToolResult(map[string]interface{}{"tool_call_id": "call_1", "name": "tool_a", "content": "result"})

	// Expect fetch of current event history
	currentHistory := json.RawMessage(`[{"status":"pending","timestamp":"2026-04-24T00:00:00Z"}]`)
	mock.ExpectQuery("SELECT event_history FROM agent_runs").
		WithArgs(runID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"event_history"}).AddRow(currentHistory))

	// Expect update with appended events
	mock.ExpectExec("UPDATE agent_runs SET event_history").
		WithArgs(runID, wsID, pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = recorder.FlushTo(context.Background(), store, wsID, runID)
	require.NoError(t, err)

	// After flush, buffer should be cleared
	assert.Empty(t, recorder.Events())
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRunEventRecorder_ThreadSafety(t *testing.T) {
	recorder := NewRunEventRecorder()

	// Concurrent writes
	done := make(chan bool)
	for i := 0; i < 10; i++ {
		go func(n int) {
			recorder.WriteWarning("event " + string(rune('0'+n)))
			done <- true
		}(i)
	}

	// Wait for all goroutines
	for i := 0; i < 10; i++ {
		<-done
	}

	events := recorder.Events()
	assert.Len(t, events, 10)
}
