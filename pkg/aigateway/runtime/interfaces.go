package runtime

import (
	"context"

	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// BudgetChecker validates pricing and enforces budget limits.
type BudgetChecker interface {
	// ValidatePricing checks if a model has pricing configured.
	ValidatePricing(ctx context.Context, model string) error

	// CheckBudget checks if the principal has budget remaining.
	// Returns a BudgetResult indicating whether the budget is exceeded and any warning message.
	CheckBudget(ctx context.Context, principal core.Principal) (core.BudgetResult, error)
}

// Router resolves a model to a route decision containing the executor and routing metadata.
type Router interface {
	// Route selects an executor for the given model.
	// Returns a RouteDecision containing the executor, resolved model, and provider name.
	Route(ctx context.Context, model string) (*RouteDecision, error)
}

// Executor executes completion requests against a provider.
// Wraps providers.Provider with the same method signatures.
type Executor interface {
	// Completion performs a non-streaming completion.
	Completion(ctx context.Context, params providers.CompletionParams) (*providers.ChatCompletion, error)

	// CompletionStream performs a streaming completion.
	// Returns channels for chunks and errors.
	CompletionStream(ctx context.Context, params providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error)
}

// UsageRecorder records token usage events.
type UsageRecorder interface {
	// Record persists a usage event.
	// Takes Principal so actor metadata (SubjectType, AuthMethod) flows through to storage.
	Record(ctx context.Context, principal core.Principal, event *core.UsageEvent) error
}

// Catalog provides model listing and metadata.
type Catalog interface {
	// ListModels returns the list of available models.
	ListModels(ctx context.Context) ([]core.ModelInfo, error)
}

// RouteDecision contains the result of routing a model request.
// Extensible for deployment metadata, fallback state, and routing headers in later phases.
type RouteDecision struct {
	Executor      Executor // the provider executor to use
	ResolvedModel string   // the model ID as the provider sees it
	ProviderName  string   // the provider name for usage recording

	// Extensible fields for future phases (AGW-R10, AGW-R11):
	// DeploymentID     string
	// RoutingMetadata  map[string]string
	// FallbackState    *FallbackState
}

// ExecuteResult contains the result of a non-streaming completion.
type ExecuteResult struct {
	Response      *providers.ChatCompletion // the completion response
	BudgetWarning string                    // warning message if approaching budget limit
}

// StreamResult contains the result of a streaming completion.
// Channel contract: Chunks closes when done. Errors emits only real errors, then closes.
// Success is represented by chunks draining normally and Errors closing empty.
type StreamResult struct {
	Chunks        <-chan providers.ChatCompletionChunk // stream of completion chunks
	Errors        <-chan error                         // stream errors (emits only real errors)
	BudgetWarning string                               // warning message if approaching budget limit
}
