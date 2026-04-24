package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/models"
)

// RunEventRecorder implements mcp.SSEWriter for headless run execution
// It accumulates events in memory instead of streaming via SSE
type RunEventRecorder struct {
	mu     sync.Mutex
	events []models.RunEventEntry
}

// NewRunEventRecorder creates a new event recorder
func NewRunEventRecorder() *RunEventRecorder {
	return &RunEventRecorder{
		events: make([]models.RunEventEntry, 0),
	}
}

// WriteToken accumulates content in a buffer (no per-token events)
func (r *RunEventRecorder) WriteToken(content string) error {
	// No-op: tokens are too verbose for event history
	return nil
}

// WriteDone is a no-op (completion handled by executor via CompleteRun)
func (r *RunEventRecorder) WriteDone(event interface{}) error {
	// No-op: executor handles completion
	return nil
}

// WriteError appends an error event
func (r *RunEventRecorder) WriteError(code, message string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.events = append(r.events, models.RunEventEntry{
		Status:    "error",
		Timestamp: time.Now().UTC(),
		Detail:    fmt.Sprintf("%s: %s", code, message),
	})
	return nil
}

// WriteWarning appends a warning event
func (r *RunEventRecorder) WriteWarning(message string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.events = append(r.events, models.RunEventEntry{
		Status:    "warning",
		Timestamp: time.Now().UTC(),
		Detail:    message,
	})
	return nil
}

// WriteToolCall appends a tool call event
func (r *RunEventRecorder) WriteToolCall(data interface{}) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	dataMap, ok := data.(map[string]interface{})
	if !ok {
		return fmt.Errorf("tool call data must be map[string]interface{}")
	}

	toolName := ""
	if name, ok := dataMap["name"].(string); ok {
		toolName = name
	}

	r.events = append(r.events, models.RunEventEntry{
		Status:    "tool_call",
		Timestamp: time.Now().UTC(),
		Detail:    toolName,
		Data: map[string]interface{}{
			"id":        dataMap["id"],
			"name":      dataMap["name"],
			"arguments": dataMap["arguments"],
		},
	})
	return nil
}

// WriteToolResult appends a tool result event
func (r *RunEventRecorder) WriteToolResult(data interface{}) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	dataMap, ok := data.(map[string]interface{})
	if !ok {
		return fmt.Errorf("tool result data must be map[string]interface{}")
	}

	toolName := ""
	if name, ok := dataMap["name"].(string); ok {
		toolName = name
	}

	// Truncate content to 500 chars
	content := ""
	if c, ok := dataMap["content"].(string); ok {
		content = c
		if len(content) > 500 {
			content = content[:500]
		}
	}

	r.events = append(r.events, models.RunEventEntry{
		Status:    "tool_result",
		Timestamp: time.Now().UTC(),
		Detail:    toolName,
		Data: map[string]interface{}{
			"tool_call_id": dataMap["tool_call_id"],
			"content":      content,
		},
	})
	return nil
}

// Events returns all accumulated events
func (r *RunEventRecorder) Events() []models.RunEventEntry {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Return a copy to prevent external mutation
	eventsCopy := make([]models.RunEventEntry, len(r.events))
	copy(eventsCopy, r.events)
	return eventsCopy
}

// FlushTo writes accumulated events to the run's event history and clears the buffer
func (r *RunEventRecorder) FlushTo(ctx context.Context, store *Store, workspaceID, runID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if len(r.events) == 0 {
		return nil
	}

	// Marshal new events to JSON
	newEventsJSON, err := json.Marshal(r.events)
	if err != nil {
		return fmt.Errorf("marshal new events: %w", err)
	}

	// Server-side append using JSONB concatenation
	// This avoids round-tripping the full array (O(new events) instead of O(all events))
	_, err = store.pool.Exec(ctx, `
		UPDATE agent_runs
		SET event_history = event_history || $3::jsonb
		WHERE id = $1 AND workspace_id = $2
	`, runID, workspaceID, newEventsJSON)
	if err != nil {
		return fmt.Errorf("update event history: %w", err)
	}

	// Clear buffer
	r.events = make([]models.RunEventEntry, 0)
	return nil
}
