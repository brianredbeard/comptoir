package usage

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestResolveServiceAccountMetadata_WithWorkspace(t *testing.T) {
	// This test requires a real DB pool — deferred to integration tests
	// Here we just verify the function signature compiles
	t.Skip("Requires DB pool — tested in integration tests")
}

func TestResolveServiceAccountMetadata_NoWorkspace(t *testing.T) {
	// When workspaceID is nil, should return minimal metadata without querying DB

	ctx := context.Background()
	store := &Store{pool: nil} // nil pool is OK for this path

	principalID := uuid.New()

	meta, err := store.resolveServiceAccountMetadata(ctx, principalID, nil)
	if err != nil {
		t.Fatalf("resolveServiceAccountMetadata with nil workspace failed: %v", err)
	}

	if meta.WorkspaceName != "Service Account" {
		t.Errorf("WorkspaceName = %q, want %q", meta.WorkspaceName, "Service Account")
	}
	if meta.CostCenter != nil {
		t.Errorf("CostCenter = %v, want nil", meta.CostCenter)
	}
	if meta.WorkspaceIDSnapshot != nil {
		t.Errorf("WorkspaceIDSnapshot = %v, want nil", meta.WorkspaceIDSnapshot)
	}
}
