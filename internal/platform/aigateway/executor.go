package aigateway

import (
	"context"
	"errors"

	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/pkg/aigateway/runtime"
)

// ProviderExecutor implements runtime.Executor by wrapping a providers.Provider.
// Wraps provider errors as runtime.ProviderError with HTTP status extracted from the
// underlying error when possible (the error metadata entry point for retry classification).
type ProviderExecutor struct {
	provider providers.Provider
}

// Completion delegates to the underlying provider, wrapping errors as ProviderError.
func (e *ProviderExecutor) Completion(ctx context.Context, params providers.CompletionParams) (*providers.ChatCompletion, error) {
	resp, err := e.provider.Completion(ctx, params)
	if err != nil {
		return nil, wrapProviderError(err)
	}
	return resp, nil
}

// CompletionStream delegates to the underlying provider, wrapping stream errors as ProviderError.
func (e *ProviderExecutor) CompletionStream(ctx context.Context, params providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	providerChunks, providerErrors := e.provider.CompletionStream(ctx, params)

	// Wrap errors as they come through the channel
	// Buffer sized to number of potential errors (at least 2 to avoid blocking on multi-error providers)
	wrappedErrors := make(chan error, 2)
	go func() {
		defer close(wrappedErrors)
		for err := range providerErrors {
			if err != nil {
				select {
				case wrappedErrors <- wrapProviderError(err):
				default:
					// Buffer full, drop additional errors (runtime reads at most once per retry)
				}
			}
		}
	}()

	return providerChunks, wrappedErrors
}

// statusCoder is implemented by errors that carry an HTTP status code.
// Provider SDK errors (e.g., genai.APIError, anthropic.Error) typically implement this.
type statusCoder interface {
	Code() int
}

// statusCodeField is an alternative interface for errors with StatusCode field access.
type statusCodeField interface {
	StatusCode() int
}

// wrapProviderError wraps a provider error as runtime.ProviderError with best-effort
// status code extraction. Tries interface-based extraction from the error chain.
func wrapProviderError(err error) error {
	status := extractStatusCode(err)
	return &runtime.ProviderError{
		Err:        err,
		StatusCode: status,
	}
}

// extractStatusCode attempts to extract an HTTP status code from a provider error.
// Walks the error chain with errors.As to find status-bearing errors even when wrapped.
func extractStatusCode(err error) int {
	// Try Code() int — used by genai.APIError (walk chain with errors.As)
	var sc statusCoder
	if errors.As(err, &sc) {
		return sc.Code()
	}
	// Try StatusCode() int — common pattern
	var scf statusCodeField
	if errors.As(err, &scf) {
		return scf.StatusCode()
	}
	return 0 // unknown status
}
