package router

import (
	"context"
	"fmt"

	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/runtime"
)

// DeploymentSource lists candidate deployments for a model.
type DeploymentSource interface {
	ListCandidates(ctx context.Context, providerName, modelID string) ([]core.Deployment, error)
}

// AuthorizationFilter removes unauthorized deployments from a candidate set.
type AuthorizationFilter interface {
	FilterAuthorized(ctx context.Context, principal core.Principal, deployments []core.Deployment) ([]core.Deployment, error)
}

// ExecutorFactory creates an Executor for a given provider.
type ExecutorFactory interface {
	CreateExecutor(ctx context.Context, providerName string) (runtime.Executor, error)
}

// Router resolves model requests to RoutePlans using composable strategies.
// Pipeline: parse model → list candidates → filter chain → score → plan.
type Router struct {
	source              DeploymentSource
	authz               AuthorizationFilter
	factory             ExecutorFactory
	filters             *FilterChain
	scorer              RouteScorer
	retryPolicy         runtime.RetryPolicy
	retryPolicyExplicit bool // true when WithRetryPolicy was called
	healthTracker       *HealthTracker
	prefResolver        RoutePreferenceResolver
}

// Option configures a Router.
type Option func(*Router)

// WithDeploymentSource sets the deployment source.
func WithDeploymentSource(s DeploymentSource) Option {
	return func(r *Router) { r.source = s }
}

// WithAuthorizationFilter sets the authorization filter (optional).
// Wraps as AuthorizationCandidateFilter and prepends to filter chain (backward compatibility).
func WithAuthorizationFilter(f AuthorizationFilter) Option {
	return func(r *Router) { r.authz = f }
}

// WithExecutorFactory sets the executor factory.
func WithExecutorFactory(f ExecutorFactory) Option {
	return func(r *Router) { r.factory = f }
}

// WithFilters sets additional candidate filters.
func WithFilters(filters ...CandidateFilter) Option {
	return func(r *Router) { r.filters = NewFilterChain(filters...) }
}

// WithScorer sets the route scorer.
func WithScorer(s RouteScorer) Option {
	return func(r *Router) { r.scorer = s }
}

// WithRetryPolicy sets the retry policy for route plans.
func WithRetryPolicy(p runtime.RetryPolicy) Option {
	return func(r *Router) {
		r.retryPolicy = p
		r.retryPolicyExplicit = true
	}
}

// WithHealthTracker sets the health tracker and enables health-based routing.
func WithHealthTracker(ht *HealthTracker) Option {
	return func(r *Router) { r.healthTracker = ht }
}

// WithPreferenceResolver sets the route preference resolver.
func WithPreferenceResolver(pr RoutePreferenceResolver) Option {
	return func(r *Router) { r.prefResolver = pr }
}

// WithBudgetLookup sets a budget lookup for provider/deployment budget filtering (Phase 8).
func WithBudgetLookup(lookup BudgetLookup) Option {
	return func(r *Router) {
		if lookup != nil {
			// Wrap budget lookup as a CandidateFilter and prepend to filter chain
			budgetFilter := NewBudgetCandidateFilter(lookup)
			existingFilters := []CandidateFilter{budgetFilter}
			if r.filters != nil {
				existingFilters = append(existingFilters, r.filters.filters...)
			}
			r.filters = NewFilterChain(existingFilters...)
		}
	}
}

// New creates a Router with the given options.
func New(opts ...Option) *Router {
	r := &Router{}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// Route resolves a model request to a RoutePlan.
// Flow: parse model → list candidates → filter chain → score → plan.
func (r *Router) Route(ctx context.Context, req *core.RouteRequest) (*runtime.RoutePlan, error) {
	if r.source == nil {
		return nil, fmt.Errorf("no deployment source: %w", core.ErrNotConfigured)
	}

	// Use resolved identity if available, fall back to SplitModelID
	var provider, modelID string
	if req.Resolved != nil {
		provider = req.Resolved.ProviderName
		modelID = req.Resolved.UpstreamModelID
	} else {
		provider, modelID = core.SplitModelID(req.Model)
	}

	if provider == "" {
		return nil, fmt.Errorf("unqualified model %q — expected provider/model: %w", req.Model, core.ErrRouteNotFound)
	}

	candidates, err := r.source.ListCandidates(ctx, provider, modelID)
	if err != nil {
		return nil, fmt.Errorf("list candidates: %w", err)
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no enabled deployments for %s/%s: %w", provider, modelID, core.ErrRouteNotFound)
	}

	// Build filter chain: authorization adapter (if set) + configured filters
	var filteredCandidates []core.FilteredCandidate
	candidates, filteredCandidates, err = r.applyFilters(ctx, req, candidates)
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		// All candidates filtered out — wrap error with filter trace for Phase 8B telemetry
		err := fmt.Errorf("no deployments remaining after filtering for %s/%s: %w", provider, modelID, core.ErrRouteNotFound)
		return nil, &runtime.FilteredRouteError{
			Err:                err,
			FilteredCandidates: filteredCandidates,
		}
	}

	// Score candidates
	scorer := r.resolveScorer(ctx, req)
	scored := scorer.Score(ctx, candidates)

	// Plan
	if r.factory == nil {
		return nil, fmt.Errorf("no executor factory: %w", core.ErrNotConfigured)
	}

	planner := NewRoutePlanner(r.factory)
	retryPolicy := r.resolveRetryPolicy()
	return planner.Plan(ctx, scored, retryPolicy, filteredCandidates)
}

