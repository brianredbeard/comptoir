package chat

import (
	"context"

	"github.com/redhat/chatplatform/internal/rebac"
)

// mockChecker is a test helper that implements rebac.Checker with allow-all behavior
type mockChecker struct {
	allowAll bool
}

func (m *mockChecker) Check(ctx context.Context, req rebac.CheckRequest) (bool, error) {
	return m.allowAll, nil
}

func (m *mockChecker) LookupResources(ctx context.Context, req rebac.LookupRequest) (*rebac.LookupResult, error) {
	return &rebac.LookupResult{ResourceIDs: []string{}}, nil
}

func (m *mockChecker) LookupSubjects(ctx context.Context, req rebac.LookupRequest) ([]string, error) {
	return []string{}, nil
}

func (m *mockChecker) WriteRelationships(ctx context.Context, updates []rebac.RelationshipUpdate) error {
	return nil
}

func (m *mockChecker) ReadRelationships(ctx context.Context, req rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return []rebac.Relationship{}, nil
}

func (m *mockChecker) CheckBulk(ctx context.Context, reqs []rebac.CheckRequest) ([]bool, error) {
	// Return all-allowed for bulk checks
	results := make([]bool, len(reqs))
	for i := range results {
		results[i] = m.allowAll
	}
	return results, nil
}

// newMockChecker creates an allow-all mock checker for tests
func newMockChecker() rebac.Checker {
	return &mockChecker{allowAll: true}
}
