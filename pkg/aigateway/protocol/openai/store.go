package openai

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mozilla-ai/any-llm-go/providers"
)

// ErrResponseNotFound is returned when a response ID is not in the store.
var ErrResponseNotFound = errors.New("response not found")

// ErrResponseUnauthorized is returned when a response exists but belongs to a different principal/workspace.
var ErrResponseUnauthorized = errors.New("response unauthorized: belongs to different principal or workspace")

// StoredResponse represents a persisted response for conversation chaining.
// Stores conversation items (user + assistant + tool messages, NO system/instructions) and output.
// Includes ownership metadata for isolation.
type StoredResponse struct {
	ID                string              `json:"id"`
	PrincipalID       string              `json:"principal_id"`           // Owner principal ID (user or service account)
	WorkspaceID       string              `json:"workspace_id,omitempty"` // Workspace context (empty for stateless)
	Model             string              `json:"model"`
	CreatedAt         int64               `json:"created_at"`
	ConversationItems []providers.Message `json:"conversation_items"` // NO system messages
	Output            []OutputItem        `json:"output"`
	Usage             *ResponseUsage      `json:"usage,omitempty"`
}

// ResponseStore provides persistence for response chaining via previous_response_id.
type ResponseStore interface {
	// Get retrieves a response and verifies ownership.
	// Returns ErrResponseNotFound if ID doesn't exist.
	// Returns ErrResponseUnauthorized if principal/workspace don't match.
	Get(id string, principalID string, workspaceID string) (*StoredResponse, error)
	Put(resp *StoredResponse) error
	Close() error
}

// JSONLResponseStore implements ResponseStore with in-memory map + append-only JSONL file.
type JSONLResponseStore struct {
	mu    sync.RWMutex
	store map[string]*StoredResponse
	file  *os.File
	ttl   time.Duration
}

// NewJSONLResponseStore creates a JSONL-backed response store.
// Creates parent directory if needed, opens/creates JSONL file, replays to rebuild in-memory map.
// Handles corrupt lines (skip with warning), empty lines (skip silently), and TTL eviction.
func NewJSONLResponseStore(path string, ttl time.Duration) (*JSONLResponseStore, error) {
	// Create parent directory
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create directory %s: %w", dir, err)
	}

	// Open or create JSONL file (append mode)
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return nil, fmt.Errorf("open file %s: %w", path, err)
	}

	store := &JSONLResponseStore{
		store: make(map[string]*StoredResponse),
		file:  file,
		ttl:   ttl,
	}

	// Replay JSONL to rebuild map
	if err := store.replayJSONL(); err != nil {
		file.Close()
		return nil, fmt.Errorf("replay JSONL: %w", err)
	}

	return store, nil
}

// replayJSONL reads the JSONL file line-by-line and rebuilds the in-memory map.
// Skips corrupt lines, empty lines, and entries older than TTL.
func (s *JSONLResponseStore) replayJSONL() error {
	// Seek to beginning for replay
	if _, err := s.file.Seek(0, 0); err != nil {
		return fmt.Errorf("seek to start: %w", err)
	}

	scanner := bufio.NewScanner(s.file)
	cutoff := time.Now().Add(-s.ttl).Unix()
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := scanner.Text()

		// Skip empty lines silently
		if line == "" {
			continue
		}

		var resp StoredResponse
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			// Corrupt/partial line — log warning and skip
			slog.Warn("skip corrupt JSONL line", "line", lineNum, "error", err)
			continue
		}

		// TTL eviction
		if resp.CreatedAt < cutoff {
			continue
		}

		// Insert into map
		s.store[resp.ID] = &resp
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan JSONL: %w", err)
	}

	return nil
}

// Get retrieves a stored response by ID and verifies ownership.
// Returns ErrResponseNotFound if ID doesn't exist.
// Returns ErrResponseUnauthorized if principal/workspace don't match.
func (s *JSONLResponseStore) Get(id string, principalID string, workspaceID string) (*StoredResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	resp, ok := s.store[id]
	if !ok {
		return nil, ErrResponseNotFound
	}

	// Verify ownership
	if resp.PrincipalID != principalID {
		return nil, ErrResponseUnauthorized
	}

	// Workspace ID must match (empty matches empty)
	if resp.WorkspaceID != workspaceID {
		return nil, ErrResponseUnauthorized
	}

	// Runtime TTL check
	cutoff := time.Now().Add(-s.ttl).Unix()
	if resp.CreatedAt < cutoff {
		return nil, ErrResponseNotFound
	}

	return resp, nil
}

// Put stores a response and appends it to the JSONL file.
func (s *JSONLResponseStore) Put(resp *StoredResponse) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Marshal to JSON
	data, err := json.Marshal(resp)
	if err != nil {
		return fmt.Errorf("marshal response: %w", err)
	}

	// Append to JSONL file
	if _, err := fmt.Fprintf(s.file, "%s\n", data); err != nil {
		return fmt.Errorf("write JSONL: %w", err)
	}

	// Flush to disk
	if err := s.file.Sync(); err != nil {
		return fmt.Errorf("sync file: %w", err)
	}

	// Insert into in-memory map
	s.store[resp.ID] = resp

	return nil
}

// Close closes the JSONL file.
func (s *JSONLResponseStore) Close() error {
	if s.file != nil {
		return s.file.Close()
	}
	return nil
}
