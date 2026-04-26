package runtime

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/policy"
)

// Runtime orchestrates gateway operations.
// Coordinates policy evaluation, budget checking, routing, execution, and usage recording.
type Runtime struct {
	policy        policy.Evaluator
	budgetChecker BudgetChecker
	router        Router
	usageRecorder UsageRecorder
	catalog       Catalog
}

// Option configures a Runtime.
type Option func(*Runtime)

// WithPolicy sets the policy evaluator (optional).
func WithPolicy(p policy.Evaluator) Option {
	return func(rt *Runtime) {
		rt.policy = p
	}
}

// WithBudgetChecker sets the budget checker (optional).
func WithBudgetChecker(b BudgetChecker) Option {
	return func(rt *Runtime) {
		rt.budgetChecker = b
	}
}

// WithRouter sets the router (optional — if nil, Execute/ExecuteStream return ErrNotConfigured).
func WithRouter(r Router) Option {
	return func(rt *Runtime) {
		rt.router = r
	}
}

// WithUsageRecorder sets the usage recorder (optional).
func WithUsageRecorder(u UsageRecorder) Option {
	return func(rt *Runtime) {
		rt.usageRecorder = u
	}
}

// WithCatalog sets the catalog (optional).
func WithCatalog(c Catalog) Option {
	return func(rt *Runtime) {
		rt.catalog = c
	}
}

// New creates a new Runtime with the given options.
// All interfaces are optional except Router (nil Router causes Execute/ExecuteStream to return ErrNotConfigured).
func New(opts ...Option) *Runtime {
	rt := &Runtime{}
	for _, opt := range opts {
		opt(rt)
	}
	return rt
}

// Execute performs a non-streaming completion.
// Orchestrates: preflight policy → validate pricing → check budget → route → post-route policy → execute → record usage.
func (rt *Runtime) Execute(ctx context.Context, principal core.Principal, workspaceID *uuid.UUID, params providers.CompletionParams) (*ExecuteResult, error) {
	// Check router configured
	if rt.router == nil {
		return nil, fmt.Errorf("no router configured: %w", core.ErrNotConfigured)
	}

	// Preflight policy
	if rt.policy != nil {
		policyReq := &policy.Request{
			Principal:   principal,
			Model:       params.Model,
			WorkspaceID: workspaceID,
		}
		if err := rt.policy.EvaluatePreflight(ctx, policyReq); err != nil {
			return nil, fmt.Errorf("preflight policy: %w", err)
		}
	}

	// Budget checks
	var budgetWarning string
	if rt.budgetChecker != nil {
		// Validate pricing
		if err := rt.budgetChecker.ValidatePricing(ctx, params.Model); err != nil {
			return nil, fmt.Errorf("pricing validation: %w", core.ErrPricingNotConfigured)
		}

		// Check budget
		budgetResult, err := rt.budgetChecker.CheckBudget(ctx, principal)
		if err != nil {
			return nil, fmt.Errorf("budget check: %w", err)
		}
		if budgetResult.Exceeded {
			return nil, fmt.Errorf("budget exceeded: %w", core.ErrBudgetExceeded)
		}
		budgetWarning = budgetResult.Warning
	}

	// Route
	routeReq := &core.RouteRequest{
		Principal:   principal,
		WorkspaceID: workspaceID,
		Model:       params.Model,
	}
	decision, err := rt.router.Route(ctx, routeReq)
	if err != nil {
		return nil, fmt.Errorf("route: %w", err)
	}

	// Post-route policy
	if rt.policy != nil {
		routeInfo := &policy.RouteInfo{
			ProviderName:  decision.ProviderName,
			ResolvedModel: decision.ResolvedModel,
		}
		policyReq := &policy.Request{
			Principal:   principal,
			Model:       params.Model,
			WorkspaceID: workspaceID,
		}
		if err := rt.policy.EvaluatePostRoute(ctx, policyReq, routeInfo); err != nil {
			return nil, fmt.Errorf("post-route policy: %w", err)
		}
	}

	// Copy params and set resolved model (do not mutate caller's params)
	resolvedParams := params
	resolvedParams.Model = decision.ResolvedModel

	// Execute
	resp, err := decision.Executor.Completion(ctx, resolvedParams)
	if err != nil {
		return nil, fmt.Errorf("execute: %w", core.ErrProviderUnavailable)
	}

	// Record usage
	if rt.usageRecorder != nil && resp.Usage != nil {
		event := &core.UsageEvent{
			UserID:         principal.ID,
			WorkspaceID:    workspaceID, // workspace context from request
			ProviderName:   decision.ProviderName,
			ModelID:        decision.ResolvedModel,
			ConversationID: uuid.Nil,
			MessageID:      uuid.Nil,
			InputTokens:    resp.Usage.PromptTokens,
			OutputTokens:   resp.Usage.CompletionTokens,
		}
		if err := rt.usageRecorder.Record(ctx, principal, event); err != nil {
			// Log but don't fail the request
			fmt.Printf("warning: failed to record usage: %v\n", err)
		}
	}

	return &ExecuteResult{
		Response:      resp,
		BudgetWarning: budgetWarning,
	}, nil
}

