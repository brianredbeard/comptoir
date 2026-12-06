package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"time"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"go.opentelemetry.io/otel/trace"

	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/policy"
)

// Runtime orchestrates gateway operations.
// Coordinates policy evaluation, budget checking, routing, execution, and usage recording.
type Runtime struct {
	policy            policy.Evaluator
	budgetChecker     BudgetChecker
	router            Router
	resolver          ModelResolver
	usageRecorder     UsageRecorder
	catalog           Catalog
	healthReporter    HealthReporter
	telemetryRecorder TelemetryRecorder // Phase 8B: routing metadata telemetry (optional)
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

// WithResolver sets the model resolver (optional — if nil, pipeline falls back to SplitModelID).
func WithResolver(r ModelResolver) Option {
	return func(rt *Runtime) {
		rt.resolver = r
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

// WithHealthReporter sets the health reporter (optional).
func WithHealthReporter(hr HealthReporter) Option {
	return func(rt *Runtime) {
		rt.healthReporter = hr
	}
}

// WithTelemetryRecorder sets the telemetry recorder (optional, Phase 8B).
func WithTelemetryRecorder(tr TelemetryRecorder) Option {
	return func(rt *Runtime) {
		rt.telemetryRecorder = tr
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
// Orchestrates: preflight policy → resolve → validate pricing → check budget → route → post-route policy → execute → record usage.
func (rt *Runtime) Execute(ctx context.Context, principal core.Principal, workspaceID *uuid.UUID, params providers.CompletionParams, gatewayCtx core.GatewayContext, toolIDs []string) (*ExecuteResult, error) {
	// Check router configured
	if rt.router == nil {
		return nil, fmt.Errorf("no router configured: %w", core.ErrNotConfigured)
	}

	// Preflight policy
	if rt.policy != nil {
		policyReq := &policy.Request{
			Principal:      principal,
			Model:          params.Model,
			WorkspaceID:    workspaceID,
			GatewayContext: gatewayCtx,
			ToolIDs:        toolIDs,
		}
		// Phase 9: Populate content inspection fields for GuardrailStage.
		// Inspect every role and every multimodal text part: restricting this to
		// role=="user" string content lets a caller evade a content filter by
		// putting the same text in a system message or content-part array.
		for _, msg := range params.Messages {
			if text := policy.ExtractText(msg.Content); text != "" {
				policyReq.UserMessages = append(policyReq.UserMessages, text)
			}
		}
		if params.MaxTokens != nil && *params.MaxTokens > 0 {
			policyReq.MaxTokens = params.MaxTokens
		}
		if err := rt.policy.EvaluatePreflight(ctx, policyReq); err != nil {
			return nil, fmt.Errorf("preflight policy: %w", err)
		}
	}

	// Resolve model identity
	var resolvedModel *core.ResolvedModel
	modelForPricing := params.Model
	if rt.resolver != nil {
		var err error
		resolvedModel, err = rt.resolver.Resolve(ctx, params.Model, workspaceID)
		if err != nil {
			return nil, fmt.Errorf("resolve model: %w", err)
		}
		// Use resolved composite ID for pricing validation (critical for alias→offering resolution)
		modelForPricing = resolvedModel.ProviderName + "/" + resolvedModel.UpstreamModelID
	}

	// Budget checks
	var budgetWarning string
	if rt.budgetChecker != nil {
		// Validate pricing (use resolved composite ID if available)
		if err := rt.budgetChecker.ValidatePricing(ctx, modelForPricing); err != nil {
			return nil, fmt.Errorf("pricing validation: %w", core.ErrPricingNotConfigured)
		}

		// Check budget (Phase 8: multi-scope)
		budgetResult, err := rt.budgetChecker.CheckBudgetMulti(ctx, principal, gatewayCtx)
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
		Resolved:    resolvedModel,
		Gateway:     gatewayCtx,
	}
	plan, err := rt.router.Route(ctx, routeReq)
	if err != nil {
		// Phase 8B: check for all-filtered-out case (FilteredRouteError)
		// If so, build RouteOutcome from filter trace for telemetry
		var filteredErr *FilteredRouteError
		if errors.As(err, &filteredErr) {
			routeStart := time.Now()
			var allAttempts []core.RouteAttempt
			for _, fc := range filteredErr.FilteredCandidates {
				allAttempts = append(allAttempts, core.RouteAttempt{
					DeploymentID: fc.DeploymentID,
					ProviderName: fc.ProviderName,
					ModelID:      fc.ModelID,
					AttemptNum:   0,
					Duration:     0,
					Skipped:      true,
					SkipReason:   fc.Reason,
				})
			}
			outcome := &core.RouteOutcome{
				PrimaryDeploymentID: "", // no primary selected
				ActualDeploymentID:  "", // no deployment served
				ProviderName:        "", // unavailable
				ResolvedModel:       "", // unavailable
				FallbackUsed:        false,
				RetryCount:          0,
				Degraded:            false,
				FinalStatus:         "error",
				TotalLatency:        time.Since(routeStart),
				Attempts:            allAttempts,
			}
			if rt.telemetryRecorder != nil {
				rt.telemetryRecorder.RecordCompletion(ctx, outcome)
			}
		}
		return nil, fmt.Errorf("route: %w", err)
	}

	// Execute with retry/fallback loop
	// Phase 8B: convert filtered candidates to skipped RouteAttempt entries
	routeStart := time.Now()
	var allAttempts []core.RouteAttempt
	for _, fc := range plan.FilteredCandidates {
		allAttempts = append(allAttempts, core.RouteAttempt{
			DeploymentID: fc.DeploymentID,
			ProviderName: fc.ProviderName,
			ModelID:      fc.ModelID,
			AttemptNum:   0, // skipped, not executed
			Duration:     0,
			Skipped:      true,
			SkipReason:   fc.Reason,
		})
	}

	decisions := append([]RouteDecision{plan.Primary}, plan.Fallbacks...)
	var lastErr error

	for i, decision := range decisions {
		slog.Debug("attempting deployment", "deployment", decision.DeploymentID, "provider", decision.ProviderName, "index", i)

		// Post-route policy for each deployment — ALL errors are FATAL
		if rt.policy != nil {
			routeInfo := &policy.RouteInfo{
				ProviderName:  decision.ProviderName,
				ResolvedModel: decision.ResolvedModel,
				DeploymentID:  decision.DeploymentID,
			}
			policyReq := &policy.Request{
				Principal:      principal,
				Model:          params.Model,
				WorkspaceID:    workspaceID,
				GatewayContext: gatewayCtx,
				ToolIDs:        toolIDs,
			}
			if err := rt.policy.EvaluatePostRoute(ctx, policyReq, routeInfo); err != nil {
				// Phase 8B: build RouteOutcome for post-route policy denial
				outcome := rt.buildFailureOutcome(plan, decision, allAttempts, routeStart, i)
				if rt.telemetryRecorder != nil {
					rt.telemetryRecorder.RecordCompletion(ctx, outcome)
				}
				return nil, fmt.Errorf("post-route policy: %w", err)
			}
		}

		// Attempt with retries
		resolvedParams := params
		resolvedParams.Model = decision.ResolvedModel

		resp, attempts, execErr := rt.attemptWithRetries(ctx, &decision, resolvedParams, plan.RetryPolicy)
		allAttempts = append(allAttempts, attempts...)

		if execErr == nil {
			// Success
			rt.reportHealth(decision.DeploymentID, decision.ProviderType, nil)

			// Build RouteOutcome with full attempt tracking (Phase 8B)
			status := "success"
			if i > 0 {
				status = "fallback"
			}

			// Count non-skipped attempts for RetryCount
			nonSkippedCount := 0
			for _, a := range allAttempts {
				if !a.Skipped {
					nonSkippedCount++
				}
			}

			outcome := &core.RouteOutcome{
				PrimaryDeploymentID: plan.Primary.DeploymentID,
				ActualDeploymentID:  decision.DeploymentID,
				ProviderName:        decision.ProviderName,
				ResolvedModel:       decision.ResolvedModel,
				FallbackUsed:        i > 0,
				RetryCount:          nonSkippedCount - 1, // total attempts minus 1
				Degraded:            decision.Degraded,
				FinalStatus:         status,
				TotalLatency:        time.Since(routeStart),
				Attempts:            allAttempts,
			}

			// Phase 8B: record usage with route metadata
			if rt.usageRecorder != nil && resp.Usage != nil {
				rt.recordUsage(ctx, principal, workspaceID, &decision, resolvedModel, resp, outcome, gatewayCtx)
			}

			// Phase 8B: telemetry recording (both routing-time and completion-time)
			if rt.telemetryRecorder != nil {
				rt.telemetryRecorder.AnnotateRouting(ctx, outcome)
				rt.telemetryRecorder.RecordCompletion(ctx, outcome)
			}

			return &ExecuteResult{
				Response:      resp,
				BudgetWarning: budgetWarning,
				RouteOutcome:  outcome,
			}, nil
		}

		// Failure — classify and decide
		rt.reportHealth(decision.DeploymentID, decision.ProviderType, execErr)
		lastErr = execErr

		// Check for context cancellation first — preserve it, don't mask as provider error
		if ctx.Err() != nil {
			// Phase 8B: build RouteOutcome and record telemetry for context cancellation
			outcome := rt.buildFailureOutcome(plan, decision, allAttempts, routeStart, i)
			if rt.telemetryRecorder != nil {
				rt.telemetryRecorder.RecordCompletion(ctx, outcome)
			}
			return nil, ctx.Err()
		}

		class := ClassifyError(execErr)
		slog.Debug("deployment failed", "deployment", decision.DeploymentID, "class", class, "error", execErr)

		if class == ErrorClassNonRetryable {
			// Phase 8B: build RouteOutcome and record telemetry for non-retryable failure
			outcome := rt.buildFailureOutcome(plan, decision, allAttempts, routeStart, i)
			if rt.telemetryRecorder != nil {
				rt.telemetryRecorder.RecordCompletion(ctx, outcome)
			}
			return nil, fmt.Errorf("execute: %w", core.ErrProviderUnavailable)
		}
		// Retryable but retries exhausted → try next fallback
	}

	// Phase 8B: all deployments failed — build RouteOutcome and record telemetry
	outcome := rt.buildFailureOutcome(plan, decisions[len(decisions)-1], allAttempts, routeStart, len(decisions)-1)
	if rt.telemetryRecorder != nil {
		rt.telemetryRecorder.RecordCompletion(ctx, outcome)
	}
	return nil, fmt.Errorf("all deployments failed: %w", fmt.Errorf("%v: %w", lastErr, core.ErrAllFallbacksFailed))
}

// buildFailureOutcome creates a RouteOutcome for a failed routing path (Phase 8B).
// Used by Execute/ExecuteStream failure paths for telemetry recording (Task 4).
func (rt *Runtime) buildFailureOutcome(plan *RoutePlan, lastDecision RouteDecision, allAttempts []core.RouteAttempt, routeStart time.Time, deploymentIndex int) *core.RouteOutcome {
	nonSkippedCount := 0
	for _, a := range allAttempts {
		if !a.Skipped {
			nonSkippedCount++
		}
	}

	return &core.RouteOutcome{
		PrimaryDeploymentID: plan.Primary.DeploymentID,
		ActualDeploymentID:  lastDecision.DeploymentID,
		ProviderName:        lastDecision.ProviderName,
		ResolvedModel:       lastDecision.ResolvedModel,
		FallbackUsed:        deploymentIndex > 0,
		RetryCount:          nonSkippedCount - 1,
		Degraded:            lastDecision.Degraded,
		FinalStatus:         "error",
		TotalLatency:        time.Since(routeStart),
		Attempts:            allAttempts,
	}
}

// attemptWithRetries tries executing against a single deployment with retry logic.
// Phase 8B: returns attempt records alongside the response for RouteOutcome population.
func (rt *Runtime) attemptWithRetries(ctx context.Context, decision *RouteDecision, params providers.CompletionParams, retryPolicy RetryPolicy) (*providers.ChatCompletion, []core.RouteAttempt, error) {
	var attempts []core.RouteAttempt
	var lastErr error

	for attemptNum := 1; attemptNum <= retryPolicy.MaxRetries+1; attemptNum++ {
		if attemptNum > 1 {
			slog.Debug("retrying", "deployment", decision.DeploymentID, "attempt", attemptNum)
			if err := rt.backoff(ctx, attemptNum-1, retryPolicy); err != nil {
				return nil, attempts, err // context canceled
			}
		}

		start := time.Now()
		resp, err := decision.Executor.Completion(ctx, params)
		duration := time.Since(start)

		attempt := core.RouteAttempt{
			DeploymentID: decision.DeploymentID,
			ProviderName: decision.ProviderName,
			ModelID:      decision.ResolvedModel,
			AttemptNum:   attemptNum,
			Duration:     duration,
		}

		if err == nil {
			// Success
			attempts = append(attempts, attempt)
			return resp, attempts, nil
		}

		// Failed attempt
		errClass := ClassifyError(err)
		attempt.ErrorClass = ErrorClassString(errClass)
		attempt.ErrorMessage = err.Error()
		attempts = append(attempts, attempt)
		lastErr = err

		if errClass == ErrorClassNonRetryable {
			return nil, attempts, err
		}
		// Retryable — continue to next attempt
	}
	return nil, attempts, lastErr
}

// backoff waits with exponential backoff and full jitter, respecting context cancellation.
func (rt *Runtime) backoff(ctx context.Context, attempt int, rp RetryPolicy) error {
	if rp.BackoffInitial == 0 {
		return nil
	}
	maxDelay := math.Min(float64(rp.BackoffMax), float64(rp.BackoffInitial)*math.Pow(2, float64(attempt-1)))
	delay := time.Duration(rand.Float64() * maxDelay) //nolint:gosec

	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// reportHealth reports execution outcome to the health reporter if configured.
func (rt *Runtime) reportHealth(deploymentID string, providerType string, err error) {
	if rt.healthReporter == nil {
		return
	}
	id, parseErr := uuid.Parse(deploymentID)
	if parseErr != nil {
		return
	}
	if err == nil {
		rt.healthReporter.ReportSuccess(id, providerType)
	} else {
		rt.healthReporter.ReportFailure(id, providerType, err)
	}
}

// ensureUsageStreamOptions forces usage accounting for streaming requests.
// A client-supplied stream_options value must never be able to disable usage
// chunks, because that would silently skip budget/chargeback recording.
func ensureUsageStreamOptions(p providers.CompletionParams) providers.CompletionParams {
	p.StreamOptions = &providers.StreamOptions{IncludeUsage: true}
	return p
}

// recordUsage records token usage for the successful deployment.
// Phase 8B: accepts ctx for OTel trace correlation (detached in streaming) and outcome for route metadata.
// Phase 8: accepts gatewayCtx for integration_key_id and chargeback_tags flow.
func (rt *Runtime) recordUsage(ctx context.Context, principal core.Principal, workspaceID *uuid.UUID, decision *RouteDecision, resolvedModel *core.ResolvedModel, resp *providers.ChatCompletion, outcome *core.RouteOutcome, gatewayCtx core.GatewayContext) {
	event := &core.UsageEvent{
		UserID:         principal.ID,
		WorkspaceID:    workspaceID,
		ProviderName:   decision.ProviderName,
		ModelID:        decision.ResolvedModel,
		ConversationID: uuid.Nil,
		MessageID:      uuid.Nil,
		InputTokens:    resp.Usage.PromptTokens,
		OutputTokens:   resp.Usage.CompletionTokens,
	}
	if resolvedModel != nil && !resolvedModel.IsPassthrough {
		event.ProviderOfferingID = resolvedModel.OfferingID
		event.ModelFamilyID = resolvedModel.FamilyID
	}
	// Phase 8B: populate route metadata from outcome
	if outcome != nil {
		event.DeploymentID = outcome.ActualDeploymentID
		event.FallbackUsed = outcome.FallbackUsed
		event.RetryCount = outcome.RetryCount
		event.Degraded = outcome.Degraded
	}
	// Phase 8: populate integration_key_id and chargeback_tags from gateway context
	event.IntegrationKeyID = gatewayCtx.IntegrationKeyID
	event.ChargebackTags = gatewayCtx.ChargebackTags

	// Phase 8B: use provided context (detached in streaming, request context in sync)
	if err := rt.usageRecorder.Record(ctx, principal, event); err != nil {
		slog.Warn("failed to record usage", "error", err)
	}
}

// ExecuteStream performs a streaming completion.
// Preflight errors are returned directly. Stream errors are sent through StreamResult.Errors.
// Orchestrates the same flow as Execute, but returns channels for chunks and errors.
func (rt *Runtime) ExecuteStream(ctx context.Context, principal core.Principal, workspaceID *uuid.UUID, params providers.CompletionParams, gatewayCtx core.GatewayContext, toolIDs []string) (*StreamResult, error) {
	// Check router configured
	if rt.router == nil {
		return nil, fmt.Errorf("no router configured: %w", core.ErrNotConfigured)
	}

	// Preflight policy
	if rt.policy != nil {
		policyReq := &policy.Request{
			Principal:      principal,
			Model:          params.Model,
			WorkspaceID:    workspaceID,
			GatewayContext: gatewayCtx,
			ToolIDs:        toolIDs,
		}
		// Phase 9: Populate content inspection fields for GuardrailStage.
		// Inspect every role and every multimodal text part: restricting this to
		// role=="user" string content lets a caller evade a content filter by
		// putting the same text in a system message or content-part array.
		for _, msg := range params.Messages {
			if text := policy.ExtractText(msg.Content); text != "" {
				policyReq.UserMessages = append(policyReq.UserMessages, text)
			}
		}
		if params.MaxTokens != nil && *params.MaxTokens > 0 {
			policyReq.MaxTokens = params.MaxTokens
		}
		if err := rt.policy.EvaluatePreflight(ctx, policyReq); err != nil {
			return nil, fmt.Errorf("preflight policy: %w", err)
		}
	}

	// Resolve model identity
	var resolvedModel *core.ResolvedModel
	modelForPricing := params.Model
	if rt.resolver != nil {
		var err error
		resolvedModel, err = rt.resolver.Resolve(ctx, params.Model, workspaceID)
		if err != nil {
			return nil, fmt.Errorf("resolve model: %w", err)
		}
		// Use resolved composite ID for pricing validation (critical for alias→offering resolution)
		modelForPricing = resolvedModel.ProviderName + "/" + resolvedModel.UpstreamModelID
	}

	// Budget checks
	var budgetWarning string
	if rt.budgetChecker != nil {
		// Validate pricing (use resolved composite ID if available)
		if err := rt.budgetChecker.ValidatePricing(ctx, modelForPricing); err != nil {
			return nil, fmt.Errorf("pricing validation: %w", core.ErrPricingNotConfigured)
		}

		// Check budget (Phase 8: multi-scope)
		budgetResult, err := rt.budgetChecker.CheckBudgetMulti(ctx, principal, gatewayCtx)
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
		Resolved:    resolvedModel,
		Gateway:     gatewayCtx,
	}
	plan, err := rt.router.Route(ctx, routeReq)
	if err != nil {
		// Phase 8B: handle all-filtered-out case like Execute
		var filteredErr *FilteredRouteError
		if errors.As(err, &filteredErr) {
			routeStart := time.Now()
			var allAttempts []core.RouteAttempt
			for _, fc := range filteredErr.FilteredCandidates {
				allAttempts = append(allAttempts, core.RouteAttempt{
					DeploymentID: fc.DeploymentID,
					ProviderName: fc.ProviderName,
					ModelID:      fc.ModelID,
					AttemptNum:   0,
					Duration:     0,
					Skipped:      true,
					SkipReason:   fc.Reason,
				})
			}
			outcome := &core.RouteOutcome{
				PrimaryDeploymentID: "",
				ActualDeploymentID:  "",
				ProviderName:        "",
				ResolvedModel:       "",
				FallbackUsed:        false,
				RetryCount:          0,
				Degraded:            false,
				FinalStatus:         "error",
				TotalLatency:        time.Since(routeStart),
				Attempts:            allAttempts,
			}
			if rt.telemetryRecorder != nil {
				rt.telemetryRecorder.RecordCompletion(ctx, outcome)
			}
		}
		return nil, fmt.Errorf("route: %w", err)
	}

	// Try deployments with retry/fallback, but only BEFORE first chunk is forwarded
	// Phase 8B: convert filtered candidates to skipped RouteAttempt entries
	routeStart := time.Now()
	var allAttempts []core.RouteAttempt
	for _, fc := range plan.FilteredCandidates {
		allAttempts = append(allAttempts, core.RouteAttempt{
			DeploymentID: fc.DeploymentID,
			ProviderName: fc.ProviderName,
			ModelID:      fc.ModelID,
			AttemptNum:   0,
			Duration:     0,
			Skipped:      true,
			SkipReason:   fc.Reason,
		})
	}

	decisions := append([]RouteDecision{plan.Primary}, plan.Fallbacks...)
	var lastErr error

	for i, decision := range decisions {
		slog.Debug("attempting deployment (stream)", "deployment", decision.DeploymentID, "provider", decision.ProviderName, "index", i)

		// Post-route policy — FATAL on any error
		if rt.policy != nil {
			routeInfo := &policy.RouteInfo{
				ProviderName:  decision.ProviderName,
				ResolvedModel: decision.ResolvedModel,
				DeploymentID:  decision.DeploymentID,
			}
			policyReq := &policy.Request{
				Principal:      principal,
				Model:          params.Model,
				WorkspaceID:    workspaceID,
				GatewayContext: gatewayCtx,
				ToolIDs:        toolIDs,
			}
			if err := rt.policy.EvaluatePostRoute(ctx, policyReq, routeInfo); err != nil {
				// Phase 8B: build RouteOutcome and record telemetry for post-route policy denial
				outcome := rt.buildFailureOutcome(plan, decision, allAttempts, routeStart, i)
				if rt.telemetryRecorder != nil {
					rt.telemetryRecorder.RecordCompletion(ctx, outcome)
				}
				return nil, fmt.Errorf("post-route policy: %w", err)
			}
		}

		// Attempt stream with pre-chunk retry/fallback
		resolvedParams := params
		resolvedParams.Model = decision.ResolvedModel
		resolvedParams = ensureUsageStreamOptions(resolvedParams)

		stream, attempts, streamErr := rt.tryStreamWithRetries(ctx, &decision, resolvedParams, plan.RetryPolicy)
		allAttempts = append(allAttempts, attempts...)

		if streamErr == nil {
			// Success — build RouteOutcome for headers (Phase 8B)
			status := "success"
			if i > 0 {
				status = "fallback"
			}
			nonSkippedCount := 0
			for _, a := range allAttempts {
				if !a.Skipped {
					nonSkippedCount++
				}
			}

			outcome := &core.RouteOutcome{
				PrimaryDeploymentID: plan.Primary.DeploymentID,
				ActualDeploymentID:  decision.DeploymentID,
				ProviderName:        decision.ProviderName,
				ResolvedModel:       decision.ResolvedModel,
				FallbackUsed:        i > 0,
				RetryCount:          nonSkippedCount - 1,
				Degraded:            decision.Degraded,
				FinalStatus:         status,
				TotalLatency:        time.Since(routeStart), // routing time only, stream not drained yet
				Attempts:            allAttempts,
			}

			// Phase 8B: AnnotateRouting at routing time (before first byte)
			if rt.telemetryRecorder != nil {
				rt.telemetryRecorder.AnnotateRouting(ctx, outcome)
			}

			// Start forwarding goroutine with outcome (goroutine updates TotalLatency and calls RecordCompletion)
			result := rt.forwardStream(ctx, stream.firstChunk, stream.providerChunks, stream.providerErrors, &decision, principal, workspaceID, resolvedModel, budgetWarning, outcome, routeStart, gatewayCtx)
			result.RouteOutcome = outcome // Set on result for header injection
			return result, nil
		}

		// Failed before first chunk — check context first
		if ctx.Err() != nil {
			// Phase 8B: build RouteOutcome and record telemetry for context cancellation
			outcome := rt.buildFailureOutcome(plan, decision, allAttempts, routeStart, i)
			if rt.telemetryRecorder != nil {
				rt.telemetryRecorder.RecordCompletion(ctx, outcome)
			}
			return nil, ctx.Err()
		}

		rt.reportHealth(decision.DeploymentID, decision.ProviderType, streamErr)
		lastErr = streamErr

		class := ClassifyError(streamErr)
		slog.Debug("stream deployment failed", "deployment", decision.DeploymentID, "class", class)

		if class == ErrorClassNonRetryable {
			// Phase 8B: build RouteOutcome and record telemetry for non-retryable failure
			outcome := rt.buildFailureOutcome(plan, decision, allAttempts, routeStart, i)
			if rt.telemetryRecorder != nil {
				rt.telemetryRecorder.RecordCompletion(ctx, outcome)
			}
			return nil, fmt.Errorf("execute stream: %w", streamErr)
		}
		// Retryable but exhausted → try next fallback
	}

	// Phase 8B: all stream deployments failed — build RouteOutcome and record telemetry
	outcome := rt.buildFailureOutcome(plan, decisions[len(decisions)-1], allAttempts, routeStart, len(decisions)-1)
	if rt.telemetryRecorder != nil {
		rt.telemetryRecorder.RecordCompletion(ctx, outcome)
	}
	return nil, fmt.Errorf("all stream deployments failed: %w", fmt.Errorf("%v: %w", lastErr, core.ErrAllFallbacksFailed))
}

// streamSuccess holds the result of a successful stream connection.
type streamSuccess struct {
	firstChunk     providers.ChatCompletionChunk
	providerChunks <-chan providers.ChatCompletionChunk
	providerErrors <-chan error
}

// tryStreamWithRetries attempts streaming with retry, but only BEFORE first chunk is forwarded.
// Once a chunk is sent to the client, failure is terminal.
// Phase 8B: on success, returns stream channels and attempts (ExecuteStream builds outcome and starts forwarding).
func (rt *Runtime) tryStreamWithRetries(ctx context.Context, decision *RouteDecision, params providers.CompletionParams, retryPolicy RetryPolicy) (*streamSuccess, []core.RouteAttempt, error) {
	var attempts []core.RouteAttempt
	var lastErr error

	for attemptNum := 1; attemptNum <= retryPolicy.MaxRetries+1; attemptNum++ {
		if attemptNum > 1 {
			slog.Debug("retrying stream", "deployment", decision.DeploymentID, "attempt", attemptNum)
			if err := rt.backoff(ctx, attemptNum-1, retryPolicy); err != nil {
				return nil, attempts, err // context canceled
			}
		}

		start := time.Now()
		// Start stream and wait for first chunk (blocking, no select race).
		// Chunks are always sent before errors by well-behaved providers.
		// If ctx canceled, receive will unblock immediately.
		providerChunks, providerErrors := decision.Executor.CompletionStream(ctx, params)

		firstChunk, ok := <-providerChunks
		if ok {
			// Chunk received — commit to stream
			// Record successful connection attempt
			attempts = append(attempts, core.RouteAttempt{
				DeploymentID: decision.DeploymentID,
				ProviderName: decision.ProviderName,
				ModelID:      decision.ResolvedModel,
				AttemptNum:   attemptNum,
				Duration:     time.Since(start),
			})
			// Phase 8B: return channels for ExecuteStream to build outcome and start forwarding
			return &streamSuccess{
				firstChunk:     firstChunk,
				providerChunks: providerChunks,
				providerErrors: providerErrors,
			}, attempts, nil
		}

		// Channel closed without chunk — check for pre-chunk error
		startErr := <-providerErrors
		duration := time.Since(start)

		if ctx.Err() != nil {
			return nil, attempts, ctx.Err()
		}

		if startErr != nil {
			// Failed attempt
			errClass := ClassifyError(startErr)
			attempts = append(attempts, core.RouteAttempt{
				DeploymentID: decision.DeploymentID,
				ProviderName: decision.ProviderName,
				ModelID:      decision.ResolvedModel,
				AttemptNum:   attemptNum,
				Duration:     duration,
				ErrorClass:   ErrorClassString(errClass),
				ErrorMessage: startErr.Error(),
			})

			lastErr = startErr
			if errClass == ErrorClassNonRetryable {
				return nil, attempts, startErr
			}
			continue
		}

		// Empty stream
		attempts = append(attempts, core.RouteAttempt{
			DeploymentID: decision.DeploymentID,
			ProviderName: decision.ProviderName,
			ModelID:      decision.ResolvedModel,
			AttemptNum:   attemptNum,
			Duration:     duration,
			ErrorClass:   "non_retryable",
			ErrorMessage: "empty stream",
		})
		return nil, attempts, errors.New("empty stream")
	}

	// Return the raw last error (mirrors the sync attemptWithRetries path at the
	// bottom of the sync loop): the caller's decisions loop classifies it to
	// decide whether to advance to the next fallback. Wrapping it here with %v
	// erased the underlying ProviderError from the chain, so ClassifyError saw
	// a non-retryable default and streaming never fell back.
	return nil, attempts, lastErr
}

// forwardStream forwards a committed stream to the client after the first chunk is received.
// Failure after this point is terminal (broken stream). Reports health after drain completes.
// Phase 8B: accepts RouteOutcome (mutable) and start time. Goroutine updates outcome and calls RecordCompletion.
// Phase 8: accepts gatewayCtx for integration_key_id and chargeback_tags flow to usage recording.
func (rt *Runtime) forwardStream(ctx context.Context, firstChunk providers.ChatCompletionChunk, providerChunks <-chan providers.ChatCompletionChunk, providerErrors <-chan error, decision *RouteDecision, principal core.Principal, workspaceID *uuid.UUID, resolvedModel *core.ResolvedModel, budgetWarning string, outcome *core.RouteOutcome, outcomeStartTime time.Time, gatewayCtx core.GatewayContext) *StreamResult {
	outChunks := make(chan providers.ChatCompletionChunk, 10)
	outErrors := make(chan error, 1)

	go func() {
		defer close(outErrors)
		defer close(outChunks)

		// Drain errors concurrently
		errDone := make(chan struct{})
		var capturedErr error
		go func() {
			defer close(errDone)
			for err := range providerErrors {
				if err != nil && capturedErr == nil {
					capturedErr = err
				}
			}
		}()

		// Forward first chunk
		var promptTokens, completionTokens int
		if firstChunk.Usage != nil {
			promptTokens += firstChunk.Usage.PromptTokens
			completionTokens += firstChunk.Usage.CompletionTokens
		}

		// Phase 8B: context-aware send to unblock on handler early return
		// On cancel: stop forwarding to client but always fall through to cleanup
		canceled := false
		select {
		case outChunks <- firstChunk:
		case <-ctx.Done():
			canceled = true
		}

		// Forward remaining chunks (skip if already canceled)
		if !canceled {
			for chunk := range providerChunks {
				if chunk.Usage != nil {
					promptTokens += chunk.Usage.PromptTokens
					completionTokens += chunk.Usage.CompletionTokens
				}

				// Phase 8B: context-aware send
				select {
				case outChunks <- chunk:
				case <-ctx.Done():
					canceled = true
				}
				if canceled {
					break // stop forwarding but continue to cleanup
				}
			}
		}

		// Drain provider channels even after cancellation to prevent upstream goroutine leaks
		if canceled {
			for range providerChunks {
			}
		}

		<-errDone
		if capturedErr != nil && !canceled {
			outErrors <- capturedErr
		}

		// Phase 8B: detached context for post-drain work
		// Preserves OTel trace span but not cancellation signal, allowing DB writes to complete
		detachedCtx := trace.ContextWithSpan(context.Background(), trace.SpanFromContext(ctx))

		// Report health after stream completes (success if no error, failure if error)
		rt.reportHealth(decision.DeploymentID, decision.ProviderType, capturedErr)

		// Record usage with detached context
		// Phase 8: forwardStream already captures gatewayCtx in closure
		if rt.usageRecorder != nil && (promptTokens > 0 || completionTokens > 0) {
			rt.recordUsage(detachedCtx, principal, workspaceID, decision, resolvedModel, &providers.ChatCompletion{
				Usage: &providers.Usage{PromptTokens: promptTokens, CompletionTokens: completionTokens},
			}, outcome, gatewayCtx)
		}

		// Phase 8B: RecordCompletion after stream drain
		// outcome was passed to forwardStream and needs FinalStatus/TotalLatency updated
		if rt.telemetryRecorder != nil && outcome != nil {
			// Update outcome with post-drain timing and final status
			outcome.TotalLatency = time.Since(outcomeStartTime)
			if capturedErr != nil {
				outcome.FinalStatus = "error"
			}
			rt.telemetryRecorder.RecordCompletion(detachedCtx, outcome)
		}
	}()

	return &StreamResult{
		Chunks:        outChunks,
		Errors:        outErrors,
		BudgetWarning: budgetWarning,
		RouteOutcome:  nil, // TODO Phase 8B: populate after stream completes (requires mutable outcome or callback)
	}
}

// ListModels returns the list of available models from the catalog.
// Returns an empty slice if no catalog is configured.
func (rt *Runtime) ListModels(ctx context.Context) ([]core.ModelInfo, error) {
	if rt.catalog == nil {
		return []core.ModelInfo{}, nil
	}
	return rt.catalog.ListModels(ctx)
}

// GetModel returns detailed metadata for a specific model.
// Returns core.ErrNotConfigured if no catalog is configured.
// Returns core.ErrModelNotFound if the model doesn't exist (delegated from catalog).
func (rt *Runtime) GetModel(ctx context.Context, modelID string) (*core.ModelDetail, error) {
	if rt.catalog == nil {
		return nil, fmt.Errorf("no catalog configured: %w", core.ErrNotConfigured)
	}
	return rt.catalog.GetModel(ctx, modelID)
}

// ResolveModel resolves a model identifier (alias or composite ID) to typed catalog identity.
// Returns passthrough if no resolver is configured or no match found.
// Delegates to the injected ModelResolver.
func (rt *Runtime) ResolveModel(ctx context.Context, input string, workspaceID *uuid.UUID) (*core.ResolvedModel, error) {
	if rt.resolver == nil {
		// No resolver → passthrough via SplitModelID
		provider, model := core.SplitModelID(input)
		return &core.ResolvedModel{
			RawInput:        input,
			ProviderName:    provider,
			UpstreamModelID: model,
			IsPassthrough:   true,
		}, nil
	}
	return rt.resolver.Resolve(ctx, input, workspaceID)
}
