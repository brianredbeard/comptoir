package router

import (
	"context"
	"fmt"

	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/runtime"
)

// RoutePlanner builds a RoutePlan from scored candidates.
type RoutePlanner struct {
	factory ExecutorFactory
}

// NewRoutePlanner creates a RoutePlanner with the given executor factory.
func NewRoutePlanner(factory ExecutorFactory) *RoutePlanner {
	return &RoutePlanner{factory: factory}
}

// Plan builds a RoutePlan from scored candidates.
// Phase 8B: also accepts filter trace and threads health state to RouteDecision.Degraded.
// For Phase 1 (same-provider fallback), creates the executor ONCE and reuses it
// across all RouteDecision entries. Returns ErrRouteNotFound for empty candidates,
// ErrProviderUnavailable if executor creation fails.
func (rp *RoutePlanner) Plan(ctx context.Context, candidates []ScoredCandidate, retryPolicy runtime.RetryPolicy, filteredCandidates []core.FilteredCandidate) (*runtime.RoutePlan, error) {
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no candidates to plan: %w", core.ErrRouteNotFound)
	}

	// Create executor once — all candidates share the same provider in Phase 1
	providerName := candidates[0].Deployment.ProviderName
	executor, err := rp.factory.CreateExecutor(ctx, providerName)
	if err != nil {
		return nil, fmt.Errorf("create executor for %s: %w", providerName, core.ErrProviderUnavailable)
	}

	primary := makeDecision(candidates[0].Deployment, executor, candidates[0].HealthStatus)

	var fallbacks []runtime.RouteDecision
	for _, sc := range candidates[1:] {
		fallbacks = append(fallbacks, makeDecision(sc.Deployment, executor, sc.HealthStatus))
	}

	return &runtime.RoutePlan{
		Primary:            primary,
		Fallbacks:          fallbacks,
		RetryPolicy:        retryPolicy,
		FilteredCandidates: filteredCandidates,
	}, nil
}

func makeDecision(d core.Deployment, executor runtime.Executor, healthStatus DeploymentStatus) runtime.RouteDecision {
	return runtime.RouteDecision{
		Executor:      executor,
		ResolvedModel: d.ModelID,
		ProviderName:  d.ProviderName,
		ProviderType:  d.ProviderType,
		DeploymentID:  d.ID.String(),
		Degraded:      healthStatus == StatusDegraded,
	}
}