// ExecuteStream performs a streaming completion.
// Preflight errors are returned directly. Stream errors are sent through StreamResult.Errors.
// Orchestrates the same flow as Execute, but returns channels for chunks and errors.
func (rt *Runtime) ExecuteStream(ctx context.Context, principal core.Principal, workspaceID *uuid.UUID, params providers.CompletionParams) (*StreamResult, error) {
	// Check router configured
	if rt.router == nil {
		return nil, fmt.Errorf("no router configured: %w", core.ErrNotConfigured)
	}

	// Preflight policy
	if rt.policy != nil {
		policyReq := &policy.Request{
			Principal:   principal,
			Model:       params.Model,
			WorkspaceID: workspaceID,
		}
		if err := rt.policy.EvaluatePreflight(ctx, policyReq); err != nil {
			return nil, fmt.Errorf("preflight policy: %w", err)
		}
	}

	// Budget checks
	var budgetWarning string
	if rt.budgetChecker != nil {
		// Validate pricing
		if err := rt.budgetChecker.ValidatePricing(ctx, params.Model); err != nil {
			return nil, fmt.Errorf("pricing validation: %w", core.ErrPricingNotConfigured)
		}

		// Check budget
		budgetResult, err := rt.budgetChecker.CheckBudget(ctx, principal)
		if err != nil {
			return nil, fmt.Errorf("budget check: %w", err)
		}
		if budgetResult.Exceeded {
			return nil, fmt.Errorf("budget exceeded: %w", core.ErrBudgetExceeded)
		}
		budgetWarning = budgetResult.Warning
	}

	// Route
	routeReq := &core.RouteRequest{
		Principal:   principal,
		WorkspaceID: workspaceID,
		Model:       params.Model,
	}
	decision, err := rt.router.Route(ctx, routeReq)
	if err != nil {
		return nil, fmt.Errorf("route: %w", err)
	}

	// Post-route policy
	if rt.policy != nil {
		routeInfo := &policy.RouteInfo{
			ProviderName:  decision.ProviderName,
			ResolvedModel: decision.ResolvedModel,
		}
		policyReq := &policy.Request{
			Principal:   principal,
			Model:       params.Model,
			WorkspaceID: workspaceID,
		}
		if err := rt.policy.EvaluatePostRoute(ctx, policyReq, routeInfo); err != nil {
			return nil, fmt.Errorf("post-route policy: %w", err)
		}
	}

	// Copy params and set resolved model (do not mutate caller's params)
	resolvedParams := params
	resolvedParams.Model = decision.ResolvedModel

	// Default StreamOptions if not set
	if resolvedParams.StreamOptions == nil {
		resolvedParams.StreamOptions = &providers.StreamOptions{IncludeUsage: true}
	}

	// Start stream
	providerChunks, providerErrors := decision.Executor.CompletionStream(ctx, resolvedParams)

	// Create output channels (buffered to prevent blocking if consumer disconnects)
	outChunks := make(chan providers.ChatCompletionChunk, 10)
	outErrors := make(chan error, 1)

	// Spawn goroutine to concurrently consume both provider channels
	go func() {
		defer close(outErrors)
		defer close(outChunks)

		// Spawn sub-goroutine to drain provider errors concurrently
		// Store only the first non-nil error, drain all remaining errors to prevent provider blocking
		errDone := make(chan struct{})
		var capturedErr error
		go func() {
			defer close(errDone)
			for err := range providerErrors {
				if err != nil && capturedErr == nil {
					// Capture first error only
					capturedErr = err
				}
				// Continue draining — don't block on channel send
			}
		}()

		// Main goroutine: forward chunks and accumulate usage
		var promptTokens, completionTokens int
		for chunk := range providerChunks {
			// Accumulate usage
			if chunk.Usage != nil {
				promptTokens += chunk.Usage.PromptTokens
				completionTokens += chunk.Usage.CompletionTokens
			}

			// Forward chunk (buffered channel prevents blocking on consumer disconnect)
			outChunks <- chunk
		}

		// Chunks done — wait for error drain
		<-errDone

		// Forward error if captured
		if capturedErr != nil {
			outErrors <- capturedErr
		}

		// Record usage after stream completes
		if rt.usageRecorder != nil && (promptTokens > 0 || completionTokens > 0) {
			event := &core.UsageEvent{
				UserID:         principal.ID,
				WorkspaceID:    workspaceID, // workspace context from request
				ProviderName:   decision.ProviderName,
				ModelID:        decision.ResolvedModel,
				ConversationID: uuid.Nil,
				MessageID:      uuid.Nil,
				InputTokens:    promptTokens,
				OutputTokens:   completionTokens,
			}
			if err := rt.usageRecorder.Record(ctx, principal, event); err != nil {
				fmt.Printf("warning: failed to record usage: %v\n", err)
			}
		}
	}()

	return &StreamResult{
		Chunks:        outChunks,
		Errors:        outErrors,
		BudgetWarning: budgetWarning,
	}, nil
}

// ListModels returns the list of available models from the catalog.
// Returns an empty slice if no catalog is configured.
func (rt *Runtime) ListModels(ctx context.Context) ([]core.ModelInfo, error) {
	if rt.catalog == nil {
		return []core.ModelInfo{}, nil
	}
	return rt.catalog.ListModels(ctx)
}
