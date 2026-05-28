package router

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/runtime"
)

func scoredCandidates(n int) []ScoredCandidate {
	sc := make([]ScoredCandidate, n)
	for i := range sc {
		sc[i] = ScoredCandidate{
			Deployment: core.Deployment{
				ID:           uuid.New(),
				ProviderName: "test",
				ModelID:      "model",
			},
			Score: float64(100 - i*10),
		}
	}
	return sc
}

func TestRoutePlanner_SingleCandidate(t *testing.T) {
	factory := &mockExecFactory{executor: &stubExecutor{}}
	planner := NewRoutePlanner(factory)

	sc := scoredCandidates(1)
	plan, err := planner.Plan(context.Background(), sc, runtime.DefaultRetryPolicy(), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if plan.Primary.DeploymentID != sc[0].Deployment.ID.String() {
		t.Error("primary should be the only candidate")
	}
	if len(plan.Fallbacks) != 0 {
		t.Errorf("expected no fallbacks, got %d", len(plan.Fallbacks))
	}
}

func TestRoutePlanner_MultipleCandidates(t *testing.T) {
	factory := &mockExecFactory{executor: &stubExecutor{}}
	planner := NewRoutePlanner(factory)

	sc := scoredCandidates(3)
	plan, err := planner.Plan(context.Background(), sc, runtime.DefaultRetryPolicy(), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if plan.Primary.DeploymentID != sc[0].Deployment.ID.String() {
		t.Error("primary should be highest-scored candidate")
	}
	if len(plan.Fallbacks) != 2 {
		t.Fatalf("expected 2 fallbacks, got %d", len(plan.Fallbacks))
	}
	if plan.Fallbacks[0].DeploymentID != sc[1].Deployment.ID.String() {
		t.Error("first fallback should be second-highest scored")
	}
}

func TestRoutePlanner_FactoryFailure(t *testing.T) {
	factory := &mockExecFactory{err: errors.New("provider unavailable")}
	planner := NewRoutePlanner(factory)

	sc := scoredCandidates(2)
	_, err := planner.Plan(context.Background(), sc, runtime.DefaultRetryPolicy(), nil)
	if err == nil {
		t.Fatal("expected error when factory fails")
	}
	if !errors.Is(err, core.ErrProviderUnavailable) {
		t.Errorf("expected ErrProviderUnavailable, got %v", err)
	}
}

func TestRoutePlanner_ExecutorReuse(t *testing.T) {
	executor := &stubExecutor{}
	factory := &mockExecFactory{executor: executor}
	planner := NewRoutePlanner(factory)

	sc := scoredCandidates(3)
	plan, err := planner.Plan(context.Background(), sc, runtime.DefaultRetryPolicy(), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// All decisions should share the same executor (same-provider fallback)
	if plan.Primary.Executor != executor {
		t.Error("primary should use the shared executor")
	}
	for i, fb := range plan.Fallbacks {
		if fb.Executor != executor {
			t.Errorf("fallback %d should use the shared executor", i)
		}
	}
}

func TestRoutePlanner_NoCandidates(t *testing.T) {
	factory := &mockExecFactory{executor: &stubExecutor{}}
	planner := NewRoutePlanner(factory)

	_, err := planner.Plan(context.Background(), nil, runtime.DefaultRetryPolicy(), nil)
	if err == nil {
		t.Fatal("expected error for empty candidates")
	}
	if !errors.Is(err, core.ErrRouteNotFound) {
		t.Errorf("expected ErrRouteNotFound, got %v", err)
	}
}

func TestRoutePlanner_DegradedHealthThreaded(t *testing.T) {
	factory := &mockExecFactory{executor: &stubExecutor{}}
	planner := NewRoutePlanner(factory)

	// Create scored candidates with mixed health
	sc := make([]ScoredCandidate, 2)
	for i := range sc {
		sc[i] = ScoredCandidate{
			Deployment: core.Deployment{
				ID:           uuid.New(),
				ProviderName: "test",
				ModelID:      "model",
			},
			Score: float64(100 - i*10),
		}
	}
	sc[0].HealthStatus = StatusHealthy
	sc[1].HealthStatus = StatusDegraded

	plan, err := planner.Plan(context.Background(), sc, runtime.DefaultRetryPolicy(), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if plan.Primary.Degraded {
		t.Error("expected primary (healthy) to not be degraded")
	}
	if !plan.Fallbacks[0].Degraded {
		t.Error("expected fallback (degraded) to be degraded")
	}
}

func TestRoutePlanner_FilteredCandidatesThreaded(t *testing.T) {
	factory := &mockExecFactory{executor: &stubExecutor{}}
	planner := NewRoutePlanner(factory)

	sc := scoredCandidates(1)
	filteredCandidates := []core.FilteredCandidate{
		{
			DeploymentID: "filtered-id",
			ProviderName: "test",
			ModelID:      "model",
			FilterName:   "health",
			Reason:       "unhealthy",
		},
	}

	plan, err := planner.Plan(context.Background(), sc, runtime.DefaultRetryPolicy(), filteredCandidates)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(plan.FilteredCandidates) != 1 {
		t.Fatalf("expected 1 filtered candidate, got %d", len(plan.FilteredCandidates))
	}
	if plan.FilteredCandidates[0].Reason != "unhealthy" {
		t.Errorf("expected unhealthy reason, got %q", plan.FilteredCandidates[0].Reason)
	}
}
