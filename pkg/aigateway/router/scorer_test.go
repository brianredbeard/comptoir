package router

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

type stubHealthProvider struct {
	states map[uuid.UUID]DeploymentHealth
}

func (s *stubHealthProvider) GetHealth(id uuid.UUID) DeploymentHealth {
	if h, ok := s.states[id]; ok {
		return h
	}
	return DeploymentHealth{Status: StatusHealthy}
}

func TestPriorityScorer_AllHealthy_OriginalOrder(t *testing.T) {
	deps := testDeployments(3)
	scorer := NewPriorityScorer(nil, PreferHealthFirst)

	result := scorer.Score(context.Background(), deps)
	if len(result) != 3 {
		t.Fatalf("expected 3 scored candidates, got %d", len(result))
	}

	for i, sc := range result {
		if sc.Deployment.ID != deps[i].ID {
			t.Errorf("position %d: expected deployment %s, got %s", i, deps[i].ID, sc.Deployment.ID)
		}
	}
}

func TestPriorityScorer_MixedHealth_HealthyFirst(t *testing.T) {
	deps := make([]core.Deployment, 3)
	for i := range deps {
		deps[i] = core.Deployment{
			ID:           uuid.New(),
			ProviderName: "test",
			ModelID:      "model",
		}
	}

	hp := &stubHealthProvider{
		states: map[uuid.UUID]DeploymentHealth{
			deps[0].ID: {Status: StatusDegraded},
			deps[1].ID: {Status: StatusHealthy},
			deps[2].ID: {Status: StatusHealthy},
		},
	}

	scorer := NewPriorityScorer(hp, PreferHealthFirst)
	result := scorer.Score(context.Background(), deps)

	// Healthy deployments should come before degraded
	if result[0].Deployment.ID == deps[0].ID {
		t.Error("degraded deployment should not be first")
	}
	if result[len(result)-1].Deployment.ID != deps[0].ID {
		t.Error("degraded deployment should be last")
	}
}

func TestPriorityScorer_NilProvider_OriginalOrder(t *testing.T) {
	deps := testDeployments(3)
	scorer := NewPriorityScorer(nil, PreferHealthFirst)

	result := scorer.Score(context.Background(), deps)

	for i, sc := range result {
		if sc.Deployment.ID != deps[i].ID {
			t.Errorf("nil provider should preserve original order, position %d mismatch", i)
		}
	}
}

func TestPriorityScorer_CheapestFirst(t *testing.T) {
	deps := []core.Deployment{
		{ID: uuid.New(), ProviderName: "a", ModelID: "m", CostPerInputToken: 0.01, CostPerOutputToken: 0.02},
		{ID: uuid.New(), ProviderName: "b", ModelID: "m", CostPerInputToken: 0.001, CostPerOutputToken: 0.002},
	}

	scorer := NewPriorityScorer(nil, PreferCheapestFirst)
	result := scorer.Score(context.Background(), deps)

	// Cheaper deployment (b) should be first
	if result[0].Deployment.ID != deps[1].ID {
		t.Error("CheapestFirst: cheaper deployment should be first")
	}
}

func TestPriorityScorer_HealthFirst_CostTiebreak(t *testing.T) {
	deps := []core.Deployment{
		{ID: uuid.New(), ProviderName: "a", ModelID: "m", CostPerInputToken: 0.01, CostPerOutputToken: 0.02},
		{ID: uuid.New(), ProviderName: "b", ModelID: "m", CostPerInputToken: 0.001, CostPerOutputToken: 0.002},
	}

	// Both healthy — cost should be tiebreaker
	scorer := NewPriorityScorer(nil, PreferHealthFirst)
	result := scorer.Score(context.Background(), deps)

	// Cheaper deployment (b) should be first when health is equal
	if result[0].Deployment.ID != deps[1].ID {
		t.Error("HealthFirst: cheaper should win tiebreak when health equal")
	}
}

func TestPriorityScorer_ZeroCost_SortsLast(t *testing.T) {
	deps := []core.Deployment{
		{ID: uuid.New(), ProviderName: "a", ModelID: "m", CostPerInputToken: 0, CostPerOutputToken: 0},       // unpriced
		{ID: uuid.New(), ProviderName: "b", ModelID: "m", CostPerInputToken: 0.01, CostPerOutputToken: 0.02}, // priced
	}

	scorer := NewPriorityScorer(nil, PreferCheapestFirst)
	result := scorer.Score(context.Background(), deps)

	// Priced deployment should be first, unpriced last
	if result[0].Deployment.ID != deps[1].ID {
		t.Error("CheapestFirst: unpriced should sort after priced")
	}
}

func TestPriorityScorer_HealthOverridesCost(t *testing.T) {
	deps := []core.Deployment{
		{ID: uuid.New(), ProviderName: "a", ModelID: "m", CostPerInputToken: 0.001, CostPerOutputToken: 0.001}, // cheap but degraded
		{ID: uuid.New(), ProviderName: "b", ModelID: "m", CostPerInputToken: 0.1, CostPerOutputToken: 0.1},     // expensive but healthy
	}

	hp := &stubHealthProvider{
		states: map[uuid.UUID]DeploymentHealth{
			deps[0].ID: {Status: StatusDegraded},
			deps[1].ID: {Status: StatusHealthy},
		},
	}

	scorer := NewPriorityScorer(hp, PreferHealthFirst)
	result := scorer.Score(context.Background(), deps)

	// Healthy (expensive) should be first in HealthFirst mode
	if result[0].Deployment.ID != deps[1].ID {
		t.Error("HealthFirst: healthy should beat cheaper degraded")
	}
}

func TestPriorityScorer_Determinism(t *testing.T) {
	deps := testDeployments(5)
	hp := &stubHealthProvider{
		states: map[uuid.UUID]DeploymentHealth{
			deps[0].ID: {Status: StatusDegraded},
			deps[1].ID: {Status: StatusHealthy},
			deps[2].ID: {Status: StatusDegraded},
			deps[3].ID: {Status: StatusHealthy},
			deps[4].ID: {Status: StatusHealthy},
		},
	}

	scorer := NewPriorityScorer(hp, PreferHealthFirst)

	first := scorer.Score(context.Background(), deps)
	second := scorer.Score(context.Background(), deps)

	for i := range first {
		if first[i].Deployment.ID != second[i].Deployment.ID {
			t.Errorf("non-deterministic: position %d differs across calls", i)
		}
	}
}

func TestScoredCandidate_HasHealthStatus(t *testing.T) {
	deps := testDeployments(2)
	id1, id2 := deps[0].ID, deps[1].ID

	hp := &stubHealthProvider{
		states: map[uuid.UUID]DeploymentHealth{
			id1: {Status: StatusHealthy},
			id2: {Status: StatusDegraded},
		},
	}

	scorer := NewPriorityScorer(hp, PreferHealthFirst)
	scored := scorer.Score(context.Background(), deps)

	if scored[0].HealthStatus != StatusHealthy {
		t.Errorf("expected first candidate to be Healthy, got %v", scored[0].HealthStatus)
	}
	if scored[1].HealthStatus != StatusDegraded {
		t.Errorf("expected second candidate to be Degraded, got %v", scored[1].HealthStatus)
	}
}
