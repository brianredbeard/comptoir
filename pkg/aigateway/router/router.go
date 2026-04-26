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

// Router resolves model requests to RouteDecisions using composable strategies.
type Router struct {
	source  DeploymentSource
	authz   AuthorizationFilter
	factory ExecutorFactory
}

// Option configures a Router.
type Option func(*Router)

// WithDeploymentSource sets the deployment source.
func WithDeploymentSource(s DeploymentSource) Option {
	return func(r *Router) { r.source = s }
}

// WithAuthorizationFilter sets the authorization filter (optional).
func WithAuthorizationFilter(f AuthorizationFilter) Option {
	return func(r *Router) { r.authz = f }
}

// WithExecutorFactory sets the executor factory.
func WithExecutorFactory(f ExecutorFactory) Option {
	return func(r *Router) { r.factory = f }
}

// New creates a Router with the given options.
func New(opts ...Option) *Router {
	r := &Router{}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// Route resolves a model request to a RouteDecision.
// Flow: parse model → list candidates → filter by authorization → select first → create executor.
func (r *Router) Route(ctx context.Context, req *core.RouteRequest) (*runtime.RouteDecision, error) {
	if r.source == nil {
		return nil, fmt.Errorf("no deployment source: %w", core.ErrNotConfigured)
	}

	provider, modelID := core.SplitModelID(req.Model)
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

	if r.authz != nil {
		candidates, err = r.authz.FilterAuthorized(ctx, req.Principal, candidates)
		if err != nil {
			return nil, fmt.Errorf("authorization filter: %w", err)
		}
		if len(candidates) == 0 {
			return nil, fmt.Errorf("no authorized deployments for %s/%s: %w", provider, modelID, core.ErrRouteNotFound)
		}
	}

	selected := candidates[0]

	if r.factory == nil {
		return nil, fmt.Errorf("no executor factory: %w", core.ErrNotConfigured)
	}

	executor, err := r.factory.CreateExecutor(ctx, selected.ProviderName)
	if err != nil {
		return nil, fmt.Errorf("create executor for %s: %w", selected.ProviderName, err)
	}

	return &runtime.RouteDecision{
		Executor:      executor,
		ResolvedModel: selected.ModelID,
		ProviderName:  selected.ProviderName,
		DeploymentID:  selected.ID.String(),
	}, nil
}