// applyFilters runs the authorization adapter and configured filter chain.
// Returns survivors and a trace of filtered candidates (Phase 8B).
func (r *Router) applyFilters(ctx context.Context, req *core.RouteRequest, candidates []core.Deployment) ([]core.Deployment, []core.FilteredCandidate, error) {
	var allFiltered []core.FilteredCandidate

	// Backward compatibility: wrap AuthorizationFilter as CandidateFilter per-request
	if r.authz != nil {
		authAdapter := NewAuthorizationCandidateFilter(r.authz, req.Principal)

		// Check if it implements TracingFilter
		if tf, ok := any(authAdapter).(TracingFilter); ok {
			var filtered []core.FilteredCandidate
			var err error
			candidates, filtered, err = tf.FilterWithTrace(ctx, candidates)
			if err != nil {
				return nil, nil, fmt.Errorf("authorization filter: %w", err)
			}
			allFiltered = append(allFiltered, filtered...)
		} else {
			var err error
			candidates, err = authAdapter.Filter(ctx, candidates)
			if err != nil {
				return nil, nil, fmt.Errorf("authorization filter: %w", err)
			}
		}
	}

	// Run configured filter chain (health filter, etc.)
	// Phase 8B: iterate filters individually to check for TracingFilter support
	if r.filters != nil {
		for _, f := range r.filters.filters {
			if tf, ok := f.(TracingFilter); ok {
				var filtered []core.FilteredCandidate
				var err error
				candidates, filtered, err = tf.FilterWithTrace(ctx, candidates)
				if err != nil {
					return nil, nil, fmt.Errorf("filter chain: %w", err)
				}
				allFiltered = append(allFiltered, filtered...)
			} else {
				// Non-tracing filter: diff to find removals
				before := make(map[string]core.Deployment, len(candidates))
				for _, c := range candidates {
					before[c.ID.String()] = c
				}
				var err error
				candidates, err = f.Filter(ctx, candidates)
				if err != nil {
					return nil, nil, fmt.Errorf("filter chain: %w", err)
				}
				// Diff
				afterIDs := make(map[string]bool, len(candidates))
				for _, c := range candidates {
					afterIDs[c.ID.String()] = true
				}
				filterTypeName := fmt.Sprintf("%T", f)
				for id, dep := range before {
					if !afterIDs[id] {
						allFiltered = append(allFiltered, core.FilteredCandidate{
							DeploymentID: id,
							ProviderName: dep.ProviderName,
							ModelID:      dep.ModelID,
							FilterName:   filterTypeName,
							Reason:       "removed by " + filterTypeName,
						})
					}
				}
			}
			if len(candidates) == 0 {
				break
			}
		}
	}

	return candidates, allFiltered, nil
}

// resolveScorer returns the configured scorer or a default.
func (r *Router) resolveScorer(ctx context.Context, req *core.RouteRequest) RouteScorer {
	if r.scorer != nil {
		return r.scorer
	}

	// Default: PriorityScorer with health provider (nil = no health differentiation)
	var hp HealthStateProvider
	if r.healthTracker != nil {
		hp = r.healthTracker
	}

	pref := PreferHealthFirst
	if r.prefResolver != nil {
		pref = r.prefResolver.ResolvePreference(ctx, req.WorkspaceID, req.Gateway.EndpointID)
	}

	return NewPriorityScorer(hp, pref)
}

// resolveRetryPolicy returns the configured policy or a context-aware default.
func (r *Router) resolveRetryPolicy() runtime.RetryPolicy {
	if r.retryPolicyExplicit {
		return r.retryPolicy // explicit policy (including NoRetryPolicy) is respected
	}
	// Default: retries only when health tracking is active
	if r.healthTracker != nil {
		return runtime.DefaultRetryPolicy()
	}
	return runtime.NoRetryPolicy()
}
