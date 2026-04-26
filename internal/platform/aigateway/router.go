package aigateway

import (
	"context"

	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/pkg/aigateway/runtime"
)

// ProviderGetter is the interface for retrieving providers by model ID.
// Satisfied by *llm.ProviderRegistry.
type ProviderGetter interface {
	GetProviderForModel(ctx context.Context, modelID string) (providers.Provider, string, string, error)
}

// ProviderRouter implements runtime.Router by wrapping a ProviderGetter.
type ProviderRouter struct {
	getter ProviderGetter
}

// NewProviderRouter creates a router that wraps a provider getter.
func NewProviderRouter(getter ProviderGetter) *ProviderRouter {
	return &ProviderRouter{getter: getter}
}

// Route resolves a model to a route decision.
func (r *ProviderRouter) Route(ctx context.Context, model string) (*runtime.RouteDecision, error) {
	provider, providerName, resolvedModel, err := r.getter.GetProviderForModel(ctx, model)
	if err != nil {
		return nil, err
	}

	executor := &ProviderExecutor{provider: provider}
	return &runtime.RouteDecision{
		Executor:      executor,
		ResolvedModel: resolvedModel,
		ProviderName:  providerName,
	}, nil
}

// ProviderExecutor implements runtime.Executor by wrapping a providers.Provider.
type ProviderExecutor struct {
	provider providers.Provider
}

// Completion delegates to the underlying provider.
func (e *ProviderExecutor) Completion(ctx context.Context, params providers.CompletionParams) (*providers.ChatCompletion, error) {
	return e.provider.Completion(ctx, params)
}

// CompletionStream delegates to the underlying provider.
func (e *ProviderExecutor) CompletionStream(ctx context.Context, params providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	return e.provider.CompletionStream(ctx, params)
}
