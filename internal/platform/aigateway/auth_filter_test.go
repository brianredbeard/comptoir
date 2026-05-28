package aigateway

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

type mockCheckerForAuthFilter struct {
	results map[string]bool // resourceID → allowed
	err     error
}

func (m *mockCheckerForAuthFilter) Check(_ context.Context, req rebac.CheckRequest) (bool, error) {
	if m.err != nil {
		return false, m.err
	}
	return m.results[req.ResourceID], nil
}

func (m *mockCheckerForAuthFilter) LookupResources(_ context.Context, _ rebac.LookupRequest) (*rebac.LookupResult, error) {
	return nil, nil
}

func (m *mockCheckerForAuthFilter) LookupSubjects(_ context.Context, _ rebac.LookupRequest) ([]string, error) {
	return nil, nil
}

func (m *mockCheckerForAuthFilter) WriteRelationships(_ context.Context, _ []rebac.RelationshipUpdate) error {
	return nil
}

func (m *mockCheckerForAuthFilter) ReadRelationships(_ context.Context, _ rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

func (m *mockCheckerForAuthFilter) CheckBulk(_ context.Context, _ []rebac.CheckRequest) ([]bool, error) {
	return nil, errors.New("not implemented")
}

func testDeployment(id uuid.UUID) core.Deployment {
	return core.Deployment{
		ID:           id,
		ProviderName: "test-provider",
		ModelID:      "test-model",
		Enabled:      true,
	}
}

func testPrincipalForAuth() core.Principal {
	return core.Principal{
		ID:          uuid.New(),
		SubjectType: core.SubjectTypeUser,
		AuthMethod:  core.AuthMethodSession,
	}
}

func TestReBACSAuthFilter_AllAuthorized(t *testing.T) {
	id1, id2 := uuid.New(), uuid.New()
	checker := &mockCheckerForAuthFilter{
		results: map[string]bool{id1.String(): true, id2.String(): true},
	}
	filter := NewReBACSAuthFilter(checker, false)

	result, err := filter.FilterAuthorized(context.Background(), testPrincipalForAuth(), []core.Deployment{
		testDeployment(id1),
		testDeployment(id2),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Errorf("expected 2 authorized, got %d", len(result))
	}
}

func TestReBACSAuthFilter_NoneAuthorized(t *testing.T) {
	id1, id2 := uuid.New(), uuid.New()
	checker := &mockCheckerForAuthFilter{
		results: map[string]bool{id1.String(): false, id2.String(): false},
	}
	filter := NewReBACSAuthFilter(checker, false)

	result, err := filter.FilterAuthorized(context.Background(), testPrincipalForAuth(), []core.Deployment{
		testDeployment(id1),
		testDeployment(id2),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 0 {
		t.Errorf("expected 0 authorized, got %d", len(result))
	}
}

func TestReBACSAuthFilter_Mixed(t *testing.T) {
	id1, id2, id3 := uuid.New(), uuid.New(), uuid.New()
	checker := &mockCheckerForAuthFilter{
		results: map[string]bool{id1.String(): false, id2.String(): true, id3.String(): false},
	}
	filter := NewReBACSAuthFilter(checker, false)

	result, err := filter.FilterAuthorized(context.Background(), testPrincipalForAuth(), []core.Deployment{
		testDeployment(id1),
		testDeployment(id2),
		testDeployment(id3),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 authorized, got %d", len(result))
	}
	if result[0].ID != id2 {
		t.Errorf("expected deployment %s, got %s", id2, result[0].ID)
	}
}

func TestReBACSAuthFilter_CheckerError_FailOpen(t *testing.T) {
	id1 := uuid.New()
	checker := &mockCheckerForAuthFilter{err: errors.New("SpiceDB unavailable")}
	filter := NewReBACSAuthFilter(checker, false)

	result, err := filter.FilterAuthorized(context.Background(), testPrincipalForAuth(), []core.Deployment{
		testDeployment(id1),
	})
	if err != nil {
		t.Fatalf("fail-open should not return error, got %v", err)
	}
	if len(result) != 1 {
		t.Errorf("fail-open should include candidate, got %d", len(result))
	}
}

func TestReBACSAuthFilter_CheckerError_StrictMode(t *testing.T) {
	id1 := uuid.New()
	checker := &mockCheckerForAuthFilter{err: errors.New("SpiceDB unavailable")}
	filter := NewReBACSAuthFilter(checker, true)

	_, err := filter.FilterAuthorized(context.Background(), testPrincipalForAuth(), []core.Deployment{
		testDeployment(id1),
	})
	if err == nil {
		t.Fatal("strict mode should return error")
	}
	if !errors.Is(err, checker.err) {
		t.Errorf("expected SpiceDB error, got %v", err)
	}
}

func TestReBACSAuthFilter_ServiceAccount(t *testing.T) {
	id1 := uuid.New()
	checker := &mockCheckerForAuthFilter{
		results: map[string]bool{id1.String(): true},
	}
	filter := NewReBACSAuthFilter(checker, false)

	principal := core.Principal{
		ID:          uuid.New(),
		SubjectType: core.SubjectTypeServiceAccount,
		AuthMethod:  core.AuthMethodClientCredential,
	}

	result, err := filter.FilterAuthorized(context.Background(), principal, []core.Deployment{
		testDeployment(id1),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Errorf("expected 1 authorized, got %d", len(result))
	}
}
