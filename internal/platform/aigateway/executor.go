package aigateway

import (
	"context"

	"github.com/mozilla-ai/any-llm-go/providers"
)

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
