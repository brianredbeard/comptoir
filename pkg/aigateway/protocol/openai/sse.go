package openai

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// SSEWriter wraps an http.ResponseWriter and provides methods for writing
// Server-Sent Events in OpenAI's format.
type SSEWriter struct {
	w       http.ResponseWriter
	flusher http.Flusher
}

// NewSSEWriter creates an SSEWriter. Returns error if the ResponseWriter doesn't support Flusher.
// Headers are only set if Flusher check succeeds.
func NewSSEWriter(w http.ResponseWriter) (*SSEWriter, error) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, fmt.Errorf("streaming not supported: ResponseWriter does not implement http.Flusher")
	}

	// Set SSE headers
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	return &SSEWriter{w: w, flusher: flusher}, nil
}

// WriteChunk marshals the chunk to JSON and writes it as an SSE data event.
func (s *SSEWriter) WriteChunk(chunk any) error {
	data, err := json.Marshal(chunk)
	if err != nil {
		return fmt.Errorf("marshal chunk: %w", err)
	}

	if _, err := fmt.Fprintf(s.w, "data: %s\n\n", data); err != nil {
		return fmt.Errorf("write chunk: %w", err)
	}
	s.flusher.Flush()
	return nil
}

// WriteStreamError writes an error as an SSE data event.
// Format: data: {"error":{"message":"...","type":"provider_error"}}\n\n
func (s *SSEWriter) WriteStreamError(err error) error {
	errData := map[string]interface{}{
		"error": map[string]string{
			"message": err.Error(),
			"type":    "provider_error",
		},
	}
	data, marshalErr := json.Marshal(errData)
	if marshalErr != nil {
		return fmt.Errorf("marshal error: %w", marshalErr)
	}

	if _, writeErr := fmt.Fprintf(s.w, "data: %s\n\n", data); writeErr != nil {
		return fmt.Errorf("write error: %w", writeErr)
	}
	s.flusher.Flush()
	return nil
}

// WriteDone writes the [DONE] terminator for SSE streams.
func (s *SSEWriter) WriteDone() error {
	if _, err := fmt.Fprintf(s.w, "data: [DONE]\n\n"); err != nil {
		return fmt.Errorf("write done: %w", err)
	}
	s.flusher.Flush()
	return nil
}

// WriteTypedEvent writes a typed SSE event for the Responses API.
// Format: event: <eventType>\ndata: <json>\n\n
// This is distinct from WriteChunk which writes bare data: frames.
func (s *SSEWriter) WriteTypedEvent(eventType string, data any) error {
	jsonData, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("marshal event data: %w", err)
	}

	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", eventType, jsonData); err != nil {
		return fmt.Errorf("write typed event: %w", err)
	}
	s.flusher.Flush()
	return nil
}
