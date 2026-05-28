package router

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

func testDeployments(n int) []core.Deployment {
	deps := make([]core.Deployment, n)
	for i := range deps {
		deps[i] = core.Deployment{
			ID:           uuid.New(),
			ProviderName: "test",
			ModelID:      "model",
		}
	}
	return deps
}

// mockCandidateFilter drops the first candidate from the list.
type mockCandidateFilter struct {
	called bool
}

func (m *mockCandidateFilter) Filter(_ context.Context, candidates []core.Deployment) ([]core.Deployment, error) {
	m.called = true
	if len(candidates) == 0 {
		return nil, nil
	}
	return candidates[1:], nil
}

type errorFilter struct {
	err error
}

func (e *errorFilter) Filter(_ context.Context, _ []core.Deployment) ([]core.Deployment, error) {
	return nil, e.err
}

func TestFilterChain_EmptyChain(t *testing.T) {
	chain := NewFilterChain()
	deps := testDeployments(3)

	result, err := chain.Filter(context.Background(), deps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 3 {
		t.Errorf("expected 3 candidates, got %d", len(result))
	}
}

func TestFilterChain_SingleFilter(t *testing.T) {
	f := &mockCandidateFilter{}
	chain := NewFilterChain(f)
	deps := testDeployments(3)

	result, err := chain.Filter(context.Background(), deps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !f.called {
		t.Error("filter was not called")
	}
	if len(result) != 2 {
		t.Errorf("expected 2 candidates, got %d", len(result))
	}
}

func TestFilterChain_ChainedFilters(t *testing.T) {
	f1 := &mockCandidateFilter{}
	f2 := &mockCandidateFilter{}
	chain := NewFilterChain(f1, f2)
	deps := testDeployments(3)

	result, err := chain.Filter(context.Background(), deps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Errorf("expected 1 candidate after two filters, got %d", len(result))
	}
}

func TestFilterChain_ShortCircuitOnEmpty(t *testing.T) {
	f1 := &mockCandidateFilter{}
	f2 := &mockCandidateFilter{}
	chain := NewFilterChain(f1, f2)
	deps := testDeployments(1) // f1 drops it, f2 shouldn't be called

	result, err := chain.Filter(context.Background(), deps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 0 {
		t.Errorf("expected 0 candidates, got %d", len(result))
	}
	if f2.called {
		t.Error("second filter should not have been called after empty result")
	}
}

func TestFilterChain_ErrorPropagation(t *testing.T) {
	filterErr := errors.New("filter failed")
	chain := NewFilterChain(&errorFilter{err: filterErr})
	deps := testDeployments(3)

	_, err := chain.Filter(context.Background(), deps)
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, filterErr) {
		t.Errorf("expected filter error, got %v", err)
	}
}

func TestAuthorizationCandidateFilter(t *testing.T) {
	principal := core.Principal{ID: uuid.New()}
	deps := testDeployments(3)

	// Mock that passes all
	authFilter := &mockAuthFilter{result: nil} // nil result = passthrough
	adapter := NewAuthorizationCandidateFilter(authFilter, principal)

	result, err := adapter.Filter(context.Background(), deps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 3 {
		t.Errorf("expected 3 candidates, got %d", len(result))
	}
}

func TestAuthorizationCandidateFilter_FiltersDeployments(t *testing.T) {
	principal := core.Principal{ID: uuid.New()}
	deps := testDeployments(3)

	// Mock that returns only the first deployment
	authFilter := &mockAuthFilter{result: deps[:1]}
	adapter := NewAuthorizationCandidateFilter(authFilter, principal)

	result, err := adapter.Filter(context.Background(), deps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Errorf("expected 1 candidate, got %d", len(result))
	}
}
