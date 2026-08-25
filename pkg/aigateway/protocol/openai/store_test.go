package openai

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mozilla-ai/any-llm-go/providers"
)

func TestJSONLResponseStore_PutAndGet(t *testing.T) {
	tmpDir := t.TempDir()
	storePath := filepath.Join(tmpDir, "responses.jsonl")

	store, err := NewJSONLResponseStore(storePath, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewJSONLResponseStore: %v", err)
	}
	defer store.Close()

	testPrincipalID := "principal_test_123"
	testWorkspaceID := ""

	resp := &StoredResponse{
		ID:          "resp_123",
		PrincipalID: testPrincipalID,
		WorkspaceID: testWorkspaceID,
		Model:       "gpt-4",
		CreatedAt:   time.Now().Unix(),
		ConversationItems: []providers.Message{
			{Role: providers.RoleUser, Content: "Hello"},
		},
		Output: []OutputItem{
			{Type: "message", Role: "assistant", Content: []OutputContent{{Type: "output_text", Text: "Hi"}}},
		},
		Usage: &ResponseUsage{
			InputTokens:  10,
			OutputTokens: 5,
			TotalTokens:  15,
		},
	}

	// Put
	if err := store.Put(resp); err != nil {
		t.Fatalf("Put: %v", err)
	}

	// Get with correct ownership
	retrieved, err := store.Get("resp_123", testPrincipalID, testWorkspaceID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	if retrieved.ID != "resp_123" {
		t.Errorf("ID: got %q, want resp_123", retrieved.ID)
	}
	if retrieved.Model != "gpt-4" {
		t.Errorf("Model: got %q, want gpt-4", retrieved.Model)
	}
	if len(retrieved.ConversationItems) != 1 {
		t.Errorf("ConversationItems: got %d, want 1", len(retrieved.ConversationItems))
	}
	if len(retrieved.Output) != 1 {
		t.Errorf("Output: got %d, want 1", len(retrieved.Output))
	}
	if retrieved.Usage == nil || retrieved.Usage.InputTokens != 10 {
		t.Errorf("Usage: got %v, want InputTokens=10", retrieved.Usage)
	}
}

func TestJSONLResponseStore_GetNotFound(t *testing.T) {
	tmpDir := t.TempDir()
	storePath := filepath.Join(tmpDir, "responses.jsonl")

	store, err := NewJSONLResponseStore(storePath, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewJSONLResponseStore: %v", err)
	}
	defer store.Close()

	_, err = store.Get("nonexistent", "any_principal", "")
	if !errors.Is(err, ErrResponseNotFound) {
		t.Errorf("Get nonexistent: got %v, want ErrResponseNotFound", err)
	}
}

func TestJSONLResponseStore_Persistence(t *testing.T) {
	tmpDir := t.TempDir()
	storePath := filepath.Join(tmpDir, "responses.jsonl")

	testPrincipal := "principal_persist_test"
	testWorkspace := ""

	// First store instance — put data
	store1, err := NewJSONLResponseStore(storePath, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewJSONLResponseStore (first): %v", err)
	}

	resp1 := &StoredResponse{
		ID:          "resp_aaa",
		PrincipalID: testPrincipal,
		WorkspaceID: testWorkspace,
		Model:       "gpt-4",
		CreatedAt:   time.Now().Unix(),
		ConversationItems: []providers.Message{
			{Role: providers.RoleUser, Content: "First"},
		},
		Output: []OutputItem{
			{Type: "message", Role: "assistant"},
		},
	}

	resp2 := &StoredResponse{
		ID:          "resp_bbb",
		PrincipalID: testPrincipal,
		WorkspaceID: testWorkspace,
		Model:       "gpt-4",
		CreatedAt:   time.Now().Unix(),
		ConversationItems: []providers.Message{
			{Role: providers.RoleUser, Content: "Second"},
		},
		Output: []OutputItem{
			{Type: "message", Role: "assistant"},
		},
	}

	if err := store1.Put(resp1); err != nil {
		t.Fatalf("Put resp1: %v", err)
	}
	if err := store1.Put(resp2); err != nil {
		t.Fatalf("Put resp2: %v", err)
	}
	store1.Close()

	// Second store instance — reload from JSONL
	store2, err := NewJSONLResponseStore(storePath, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewJSONLResponseStore (reload): %v", err)
	}
	defer store2.Close()

	// Verify both responses loaded
	reloaded1, err := store2.Get("resp_aaa", testPrincipal, testWorkspace)
	if err != nil {
		t.Fatalf("Get resp_aaa after reload: %v", err)
	}
	if reloaded1.ID != "resp_aaa" {
		t.Errorf("Reloaded ID: got %q, want resp_aaa", reloaded1.ID)
	}

	reloaded2, err := store2.Get("resp_bbb", testPrincipal, testWorkspace)
	if err != nil {
		t.Fatalf("Get resp_bbb after reload: %v", err)
	}
	if reloaded2.ID != "resp_bbb" {
		t.Errorf("Reloaded ID: got %q, want resp_bbb", reloaded2.ID)
	}
}

func TestJSONLResponseStore_CorruptionRecovery(t *testing.T) {
	tmpDir := t.TempDir()
	storePath := filepath.Join(tmpDir, "responses.jsonl")

	testPrincipal := "test_principal"
	testWorkspace := ""

	// Write JSONL with valid entry, corrupt entry, empty line, another valid entry
	now := time.Now().Unix()
	validEntry1 := fmt.Sprintf(`{"id":"resp_valid1","principal_id":"%s","workspace_id":"","model":"gpt-4","created_at":%d,"conversation_items":[{"role":"user","content":"test"}],"output":[]}`, testPrincipal, now) + "\n"
	corruptEntry := `{"id":"resp_corrupt","model":` + "\n" // Incomplete JSON
	emptyLine := "\n"
	validEntry2 := fmt.Sprintf(`{"id":"resp_valid2","principal_id":"%s","workspace_id":"","model":"gpt-4","created_at":%d,"conversation_items":[],"output":[]}`, testPrincipal, now) + "\n"

	content := validEntry1 + corruptEntry + emptyLine + validEntry2
	if err := os.WriteFile(storePath, []byte(content), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// Load store — should skip corrupt and empty lines
	store, err := NewJSONLResponseStore(storePath, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewJSONLResponseStore: %v", err)
	}
	defer store.Close()

	// Should have loaded the 2 valid entries
	if _, err := store.Get("resp_valid1", testPrincipal, testWorkspace); err != nil {
		t.Errorf("Get resp_valid1: %v", err)
	}
	if _, err := store.Get("resp_valid2", testPrincipal, testWorkspace); err != nil {
		t.Errorf("Get resp_valid2: %v", err)
	}
	if _, err := store.Get("resp_corrupt", testPrincipal, testWorkspace); !errors.Is(err, ErrResponseNotFound) {
		t.Errorf("Get resp_corrupt: expected ErrResponseNotFound, got %v", err)
	}
}

func TestJSONLResponseStore_TTLEviction(t *testing.T) {
	tmpDir := t.TempDir()
	storePath := filepath.Join(tmpDir, "responses.jsonl")

	testPrincipal := "ttl_test"
	testWorkspace := ""

	// Write entries with different ages
	now := time.Now().Unix()
	old := now - (48 * 3600)    // 48 hours old
	recent := now - (12 * 3600) // 12 hours old

	oldEntry := fmt.Sprintf(`{"id":"resp_old","principal_id":"%s","workspace_id":"","model":"gpt-4","created_at":%d,"conversation_items":[],"output":[]}`, testPrincipal, old) + "\n"
	recentEntry := fmt.Sprintf(`{"id":"resp_recent","principal_id":"%s","workspace_id":"","model":"gpt-4","created_at":%d,"conversation_items":[],"output":[]}`, testPrincipal, recent) + "\n"

	content := oldEntry + recentEntry
	if err := os.WriteFile(storePath, []byte(content), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// Load with 24h TTL — old entry should be evicted
	store, err := NewJSONLResponseStore(storePath, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewJSONLResponseStore: %v", err)
	}
	defer store.Close()

	// Recent should exist
	if _, err := store.Get("resp_recent", testPrincipal, testWorkspace); err != nil {
		t.Errorf("Get resp_recent: %v", err)
	}

	// Old should be evicted
	if _, err := store.Get("resp_old", testPrincipal, testWorkspace); !errors.Is(err, ErrResponseNotFound) {
		t.Errorf("Get resp_old: expected ErrResponseNotFound (TTL eviction), got %v", err)
	}
}

func TestJSONLResponseStore_ConcurrentAccess(t *testing.T) {
	tmpDir := t.TempDir()
	storePath := filepath.Join(tmpDir, "responses.jsonl")

	store, err := NewJSONLResponseStore(storePath, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewJSONLResponseStore: %v", err)
	}
	defer store.Close()

	testPrincipal := "concurrent_test"
	testWorkspace := ""

	// Spawn multiple goroutines doing Put/Get concurrently
	done := make(chan bool)
	for i := 0; i < 10; i++ {
		go func(id int) {
			resp := &StoredResponse{
				ID:                fmt.Sprintf("resp_%d", id),
				PrincipalID:       testPrincipal,
				WorkspaceID:       testWorkspace,
				Model:             "gpt-4",
				CreatedAt:         time.Now().Unix(),
				ConversationItems: []providers.Message{},
				Output:            []OutputItem{},
			}
			if err := store.Put(resp); err != nil {
				t.Errorf("Put concurrent: %v", err)
			}
			if _, err := store.Get(fmt.Sprintf("resp_%d", id), testPrincipal, testWorkspace); err != nil {
				t.Errorf("Get concurrent: %v", err)
			}
			done <- true
		}(i)
	}

	// Wait for all
	for i := 0; i < 10; i++ {
		<-done
	}
}

func TestJSONLResponseStore_DirectoryCreation(t *testing.T) {
	tmpDir := t.TempDir()
	storePath := filepath.Join(tmpDir, "nested", "dir", "responses.jsonl")

	// Parent directory doesn't exist
	if _, err := os.Stat(filepath.Dir(storePath)); !os.IsNotExist(err) {
		t.Fatal("test setup: nested/dir should not exist yet")
	}

	// Constructor should create it
	store, err := NewJSONLResponseStore(storePath, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewJSONLResponseStore: %v", err)
	}
	defer store.Close()

	// Verify directory was created
	if _, err := os.Stat(filepath.Dir(storePath)); err != nil {
		t.Errorf("directory not created: %v", err)
	}
}

func TestJSONLResponseStore_OwnershipIsolation(t *testing.T) {
	tmpDir := t.TempDir()
	storePath := filepath.Join(tmpDir, "responses.jsonl")

	store, err := NewJSONLResponseStore(storePath, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewJSONLResponseStore: %v", err)
	}
	defer store.Close()

	// Store response for principal A
	principalA := "principal_a"
	principalB := "principal_b"
	workspaceX := "workspace_x"

	respA := &StoredResponse{
		ID:                "resp_a1",
		PrincipalID:       principalA,
		WorkspaceID:       workspaceX,
		Model:             "gpt-4",
		CreatedAt:         time.Now().Unix(),
		ConversationItems: []providers.Message{},
		Output:            []OutputItem{},
	}

	if err := store.Put(respA); err != nil {
		t.Fatalf("Put: %v", err)
	}

	// Principal A can retrieve their own response
	if _, err := store.Get("resp_a1", principalA, workspaceX); err != nil {
		t.Errorf("Get by owner: %v", err)
	}

	// Principal B cannot access Principal A's response
	_, err = store.Get("resp_a1", principalB, workspaceX)
	if !errors.Is(err, ErrResponseUnauthorized) {
		t.Errorf("Get by different principal: expected ErrResponseUnauthorized, got %v", err)
	}

	// Same principal, different workspace cannot access
	_, err = store.Get("resp_a1", principalA, "workspace_y")
	if !errors.Is(err, ErrResponseUnauthorized) {
		t.Errorf("Get with different workspace: expected ErrResponseUnauthorized, got %v", err)
	}
}

func TestJSONLResponseStore_FilePermissions(t *testing.T) {
	tmpDir := t.TempDir()
	storePath := filepath.Join(tmpDir, "responses.jsonl")

	store, err := NewJSONLResponseStore(storePath, 24*time.Hour)
	if err != nil {
		t.Fatalf("NewJSONLResponseStore: %v", err)
	}
	defer store.Close()

	// Stat the file and check permissions
	info, err := os.Stat(storePath)
	if err != nil {
		t.Fatalf("Stat file: %v", err)
	}

	mode := info.Mode().Perm()
	if mode != 0600 {
		t.Errorf("File permissions: got %o, want 0600 (conversation data must not be group/other-readable)", mode)
	}
}

func TestJSONLResponseStore_RuntimeTTLEviction(t *testing.T) {
	tmpDir := t.TempDir()
	storePath := filepath.Join(tmpDir, "responses.jsonl")

	ttl := 1 * time.Hour
	store, err := NewJSONLResponseStore(storePath, ttl)
	if err != nil {
		t.Fatalf("NewJSONLResponseStore: %v", err)
	}
	defer store.Close()

	testPrincipal := "ttl_runtime_test"
	testWorkspace := ""

	// Put an entry with a timestamp just past the TTL
	oldTimestamp := time.Now().Add(-2 * time.Hour).Unix() // 2 hours old, TTL is 1 hour
	resp := &StoredResponse{
		ID:                "resp_expired",
		PrincipalID:       testPrincipal,
		WorkspaceID:       testWorkspace,
		Model:             "gpt-4",
		CreatedAt:         oldTimestamp,
		ConversationItems: []providers.Message{},
		Output:            []OutputItem{},
	}

	// Directly insert into in-memory map to simulate entry that survived startup
	// (bypassing replayJSONL's TTL check to test runtime enforcement)
	store.mu.Lock()
	store.store[resp.ID] = resp
	store.mu.Unlock()

	// Get should return ErrResponseNotFound due to runtime TTL check
	_, err = store.Get("resp_expired", testPrincipal, testWorkspace)
	if !errors.Is(err, ErrResponseNotFound) {
		t.Errorf("Get expired entry: expected ErrResponseNotFound (runtime TTL eviction), got %v", err)
	}
}
