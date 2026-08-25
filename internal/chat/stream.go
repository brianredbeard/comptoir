package chat

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// SSEWriter handles Server-Sent Events formatting
type SSEWriter struct {
	w       http.ResponseWriter
	flusher http.Flusher
}

// NewSSEWriter creates a new SSE writer
func NewSSEWriter(w http.ResponseWriter) (*SSEWriter, error) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, fmt.Errorf("streaming not supported")
	}

	// Set SSE headers
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no") // nginx
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	return &SSEWriter{w: w, flusher: flusher}, nil
}

// TokenEvent represents a streaming token event
type TokenEvent struct {
	Content string `json:"content"`
}

// DoneEvent represents the final streaming event
type DoneEvent struct {
	Model            string `json:"model"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	TotalTokens      int    `json:"total_tokens"`
}

// ErrorEvent represents a streaming error event
type ErrorEvent struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WarningEvent represents a warning event (e.g., budget warnings)
type WarningEvent struct {
	Message string `json:"message"`
}

// WriteToken sends a token event
func (s *SSEWriter) WriteToken(content string) error {
	return s.writeEvent("token", TokenEvent{Content: content})
}

// WriteDone sends the final done event
func (s *SSEWriter) WriteDone(event DoneEvent) error {
	return s.writeEvent("done", event)
}

// WriteError sends an error event
func (s *SSEWriter) WriteError(code, message string) error {
	return s.writeEvent("error", ErrorEvent{Code: code, Message: message})
}

// WriteWarning sends a warning event
func (s *SSEWriter) WriteWarning(message string) error {
	return s.writeEvent("warning", WarningEvent{Message: message})
}

// WriteToolCall sends a tool_call event
func (s *SSEWriter) WriteToolCall(data interface{}) error {
	return s.writeEvent("tool_call", data)
}

// WriteToolResult sends a tool_result event
func (s *SSEWriter) WriteToolResult(data interface{}) error {
	return s.writeEvent("tool_result", data)
}

func (s *SSEWriter) writeEvent(eventType string, data interface{}) error {
	jsonData, err := json.Marshal(data)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", eventType, jsonData)
	if err != nil {
		return err
	}

	s.flusher.Flush()
	return nil
}
