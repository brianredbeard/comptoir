package runtime

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// BudgetChecker validates pricing and enforces budget limits.
type BudgetChecker interface {
	// ValidatePricing checks if a model has pricing configured.
	ValidatePricing(ctx context.Context, model string) error

	// CheckBudget checks if the principal has budget remaining (single-scope, user-only).
	// Deprecated: Use CheckBudgetMulti for multi-scope budget enforcement.
	// Returns a BudgetResult indicating whether the budget is exceeded and any warning message.
	CheckBudget(ctx context.Context, principal core.Principal) (core.BudgetResult, error)

	// CheckBudgetMulti checks budgets across all applicable scopes (user, workspace, SA, integration-key).
	// Phase 8: Multi-dimensional budget enforcement.
	// Returns a BudgetResult with scope breakdown when multi-scope is enabled.
	CheckBudgetMulti(ctx context.Context, principal core.Principal, gatewayCtx core.GatewayContext) (core.BudgetResult, error)
}

// Router resolves a model to a route plan containing primary, fallbacks, and retry policy.
type Router interface {
	// Route selects deployments and builds a plan for the given model.
	// Returns a RoutePlan containing primary, fallback chain, and retry policy.
	Route(ctx context.Context, req *core.RouteRequest) (*RoutePlan, error)
}

// Executor executes completion requests against a provider.
// Wraps providers.Provider with the same method signatures.
// Executors must be safe to abandon without cleanup (stateless).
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

// ModelResolver resolves client-facing model identifiers (aliases, composite IDs) to typed catalog identity.
type ModelResolver interface {
	// Resolve maps an alias or composite model ID to a ResolvedModel.
	// Returns passthrough (IsPassthrough=true) if no catalog match found.
	// Returns core.ErrAliasAmbiguous if alias maps to multiple offerings with no default.
	Resolve(ctx context.Context, input string, workspaceID *uuid.UUID) (*core.ResolvedModel, error)
}

// Catalog provides model listing and metadata.
type Catalog interface {
	// ListModels returns the list of available models.
	ListModels(ctx context.Context) ([]core.ModelInfo, error)

	// GetModel returns detailed metadata for a specific model.
	// Returns core.ErrModelNotFound if the model doesn't exist or is not enabled.
	GetModel(ctx context.Context, modelID string) (*core.ModelDetail, error)
}

// RouteDecision contains a single deployment entry in a route plan.
// One RouteDecision is the primary; others form the fallback chain.
type RouteDecision struct {
	Executor      Executor // the provider executor to use
	ResolvedModel string   // the model ID as the provider sees it
	ProviderName  string   // the provider name for usage recording
	ProviderType  string   // the provider type for per-provider cooldown lookup
	DeploymentID  string   // provider_models.id UUID string — stable deployment identifier
	Degraded      bool     // true if this deployment was in degraded health state when selected
}

// RoutePlan represents a routing plan with primary, fallbacks, and retry policy.
// Phase 8B addition: FilteredCandidates surfaces which candidates were removed by filters and why.
type RoutePlan struct {
	Primary            RouteDecision             // first-choice deployment
	Fallbacks          []RouteDecision           // ordered fallback chain (may be empty)
	RetryPolicy        RetryPolicy               // retry configuration
	FilteredCandidates []core.FilteredCandidate  // candidates removed by filter chain (health, authz, etc.)
}

// RetryPolicy configures retry behavior for a route plan.
// Backoff is exponential with full jitter: rand in [0, min(BackoffMax, BackoffInitial * 2^attempt)].
// Backoff waits use select on timer and ctx.Done() for context cancellation.
type RetryPolicy struct {
	MaxRetries     int           // max retry attempts per deployment (0 = no retries)
	BackoffInitial time.Duration // initial backoff between retries
	BackoffMax     time.Duration // maximum backoff duration
}

// DefaultRetryPolicy returns safe defaults for health-tracked routing (1 retry, 100ms initial, 2s max).
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxRetries:     1,
		BackoffInitial: 100 * time.Millisecond,
		BackoffMax:     2 * time.Second,
	}
}

// NoRetryPolicy returns a policy with no retries, preserving Phase 4 failure semantics.
func NoRetryPolicy() RetryPolicy {
	return RetryPolicy{MaxRetries: 0}
}

// ErrorClass classifies provider errors for retry decisions.
type ErrorClass int

const (
	ErrorClassNonRetryable ErrorClass = iota // 400, 401, 403, 404 — do not retry
	ErrorClassRetryable                      // 429, 500, 502, 503, 504 — retry same deployment
	ErrorClassFallback                       // persistent retryable after max retries — try next
)

// HealthReporter reports execution outcomes for health tracking.
// Runtime reports outcomes; it never reads or reasons about health state directly.
type HealthReporter interface {
	ReportSuccess(deploymentID uuid.UUID, providerType string)
	ReportFailure(deploymentID uuid.UUID, providerType string, err error)
}

// ExecuteResult contains the result of a non-streaming completion.
type ExecuteResult struct {
	Response      *providers.ChatCompletion // the completion response
	BudgetWarning string                    // warning message if approaching budget limit
	RouteOutcome  *core.RouteOutcome        // execution trace for Phase 8B telemetry
}

// StreamResult contains the result of a streaming completion.
// Channel contract: Chunks closes when done. Errors emits only real errors, then closes.
// Success is represented by chunks draining normally and Errors closing empty.
type StreamResult struct {
	Chunks        <-chan providers.ChatCompletionChunk // stream of completion chunks
	Errors        <-chan error                         // stream errors (emits only real errors)
	BudgetWarning string                               // warning message if approaching budget limit
	RouteOutcome  *core.RouteOutcome                   // populated at routing time for header injection (Phase 8B); TotalLatency reflects routing only, not stream duration
}

// TelemetryRecorder records route outcome telemetry at two lifecycle points (Phase 8B).
// AnnotateRouting is called at routing time (for OTel span attributes).
// RecordCompletion is called after execution completes (for metrics, logging, per-attempt OTel events).
type TelemetryRecorder interface {
	// AnnotateRouting sets OTel span attributes from routing-time data.
	// Called when routing commits (sync: after deployment selected; streaming: at first chunk).
	AnnotateRouting(ctx context.Context, outcome *core.RouteOutcome)

	// RecordCompletion emits metrics, structured log, and per-attempt OTel events.
	// Called after execution completes (sync: before Execute returns; streaming: after drain).
	RecordCompletion(ctx context.Context, outcome *core.RouteOutcome)
}
