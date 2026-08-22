package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/policy"
)

// Mock implementations for testing

type mockPolicyEvaluator struct {
	preflightErr  error
	postRouteErr  error
	capturedReq   *policy.Request
	capturedRoute *policy.RouteInfo
}

func (m *mockPolicyEvaluator) EvaluatePreflight(_ context.Context, req *policy.Request) error {
	if m.capturedReq != nil {
		*m.capturedReq = *req
	}
	return m.preflightErr
}

func (m *mockPolicyEvaluator) EvaluatePostRoute(_ context.Context, req *policy.Request, route *policy.RouteInfo) error {
	if m.capturedRoute != nil {
		*m.capturedRoute = *route
	}
	return m.postRouteErr
}

type mockBudgetChecker struct {
	pricingErr error
	budget     core.BudgetResult
	budgetErr  error
}

func (m *mockBudgetChecker) ValidatePricing(_ context.Context, _ string) error {
	return m.pricingErr
}

func (m *mockBudgetChecker) CheckBudget(_ context.Context, _ core.Principal) (core.BudgetResult, error) {
	return m.budget, m.budgetErr
}

func (m *mockBudgetChecker) CheckBudgetMulti(_ context.Context, _ core.Principal, _ core.GatewayContext) (core.BudgetResult, error) {
	return m.budget, m.budgetErr
}

type mockRouter struct {
	decision    *RouteDecision
	fallbacks   []RouteDecision // optional ordered fallback chain
	err         error
	capturedReq *core.RouteRequest
}

func (m *mockRouter) Route(_ context.Context, req *core.RouteRequest) (*RoutePlan, error) {
	if m.capturedReq != nil {
		*m.capturedReq = *req
	}
	if m.err != nil {
		return nil, m.err
	}
	return &RoutePlan{
		Primary:     *m.decision,
		Fallbacks:   m.fallbacks,
		RetryPolicy: NoRetryPolicy(),
	}, nil
}

type mockModelResolver struct {
	resolved *core.ResolvedModel
	err      error
}

func (m *mockModelResolver) Resolve(_ context.Context, _ string, _ *uuid.UUID) (*core.ResolvedModel, error) {
	return m.resolved, m.err
}

type mockExecutor struct {
	completion *providers.ChatCompletion
	compErr    error
	chunks     []providers.ChatCompletionChunk
	streamErr  error
}

func (m *mockExecutor) Completion(_ context.Context, _ providers.CompletionParams) (*providers.ChatCompletion, error) {
	return m.completion, m.compErr
}

func (m *mockExecutor) CompletionStream(_ context.Context, _ providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	chunkCh := make(chan providers.ChatCompletionChunk, len(m.chunks))
	errCh := make(chan error, 1)

	for _, chunk := range m.chunks {
		chunkCh <- chunk
	}
	close(chunkCh)

	if m.streamErr != nil {
		errCh <- m.streamErr
	}
	close(errCh)

	return chunkCh, errCh
}

type mockUsageRecorder struct {
	recordedEvents []core.UsageEvent
	recordErr      error
}

func (m *mockUsageRecorder) Record(_ context.Context, _ core.Principal, event *core.UsageEvent) error {
	if m.recordedEvents != nil {
		m.recordedEvents = append(m.recordedEvents, *event)
	}
	return m.recordErr
}

type mockCatalog struct {
	models []core.ModelInfo
	err    error
}

func (m *mockCatalog) ListModels(_ context.Context) ([]core.ModelInfo, error) {
	return m.models, m.err
}

func (m *mockCatalog) GetModel(_ context.Context, modelID string) (*core.ModelDetail, error) {
	// Simple stub — return first model as detail or error
	if m.err != nil {
		return nil, m.err
	}
	if len(m.models) == 0 {
		return nil, core.ErrModelNotFound
	}
	// Convert first model to detail
	model := m.models[0]
	return &core.ModelDetail{
		ID:       model.ID,
		Name:     model.Name,
		Provider: model.Provider,
	}, nil
}

// Helper to create a basic principal
func testPrincipal() core.Principal {
	return core.Principal{
		ID:          uuid.New(),
		SubjectType: core.SubjectTypeUser,
		AuthMethod:  core.AuthMethodSession,
	}
}

// Helper to create basic completion params
func testParams() providers.CompletionParams {
	return providers.CompletionParams{
		Model: "test/model",
		Messages: []providers.Message{
			{Role: "user", Content: "test message"},
		},
	}
}

// Test: Preflight policy denial
func TestExecute_PreflightPolicyDenial(t *testing.T) {
	policyErr := fmt.Errorf("model denied: %w", policy.ErrPolicyDenied)
	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	rt := New(
		WithPolicy(&mockPolicyEvaluator{preflightErr: policyErr}),
		WithRouter(&mockRouter{decision: decision}),
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied, got %v", err)
	}
}

// Test: Pricing validation failure
func TestExecute_PricingValidationFailure(t *testing.T) {
	pricingErr := errors.New("model not priced")
	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	rt := New(
		WithBudgetChecker(&mockBudgetChecker{pricingErr: pricingErr}),
		WithRouter(&mockRouter{decision: decision}),
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, core.ErrPricingNotConfigured) {
		t.Errorf("expected ErrPricingNotConfigured, got %v", err)
	}
}

// Test: Budget exceeded
func TestExecute_BudgetExceeded(t *testing.T) {
	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	rt := New(
		WithBudgetChecker(&mockBudgetChecker{
			budget: core.BudgetResult{Exceeded: true},
		}),
		WithRouter(&mockRouter{decision: decision}),
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, core.ErrBudgetExceeded) {
		t.Errorf("expected ErrBudgetExceeded, got %v", err)
	}
}

// Test: Budget warning
func TestExecute_BudgetWarning(t *testing.T) {
	executor := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:    "test-123",
			Model: "test-model",
			Usage: &providers.Usage{PromptTokens: 10, CompletionTokens: 5},
		},
	}
	decision := &RouteDecision{
		Executor:      executor,
		ResolvedModel: "test-model",
		ProviderName:  "test-provider",
	}

	rt := New(
		WithBudgetChecker(&mockBudgetChecker{
			budget: core.BudgetResult{Exceeded: false, Warning: "Approaching limit (85% used)"},
		}),
		WithRouter(&mockRouter{decision: decision}),
	)

	result, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.BudgetWarning != "Approaching limit (85% used)" {
		t.Errorf("expected budget warning, got %q", result.BudgetWarning)
	}
}

// Test: Router failure (error preserved, not replaced with sentinel)
func TestExecute_RouterFailure(t *testing.T) {
	routeErr := fmt.Errorf("no provider found: %w", core.ErrRouteNotFound)
	rt := New(
		WithRouter(&mockRouter{err: routeErr}),
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, core.ErrRouteNotFound) {
		t.Errorf("expected ErrRouteNotFound, got %v", err)
	}
	if !strings.Contains(err.Error(), "no provider found") {
		t.Errorf("expected original error message, got %q", err.Error())
	}
}

// Test: Executor failure
func TestExecute_ExecutorFailure(t *testing.T) {
	execErr := errors.New("provider connection failed")
	executor := &mockExecutor{compErr: execErr}
	decision := &RouteDecision{
		Executor:      executor,
		ResolvedModel: "test-model",
		ProviderName:  "test-provider",
	}

	rt := New(
		WithRouter(&mockRouter{decision: decision}),
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, core.ErrProviderUnavailable) {
		t.Errorf("expected ErrProviderUnavailable, got %v", err)
	}
}

// Test: Successful non-streaming with usage recording
func TestExecute_Success(t *testing.T) {
	executor := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:    "test-123",
			Model: "resolved-model",
			Choices: []providers.Choice{
				{Message: providers.Message{Role: "assistant", Content: "Response"}},
			},
			Usage: &providers.Usage{PromptTokens: 10, CompletionTokens: 5},
		},
	}
	decision := &RouteDecision{
		Executor:      executor,
		ResolvedModel: "resolved-model",
		ProviderName:  "test-provider",
	}

	usageRecorder := &mockUsageRecorder{recordedEvents: []core.UsageEvent{}}
	rt := New(
		WithRouter(&mockRouter{decision: decision}),
		WithUsageRecorder(usageRecorder),
	)

	result, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Response == nil {
		t.Fatal("expected response, got nil")
	}
	if result.Response.ID != "test-123" {
		t.Errorf("expected ID test-123, got %q", result.Response.ID)
	}

	// Verify usage was recorded
	if len(usageRecorder.recordedEvents) != 1 {
		t.Fatalf("expected 1 usage event, got %d", len(usageRecorder.recordedEvents))
	}
	event := usageRecorder.recordedEvents[0]
	if event.ProviderName != "test-provider" {
		t.Errorf("expected provider test-provider, got %q", event.ProviderName)
	}
	if event.ModelID != "resolved-model" {
		t.Errorf("expected model resolved-model, got %q", event.ModelID)
	}
	if event.InputTokens != 10 {
		t.Errorf("expected 10 input tokens, got %d", event.InputTokens)
	}
	if event.OutputTokens != 5 {
		t.Errorf("expected 5 output tokens, got %d", event.OutputTokens)
	}
}

// Test: degraded routing state flows from the route decision into the recorded
// usage event so route_metadata JSONB reflects true degraded routes (Phase 8B Task 8).
func TestExecute_DegradedRouteRecordedInUsage(t *testing.T) {
	executor := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:    "test-123",
			Model: "resolved-model",
			Choices: []providers.Choice{
				{Message: providers.Message{Role: "assistant", Content: "Response"}},
			},
			Usage: &providers.Usage{PromptTokens: 10, CompletionTokens: 5},
		},
	}
	decision := &RouteDecision{
		Executor:      executor,
		ResolvedModel: "resolved-model",
		ProviderName:  "test-provider",
		Degraded:      true,
	}

	usageRecorder := &mockUsageRecorder{recordedEvents: []core.UsageEvent{}}
	rt := New(
		WithRouter(&mockRouter{decision: decision}),
		WithUsageRecorder(usageRecorder),
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(usageRecorder.recordedEvents) != 1 {
		t.Fatalf("expected 1 usage event, got %d", len(usageRecorder.recordedEvents))
	}
	if !usageRecorder.recordedEvents[0].Degraded {
		t.Error("expected recorded usage event to carry Degraded=true from route decision")
	}
}

// Test: Nil policy evaluator skipped
func TestExecute_NilPolicyEvaluatorSkipped(t *testing.T) {
	executor := &mockExecutor{
		completion: &providers.ChatCompletion{ID: "test"},
	}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	rt := New(
		WithRouter(&mockRouter{decision: decision}),
		// No policy evaluator
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("expected success with nil policy evaluator, got %v", err)
	}
}

// Test: Nil budget checker skipped
func TestExecute_NilBudgetCheckerSkipped(t *testing.T) {
	executor := &mockExecutor{
		completion: &providers.ChatCompletion{ID: "test"},
	}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	rt := New(
		WithRouter(&mockRouter{decision: decision}),
		// No budget checker
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("expected success with nil budget checker, got %v", err)
	}
}

// Test: Nil usage recorder skipped
func TestExecute_NilUsageRecorderSkipped(t *testing.T) {
	executor := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:    "test",
			Usage: &providers.Usage{PromptTokens: 10, CompletionTokens: 5},
		},
	}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	rt := New(
		WithRouter(&mockRouter{decision: decision}),
		// No usage recorder
	)

	result, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Response.Usage == nil {
		t.Error("response should still have usage even without recorder")
	}
}

// Test: Params not mutated
func TestExecute_ParamsNotMutated(t *testing.T) {
	executor := &mockExecutor{
		completion: &providers.ChatCompletion{ID: "test"},
	}
	decision := &RouteDecision{
		Executor:      executor,
		ResolvedModel: "resolved-different",
		ProviderName:  "test",
	}

	rt := New(
		WithRouter(&mockRouter{decision: decision}),
	)

	params := testParams()
	originalModel := params.Model

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, params, core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if params.Model != originalModel {
		t.Errorf("params.Model was mutated: expected %q, got %q", originalModel, params.Model)
	}
}

// Test: Nil router returns ErrNotConfigured
func TestExecute_NilRouter(t *testing.T) {
	rt := New(
		// No router
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected error with nil router, got nil")
	}
	if !errors.Is(err, core.ErrNotConfigured) {
		t.Errorf("expected ErrNotConfigured, got %v", err)
	}
}

// Test: Successful streaming
func TestExecuteStream_Success(t *testing.T) {
	executor := &mockExecutor{
		chunks: []providers.ChatCompletionChunk{
			{
				ID:    "test-123",
				Model: "test-model",
				Choices: []providers.ChunkChoice{
					{Delta: providers.ChunkDelta{Content: "Hello"}},
				},
			},
			{
				ID:    "test-123",
				Model: "test-model",
				Choices: []providers.ChunkChoice{
					{Delta: providers.ChunkDelta{Content: " world"}},
				},
			},
			{
				ID:    "test-123",
				Model: "test-model",
				Choices: []providers.ChunkChoice{
					{Delta: providers.ChunkDelta{}, FinishReason: "stop"},
				},
				Usage: &providers.Usage{PromptTokens: 5, CompletionTokens: 3},
			},
		},
	}
	decision := &RouteDecision{
		Executor:      executor,
		ResolvedModel: "test-model",
		ProviderName:  "test-provider",
	}

	usageRecorder := &mockUsageRecorder{recordedEvents: []core.UsageEvent{}}
	rt := New(
		WithRouter(&mockRouter{decision: decision}),
		WithUsageRecorder(usageRecorder),
	)

	result, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Collect all chunks
	var chunks []providers.ChatCompletionChunk
	for chunk := range result.Chunks {
		chunks = append(chunks, chunk)
	}

	if len(chunks) != 3 {
		t.Errorf("expected 3 chunks, got %d", len(chunks))
	}

	// Check for errors
	for err := range result.Errors {
		t.Errorf("unexpected error in stream: %v", err)
	}

	// Verify usage was recorded
	if len(usageRecorder.recordedEvents) != 1 {
		t.Fatalf("expected 1 usage event, got %d", len(usageRecorder.recordedEvents))
	}
	event := usageRecorder.recordedEvents[0]
	if event.InputTokens != 5 {
		t.Errorf("expected 5 input tokens, got %d", event.InputTokens)
	}
	if event.OutputTokens != 3 {
		t.Errorf("expected 3 output tokens, got %d", event.OutputTokens)
	}
}

// Test: Stream with executor error
func TestExecuteStream_ExecutorError(t *testing.T) {
	streamErr := errors.New("stream failed")
	executor := &mockExecutor{
		chunks: []providers.ChatCompletionChunk{
			{
				ID:    "test-123",
				Model: "test-model",
				Choices: []providers.ChunkChoice{
					{Delta: providers.ChunkDelta{Content: "Partial"}},
				},
			},
		},
		streamErr: streamErr,
	}
	decision := &RouteDecision{
		Executor:      executor,
		ResolvedModel: "test-model",
		ProviderName:  "test-provider",
	}

	rt := New(
		WithRouter(&mockRouter{decision: decision}),
	)

	result, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected preflight error: %v", err)
	}

	// Drain chunks
	var chunkCount int
	for range result.Chunks {
		chunkCount++
	}
	if chunkCount != 1 {
		t.Errorf("expected 1 chunk before error, got %d", chunkCount)
	}

	// Check for error
	var receivedErr error
	for err := range result.Errors {
		receivedErr = err
	}
	if receivedErr == nil {
		t.Fatal("expected error in Errors channel, got nil")
	}
	// Error is now wrapped as ProviderError by executor, check it contains original
	if !errors.Is(receivedErr, streamErr) {
		t.Errorf("expected error wrapping %v, got %v", streamErr, receivedErr)
	}
}

// Test: Stream channel close ordering
func TestExecuteStream_ChannelCloseOrdering(t *testing.T) {
	executor := &mockExecutor{
		chunks: []providers.ChatCompletionChunk{
			{ID: "test", Model: "test", Usage: &providers.Usage{}},
		},
	}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	rt := New(
		WithRouter(&mockRouter{decision: decision}),
	)

	result, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Drain chunks
	for range result.Chunks {
	}

	// Chunks channel should be closed now
	// Errors channel should also be closed (or closeable)
	errCount := 0
	for range result.Errors {
		errCount++
	}
	// Success case: no errors emitted, channel just closes
	if errCount != 0 {
		t.Errorf("expected 0 errors on success, got %d", errCount)
	}
}

// Test: Concurrent channel consumption (no deadlock)
func TestExecuteStream_ConcurrentChannelConsumption(t *testing.T) {
	// Chunks are sent to buffered channel before errors. The runtime blocks on chunk
	// receive (no select), so chunks always win — deterministic, no deadlock.
	executor := &mockExecutor{
		chunks: []providers.ChatCompletionChunk{
			{ID: "test", Model: "test"},
		},
		streamErr: fmt.Errorf("early error"),
	}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	rt := New(
		WithRouter(&mockRouter{decision: decision}),
	)

	result, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("expected stream commit (chunk received first), got error: %v", err)
	}

	// Drain both channels to verify no deadlock
	for range result.Chunks {
	}
	for range result.Errors {
	}
}

// Test: Multiple provider errors don't deadlock
func TestExecuteStream_MultipleProviderErrors(t *testing.T) {
	// Manually create channels to send multiple errors
	chunkCh := make(chan providers.ChatCompletionChunk, 1)
	errCh := make(chan error, 3) // Unbuffered would block on second error before the fix

	chunkCh <- providers.ChatCompletionChunk{ID: "test", Model: "test"}
	close(chunkCh)

	// Send multiple errors (provider misbehavior)
	errCh <- fmt.Errorf("error 1")
	errCh <- fmt.Errorf("error 2")
	errCh <- fmt.Errorf("error 3")
	close(errCh)

	// Custom executor with pre-built channels
	customExecutor := &customChannelExecutor{chunks: chunkCh, errors: errCh}

	decision := &RouteDecision{
		Executor:      customExecutor,
		ResolvedModel: "test",
		ProviderName:  "test",
	}

	rt := New(WithRouter(&mockRouter{decision: decision}))

	result, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected preflight error: %v", err)
	}

	// Drain chunks
	for range result.Chunks {
	}

	// Drain errors — only first error should be forwarded
	errorCount := 0
	var receivedErr error
	for err := range result.Errors {
		errorCount++
		receivedErr = err
	}

	if errorCount != 1 {
		t.Errorf("expected 1 error forwarded, got %d", errorCount)
	}
	if receivedErr == nil {
		t.Fatal("expected first error to be forwarded")
	}
	// Error is now wrapped as ProviderError by executor
	if receivedErr == nil {
		t.Fatal("expected error to be forwarded")
	}
}

// customChannelExecutor allows injecting pre-built channels for testing edge cases
type customChannelExecutor struct {
	chunks <-chan providers.ChatCompletionChunk
	errors <-chan error
}

func (c *customChannelExecutor) Completion(_ context.Context, _ providers.CompletionParams) (*providers.ChatCompletion, error) {
	return nil, fmt.Errorf("not implemented")
}

func (c *customChannelExecutor) CompletionStream(_ context.Context, _ providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	return c.chunks, c.errors
}

// Test: ListModels with nil catalog
func TestListModels_NilCatalog(t *testing.T) {
	rt := New()
	models, err := rt.ListModels(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if models == nil {
		t.Error("expected empty slice, got nil")
	}
	if len(models) != 0 {
		t.Errorf("expected empty slice, got %d models", len(models))
	}
}

// Test: ListModels delegates to catalog
func TestListModels_DelegatesToCatalog(t *testing.T) {
	catalog := &mockCatalog{
		models: []core.ModelInfo{
			{ID: "test/model", Name: "Test Model", Provider: "test"},
		},
	}

	rt := New(WithCatalog(catalog))
	models, err := rt.ListModels(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(models) != 1 {
		t.Errorf("expected 1 model, got %d", len(models))
	}
	if models[0].ID != "test/model" {
		t.Errorf("expected test/model, got %q", models[0].ID)
	}
}

// Test: Post-route policy denial
func TestExecute_PostRoutePolicyDenial(t *testing.T) {
	postRouteErr := fmt.Errorf("provider denied: %w", policy.ErrPolicyDenied)
	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test-provider"}

	rt := New(
		WithPolicy(&mockPolicyEvaluator{postRouteErr: postRouteErr}),
		WithRouter(&mockRouter{decision: decision}),
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied, got %v", err)
	}
}

// Test: Preflight passes, post-route denies
func TestExecute_PreflightPassesPostRouteDenies(t *testing.T) {
	postRouteErr := fmt.Errorf("provider check failed: %w", policy.ErrPolicyDenied)
	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	rt := New(
		WithPolicy(&mockPolicyEvaluator{
			preflightErr: nil, // preflight passes
			postRouteErr: postRouteErr,
		}),
		WithRouter(&mockRouter{decision: decision}),
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected post-route error, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied from post-route, got %v", err)
	}
}

// Test: WorkspaceID flows through to policy request
func TestExecute_WorkspaceIDFlowsThrough(t *testing.T) {
	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	capturedReq := &policy.Request{}
	rt := New(
		WithPolicy(&mockPolicyEvaluator{capturedReq: capturedReq}),
		WithRouter(&mockRouter{decision: decision}),
	)

	workspaceID := uuid.New()
	_, err := rt.Execute(context.Background(), testPrincipal(), &workspaceID, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if capturedReq.WorkspaceID == nil {
		t.Fatal("expected workspaceID to be captured, got nil")
	}
	if *capturedReq.WorkspaceID != workspaceID {
		t.Errorf("expected workspaceID %s, got %s", workspaceID, *capturedReq.WorkspaceID)
	}
}

// Test: Post-route receives RouteInfo
func TestExecute_PostRouteReceivesRouteInfo(t *testing.T) {
	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	decision := &RouteDecision{
		Executor:      executor,
		ResolvedModel: "resolved-test-model",
		ProviderName:  "test-provider-name",
	}

	capturedRoute := &policy.RouteInfo{}
	rt := New(
		WithPolicy(&mockPolicyEvaluator{capturedRoute: capturedRoute}),
		WithRouter(&mockRouter{decision: decision}),
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if capturedRoute.ProviderName != "test-provider-name" {
		t.Errorf("expected provider test-provider-name, got %q", capturedRoute.ProviderName)
	}
	if capturedRoute.ResolvedModel != "resolved-test-model" {
		t.Errorf("expected model resolved-test-model, got %q", capturedRoute.ResolvedModel)
	}
}

// Test: Stream preflight policy denial
func TestExecuteStream_PreflightPolicyDenial(t *testing.T) {
	preflightErr := fmt.Errorf("model denied: %w", policy.ErrPolicyDenied)
	executor := &mockExecutor{
		chunks: []providers.ChatCompletionChunk{{ID: "test"}},
	}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	rt := New(
		WithPolicy(&mockPolicyEvaluator{preflightErr: preflightErr}),
		WithRouter(&mockRouter{decision: decision}),
	)

	_, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected preflight error, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied, got %v", err)
	}
}

// Test: Stream post-route policy denial
func TestExecuteStream_PostRoutePolicyDenial(t *testing.T) {
	postRouteErr := fmt.Errorf("provider denied: %w", policy.ErrPolicyDenied)
	executor := &mockExecutor{
		chunks: []providers.ChatCompletionChunk{{ID: "test"}},
	}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	rt := New(
		WithPolicy(&mockPolicyEvaluator{postRouteErr: postRouteErr}),
		WithRouter(&mockRouter{decision: decision}),
	)

	_, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected post-route error, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied from post-route, got %v", err)
	}
}

// Test: Stream post-route policy denial emits completion telemetry (Phase 8B AC#2)
func TestExecuteStream_PostRoutePolicyDenialRecordsTelemetry(t *testing.T) {
	postRouteErr := fmt.Errorf("provider denied: %w", policy.ErrPolicyDenied)
	executor := &mockExecutor{
		chunks: []providers.ChatCompletionChunk{{ID: "test"}},
	}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	recorder := &mockTelemetryRecorder{}
	rt := New(
		WithPolicy(&mockPolicyEvaluator{postRouteErr: postRouteErr}),
		WithRouter(&mockRouter{decision: decision}),
		WithTelemetryRecorder(recorder),
	)

	_, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected post-route error, got nil")
	}
	if recorder.completionCalls() != 1 {
		t.Errorf("expected exactly 1 RecordCompletion on streaming post-route policy denial, got %d", recorder.completionCalls())
	}
}

// Test: Full pipeline integration (preflight + post-route with mock stages)
func TestExecute_FullPipelineIntegration(t *testing.T) {
	// Create real pipeline with mock stages
	// Note: Would import internal/platform/aigateway for real stages, but that creates circular dependency
	// This test verifies the runtime's policy integration, not the stage implementations
	preflightStage := &mockStage{name: "workspace_invoke", err: nil}
	postRouteStage := &mockPostRouteStage{name: "provider_use", err: nil}
	pipeline := policy.NewPipeline(
		policy.WithPreflightStages(preflightStage),
		policy.WithPostRouteStages(postRouteStage),
	)

	executor := &mockExecutor{
		completion: &providers.ChatCompletion{
			ID:    "test-123",
			Model: "test-model",
			Usage: &providers.Usage{PromptTokens: 10, CompletionTokens: 5},
		},
	}
	decision := &RouteDecision{
		Executor:      executor,
		ResolvedModel: "resolved-model",
		ProviderName:  "test-provider",
	}

	rt := New(
		WithRouter(&mockRouter{decision: decision}),
		WithPolicy(pipeline),
	)

	workspaceID := uuid.New()
	result, err := rt.Execute(context.Background(), testPrincipal(), &workspaceID, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("expected success with full pipeline, got %v", err)
	}
	if result.Response == nil {
		t.Fatal("expected response, got nil")
	}
	if result.Response.ID != "test-123" {
		t.Errorf("expected ID test-123, got %q", result.Response.ID)
	}
}

// Test: Full pipeline preflight denial
func TestExecute_FullPipelinePreflightDenial(t *testing.T) {
	preflightErr := fmt.Errorf("workspace denied: %w", policy.ErrPolicyDenied)
	preflightStage := &mockStage{name: "workspace_invoke", err: preflightErr}
	postRouteStage := &mockPostRouteStage{name: "provider_use", err: nil}

	pipeline := policy.NewPipeline(
		policy.WithPreflightStages(preflightStage),
		policy.WithPostRouteStages(postRouteStage),
	)

	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	decision := &RouteDecision{
		Executor:      executor,
		ResolvedModel: "test",
		ProviderName:  "test",
	}

	rt := New(
		WithRouter(&mockRouter{decision: decision}),
		WithPolicy(pipeline),
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected preflight error, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied, got %v", err)
	}
}

// Test: Full pipeline post-route denial
func TestExecute_FullPipelinePostRouteDenial(t *testing.T) {
	postRouteErr := fmt.Errorf("provider denied: %w", policy.ErrPolicyDenied)
	preflightStage := &mockStage{name: "model_use", err: nil}
	postRouteStage := &mockPostRouteStage{name: "provider_use", err: postRouteErr}

	pipeline := policy.NewPipeline(
		policy.WithPreflightStages(preflightStage),
		policy.WithPostRouteStages(postRouteStage),
	)

	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	decision := &RouteDecision{
		Executor:      executor,
		ResolvedModel: "test",
		ProviderName:  "restricted-provider",
	}

	rt := New(
		WithRouter(&mockRouter{decision: decision}),
		WithPolicy(pipeline),
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected post-route error, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied, got %v", err)
	}
}

// Test: Full pipeline with checker error
func TestExecute_FullPipelineCheckerError(t *testing.T) {
	checkerErr := errors.New("ReBAC connection failed")
	preflightStage := &mockStage{name: "model_use", err: checkerErr}
	pipeline := policy.NewPipeline(
		policy.WithPreflightStages(preflightStage),
	)

	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	decision := &RouteDecision{
		Executor:      executor,
		ResolvedModel: "test",
		ProviderName:  "test",
	}

	rt := New(
		WithRouter(&mockRouter{decision: decision}),
		WithPolicy(pipeline),
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected checker error, got nil")
	}
	if !errors.Is(err, checkerErr) {
		t.Errorf("expected wrapped checker error, got %v", err)
	}
}

// Test: RouteRequest fields flow through to router
func TestExecute_RouteRequestFieldsFlowThrough(t *testing.T) {
	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	capturedReq := &core.RouteRequest{}
	rt := New(
		WithRouter(&mockRouter{decision: decision, capturedReq: capturedReq}),
	)

	principal := testPrincipal()
	workspaceID := uuid.New()
	params := testParams()
	params.Model = "gemini/models/gemini-2.5-flash"

	_, err := rt.Execute(context.Background(), principal, &workspaceID, params, core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if capturedReq.Principal.ID != principal.ID {
		t.Errorf("Principal.ID mismatch: expected %s, got %s", principal.ID, capturedReq.Principal.ID)
	}
	if capturedReq.WorkspaceID == nil {
		t.Fatal("expected non-nil WorkspaceID")
	}
	if *capturedReq.WorkspaceID != workspaceID {
		t.Errorf("WorkspaceID mismatch: expected %s, got %s", workspaceID, *capturedReq.WorkspaceID)
	}
	if capturedReq.Model != "gemini/models/gemini-2.5-flash" {
		t.Errorf("Model mismatch: expected gemini/models/gemini-2.5-flash, got %q", capturedReq.Model)
	}
}

// Test: Router error is preserved (not replaced with sentinel)
func TestExecute_RouterErrorPreserved(t *testing.T) {
	routerErr := fmt.Errorf("no candidates for model openai/gpt-4o: %w", core.ErrRouteNotFound)
	rt := New(
		WithRouter(&mockRouter{err: routerErr}),
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, core.ErrRouteNotFound) {
		t.Errorf("expected ErrRouteNotFound to be matchable, got %v", err)
	}
	if !strings.Contains(err.Error(), "no candidates for model openai/gpt-4o") {
		t.Errorf("expected router's detailed error message, got %q", err.Error())
	}
}

// mockStage and mockPostRouteStage for integration tests (re-declared here to avoid cross-package dependency)
type mockStage struct {
	name string
	err  error
}

func (m *mockStage) Name() string {
	return m.name
}

func (m *mockStage) Evaluate(_ context.Context, _ *policy.Request) error {
	return m.err
}

type mockPostRouteStage struct {
	name string
	err  error
}

func (m *mockPostRouteStage) Name() string {
	return m.name
}

func (m *mockPostRouteStage) Evaluate(_ context.Context, _ *policy.Request, _ *policy.RouteInfo) error {
	return m.err
}

func TestExecute_GatewayContextFlowsThrough(t *testing.T) {
	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	capturedReq := &policy.Request{}
	rt := New(
		WithPolicy(&mockPolicyEvaluator{capturedReq: capturedReq}),
		WithRouter(&mockRouter{decision: decision}),
	)

	endpointID := uuid.New()
	workspaceID := uuid.New()
	gatewayCtx := core.GatewayContext{
		RequestMode: core.ModeWorkspaceScoped,
		EndpointID:  &endpointID,
		WorkspaceID: &workspaceID,
	}

	_, err := rt.Execute(context.Background(), testPrincipal(), &workspaceID, testParams(), gatewayCtx, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if capturedReq.GatewayContext.RequestMode != core.ModeWorkspaceScoped {
		t.Errorf("expected ModeWorkspaceScoped, got %q", capturedReq.GatewayContext.RequestMode)
	}
	if capturedReq.GatewayContext.EndpointID == nil {
		t.Fatal("expected non-nil EndpointID")
	}
	if *capturedReq.GatewayContext.EndpointID != endpointID {
		t.Errorf("EndpointID mismatch")
	}
}

func TestExecute_ToolIDsFlowThrough(t *testing.T) {
	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	capturedReq := &policy.Request{}
	rt := New(
		WithPolicy(&mockPolicyEvaluator{capturedReq: capturedReq}),
		WithRouter(&mockRouter{decision: decision}),
	)

	toolIDs := []string{"weather_lookup", "calculator"}
	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, toolIDs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(capturedReq.ToolIDs) != 2 {
		t.Errorf("expected 2 tool IDs, got %d", len(capturedReq.ToolIDs))
	}
	if capturedReq.ToolIDs[0] != "weather_lookup" {
		t.Errorf("expected weather_lookup, got %q", capturedReq.ToolIDs[0])
	}
}

func TestExecute_DeploymentIDFlowsToRouteInfo(t *testing.T) {
	executor := &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}}
	deploymentID := uuid.New().String()
	decision := &RouteDecision{
		Executor:      executor,
		ResolvedModel: "test-model",
		ProviderName:  "test-provider",
		DeploymentID:  deploymentID,
	}

	// Mock that only captures post-route RouteInfo
	type postRouteOnlyMock struct {
		capturedRoute *policy.RouteInfo
	}
	mock := &postRouteOnlyMock{capturedRoute: &policy.RouteInfo{}}
	
	rt := New(
		WithRouter(&mockRouter{decision: decision}),
		WithPolicy(&mockPolicyEvaluator{capturedRoute: mock.capturedRoute}),
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if mock.capturedRoute.DeploymentID != deploymentID {
		t.Errorf("expected deployment ID %s, got %s", deploymentID, mock.capturedRoute.DeploymentID)
	}
}

func TestExecuteStream_GatewayContextFlowsThrough(t *testing.T) {
	executor := &mockExecutor{
		chunks: []providers.ChatCompletionChunk{
			{ID: "test"},
		},
	}
	decision := &RouteDecision{Executor: executor, ResolvedModel: "test", ProviderName: "test"}

	capturedReq := &policy.Request{}
	rt := New(
		WithPolicy(&mockPolicyEvaluator{capturedReq: capturedReq}),
		WithRouter(&mockRouter{decision: decision}),
	)

	endpointID := uuid.New()
	gatewayCtx := core.GatewayContext{
		RequestMode: core.ModeUserPersonal,
		EndpointID:  &endpointID,
	}

	_, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams(), gatewayCtx, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if capturedReq.GatewayContext.RequestMode != core.ModeUserPersonal {
		t.Errorf("expected ModeUserPersonal, got %q", capturedReq.GatewayContext.RequestMode)
	}
}

func TestExecute_WithResolver_ResolveBeforeRouting(t *testing.T) {
	offeringUUID := uuid.New()
	familyUUID := uuid.New()

	mockResolver := &mockModelResolver{
		resolved: &core.ResolvedModel{
			RawInput:        "gpt-4o",
			OfferingID:      &offeringUUID,
			FamilyID:        &familyUUID,
			ProviderName:    "openai",
			UpstreamModelID: "gpt-4o",
			IsPassthrough:   false,
		},
	}

	var capturedRouteReq core.RouteRequest
	mockRouter := &mockRouter{
		decision: &RouteDecision{
			Executor:      &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}},
			ResolvedModel: "gpt-4o",
			ProviderName:  "openai",
			DeploymentID:  "dep-1",
		},
		capturedReq: &capturedRouteReq,
	}

	rt := New(
		WithRouter(mockRouter),
		WithResolver(mockResolver),
	)

	principal := core.Principal{ID: uuid.New(), SubjectType: core.SubjectTypeUser, AuthMethod: core.AuthMethodSession}
	params := providers.CompletionParams{Model: "gpt-4o"}

	_, err := rt.Execute(context.Background(), principal, nil, params, core.GatewayContext{RequestMode: core.ModeUserPersonal}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify Resolved was set on RouteRequest
	if capturedRouteReq.Resolved == nil {
		t.Fatal("expected non-nil Resolved on RouteRequest")
	}
	if capturedRouteReq.Resolved.ProviderName != "openai" {
		t.Errorf("expected openai, got %q", capturedRouteReq.Resolved.ProviderName)
	}
}

func TestExecute_WithResolver_AmbiguousError(t *testing.T) {
	mockResolver := &mockModelResolver{
		err: core.ErrAliasAmbiguous,
	}

	mockRouter := &mockRouter{
		decision: &RouteDecision{
			Executor: &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}},
		},
	}

	rt := New(
		WithRouter(mockRouter),
		WithResolver(mockResolver),
	)

	principal := core.Principal{ID: uuid.New(), SubjectType: core.SubjectTypeUser, AuthMethod: core.AuthMethodSession}
	params := providers.CompletionParams{Model: "gpt-4o"}

	_, err := rt.Execute(context.Background(), principal, nil, params, core.GatewayContext{RequestMode: core.ModeUserPersonal}, nil)
	if err == nil {
		t.Fatal("expected error for ambiguous alias")
	}
	if !errors.Is(err, core.ErrAliasAmbiguous) {
		t.Errorf("expected ErrAliasAmbiguous, got %v", err)
	}
}

func TestExecute_WithResolver_NilResolverFallback(t *testing.T) {
	mockRouter := &mockRouter{
		decision: &RouteDecision{
			Executor:      &mockExecutor{completion: &providers.ChatCompletion{ID: "test"}},
			ResolvedModel: "gpt-4o",
			ProviderName:  "openai",
		},
	}

	rt := New(
		WithRouter(mockRouter),
		// No resolver — should fall through to SplitModelID
	)

	principal := core.Principal{ID: uuid.New(), SubjectType: core.SubjectTypeUser, AuthMethod: core.AuthMethodSession}
	params := providers.CompletionParams{Model: "openai/gpt-4o"}

	_, err := rt.Execute(context.Background(), principal, nil, params, core.GatewayContext{RequestMode: core.ModeUserPersonal}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRouteDecision_HasDegraded(t *testing.T) {
	decision := RouteDecision{
		ProviderName: "gemini",
		DeploymentID: "deploy-123",
		Degraded:     true,
	}

	if !decision.Degraded {
		t.Error("expected Degraded to be true")
	}
}

func TestRoutePlan_HasFilteredCandidates(t *testing.T) {
	plan := RoutePlan{
		Primary: RouteDecision{DeploymentID: "primary-deploy"},
		FilteredCandidates: []core.FilteredCandidate{
			{
				DeploymentID: "filtered-deploy-1",
				ProviderName: "openai",
				FilterName:   "health",
				Reason:       "unhealthy",
			},
		},
	}

	if len(plan.FilteredCandidates) != 1 {
		t.Errorf("expected 1 filtered candidate, got %d", len(plan.FilteredCandidates))
	}
	if plan.FilteredCandidates[0].Reason != "unhealthy" {
		t.Errorf("expected unhealthy reason, got %q", plan.FilteredCandidates[0].Reason)
	}
}

// Phase 8B RouteOutcome population tests

func TestExecute_PopulatesRouteOutcomeWithAttempts(t *testing.T) {
	mockRouter := &mockRouter{
		decision: &RouteDecision{
			Executor:      &mockExecutor{completion: &providers.ChatCompletion{Usage: &providers.Usage{PromptTokens: 10, CompletionTokens: 20}}},
			DeploymentID:  "deploy-123",
			ProviderName:  "gemini",
			ResolvedModel: "models/gemini-2.5-flash",
			Degraded:      false,
		},
	}

	rt := New(WithRouter(mockRouter))
	principal := core.Principal{ID: uuid.New(), SubjectType: core.SubjectTypeUser, AuthMethod: core.AuthMethodSession}
	params := providers.CompletionParams{Model: "gemini/gemini-2.5-flash"}

	result, err := rt.Execute(context.Background(), principal, nil, params, core.GatewayContext{RequestMode: core.ModeUserPersonal}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.RouteOutcome == nil {
		t.Fatal("expected non-nil RouteOutcome")
	}
	if result.RouteOutcome.ProviderName != "gemini" {
		t.Errorf("expected provider gemini, got %s", result.RouteOutcome.ProviderName)
	}
	if result.RouteOutcome.ActualDeploymentID != "deploy-123" {
		t.Errorf("expected deployment deploy-123, got %s", result.RouteOutcome.ActualDeploymentID)
	}
	if result.RouteOutcome.RetryCount != 0 {
		t.Errorf("expected RetryCount 0 (single successful attempt), got %d", result.RouteOutcome.RetryCount)
	}
	if result.RouteOutcome.FallbackUsed {
		t.Error("expected FallbackUsed false (primary succeeded)")
	}
	if len(result.RouteOutcome.Attempts) == 0 {
		t.Error("expected at least 1 RouteAttempt")
	}
}

func TestExecute_AllDeploymentsFailed_BuildsRouteOutcome(t *testing.T) {
	// Mock router with primary that will fail
	mockRouter := &mockRouter{
		decision: &RouteDecision{
			Executor:      &mockExecutor{compErr: errors.New("provider error")},
			DeploymentID:  "deploy-fail",
			ProviderName:  "gemini",
			ResolvedModel: "models/gemini-2.5-flash",
		},
	}

	recorder := &mockTelemetryRecorder{}
	rt := New(WithRouter(mockRouter), WithTelemetryRecorder(recorder))
	principal := core.Principal{ID: uuid.New(), SubjectType: core.SubjectTypeUser, AuthMethod: core.AuthMethodSession}
	params := providers.CompletionParams{Model: "gemini/gemini-2.5-flash"}

	_, err := rt.Execute(context.Background(), principal, nil, params, core.GatewayContext{RequestMode: core.ModeUserPersonal}, nil)

	// Should return error for all-deployments-failed
	if err == nil {
		t.Fatal("expected error when all deployments fail")
	}
	// Telemetry must be emitted even when every deployment fails (Phase 8B AC#2).
	if recorder.completionCalls() != 1 {
		t.Errorf("expected exactly 1 RecordCompletion on all-deployments-failed path, got %d", recorder.completionCalls())
	}
	if recorder.last() == nil || recorder.last().FinalStatus != "error" {
		t.Errorf("expected outcome FinalStatus=error, got %+v", recorder.last())
	}
}

// Phase 8B TelemetryRecorder tests

// mockTelemetryRecorder counts calls (booleans cannot detect duplicate emission)
// and optionally publishes each completion outcome on the `completed` channel so
// tests can await the detached-context stream-drain path without sleeps.
type mockTelemetryRecorder struct {
	annotateCount   atomic.Int32
	completionCount atomic.Int32
	mu              sync.Mutex
	lastOutcome     *core.RouteOutcome
	completed       chan *core.RouteOutcome // optional; when non-nil, RecordCompletion publishes here
}

func (m *mockTelemetryRecorder) AnnotateRouting(_ context.Context, outcome *core.RouteOutcome) {
	m.annotateCount.Add(1)
	m.mu.Lock()
	m.lastOutcome = outcome
	m.mu.Unlock()
}

func (m *mockTelemetryRecorder) RecordCompletion(_ context.Context, outcome *core.RouteOutcome) {
	m.completionCount.Add(1)
	m.mu.Lock()
	m.lastOutcome = outcome
	m.mu.Unlock()
	if m.completed != nil {
		m.completed <- outcome
	}
}

func (m *mockTelemetryRecorder) annotateCalls() int32   { return m.annotateCount.Load() }
func (m *mockTelemetryRecorder) completionCalls() int32 { return m.completionCount.Load() }

func (m *mockTelemetryRecorder) last() *core.RouteOutcome {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastOutcome
}

func TestRuntime_WithTelemetryRecorder(t *testing.T) {
	mockRouter := &mockRouter{
		decision: &RouteDecision{
			Executor:      &mockExecutor{completion: &providers.ChatCompletion{Usage: &providers.Usage{PromptTokens: 10, CompletionTokens: 20}}},
			DeploymentID:  "deploy-123",
			ProviderName:  "gemini",
			ResolvedModel: "models/gemini-2.5-flash",
		},
	}

	recorder := &mockTelemetryRecorder{}
	rt := New(WithRouter(mockRouter), WithTelemetryRecorder(recorder))

	principal := core.Principal{ID: uuid.New(), SubjectType: core.SubjectTypeUser, AuthMethod: core.AuthMethodSession}
	params := providers.CompletionParams{Model: "gemini/gemini-2.5-flash"}

	_, err := rt.Execute(context.Background(), principal, nil, params, core.GatewayContext{RequestMode: core.ModeUserPersonal}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if recorder.annotateCalls() != 1 {
		t.Errorf("expected exactly 1 AnnotateRouting, got %d", recorder.annotateCalls())
	}
	if recorder.completionCalls() != 1 {
		t.Errorf("expected exactly 1 RecordCompletion, got %d", recorder.completionCalls())
	}
	if recorder.last().ProviderName != "gemini" {
		t.Errorf("expected provider gemini, got %s", recorder.last().ProviderName)
	}
}

func TestRuntime_NilTelemetryRecorder(t *testing.T) {
	mockRouter := &mockRouter{
		decision: &RouteDecision{
			Executor:      &mockExecutor{completion: &providers.ChatCompletion{Usage: &providers.Usage{PromptTokens: 10, CompletionTokens: 20}}},
			DeploymentID:  "deploy-123",
			ProviderName:  "gemini",
			ResolvedModel: "models/gemini-2.5-flash",
		},
	}

	rt := New(WithRouter(mockRouter)) // no TelemetryRecorder

	principal := core.Principal{ID: uuid.New(), SubjectType: core.SubjectTypeUser, AuthMethod: core.AuthMethodSession}
	params := providers.CompletionParams{Model: "gemini/gemini-2.5-flash"}

	_, err := rt.Execute(context.Background(), principal, nil, params, core.GatewayContext{RequestMode: core.ModeUserPersonal}, nil)
	if err != nil {
		t.Fatalf("nil recorder should not cause panic: %v", err)
	}
}

// ============================================================================
// Phase 8B Task 9: comprehensive terminal-path telemetry coverage.
//
// Contract under test:
//   - Success paths (sync + streaming) call AnnotateRouting once (routing time)
//     and RecordCompletion once (completion time).
//   - Every failure path calls RecordCompletion exactly once, does NOT call
//     AnnotateRouting (routing never committed), and yields FinalStatus="error".
// Counters (not booleans) are used so accidental duplicate emission is caught.
// ============================================================================

func retryableProviderErr() error {
	// 503 classifies as retryable, so the decisions loop advances to a fallback.
	return &ProviderError{StatusCode: 503, Err: errors.New("upstream unavailable")}
}

func syncOKExecutor() *mockExecutor {
	return &mockExecutor{completion: &providers.ChatCompletion{
		ID:      "cmpl-ok",
		Choices: []providers.Choice{{Message: providers.Message{Role: "assistant", Content: "hi"}}},
		Usage:   &providers.Usage{PromptTokens: 5, CompletionTokens: 3},
	}}
}

func streamOKExecutor() *mockExecutor {
	return &mockExecutor{chunks: []providers.ChatCompletionChunk{
		{ID: "c1", Choices: []providers.ChunkChoice{{Delta: providers.ChunkDelta{Role: "assistant", Content: "hi"}}}},
		{ID: "c2", Choices: []providers.ChunkChoice{{Delta: providers.ChunkDelta{}, FinishReason: "stop"}}, Usage: &providers.Usage{PromptTokens: 5, CompletionTokens: 3}},
	}}
}

func drainStream(res *StreamResult) {
	if res == nil {
		return
	}
	for range res.Chunks {
	}
	for range res.Errors {
	}
}

// cancelingExecutor cancels the request context on invocation and returns an
// error, exercising the context-cancellation terminal path.
type cancelingExecutor struct{ cancel context.CancelFunc }

func (e *cancelingExecutor) Completion(_ context.Context, _ providers.CompletionParams) (*providers.ChatCompletion, error) {
	e.cancel()
	return nil, errors.New("canceled mid-flight")
}

func (e *cancelingExecutor) CompletionStream(_ context.Context, _ providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	e.cancel()
	chunks := make(chan providers.ChatCompletionChunk)
	close(chunks)
	errs := make(chan error, 1)
	errs <- errors.New("canceled mid-flight")
	close(errs)
	return chunks, errs
}

func assertFailureTelemetry(t *testing.T, rec *mockTelemetryRecorder) {
	t.Helper()
	if got := rec.completionCalls(); got != 1 {
		t.Errorf("RecordCompletion: got %d, want exactly 1", got)
	}
	if got := rec.annotateCalls(); got != 0 {
		t.Errorf("AnnotateRouting: got %d, want 0 on a failure path", got)
	}
	if o := rec.last(); o == nil || o.FinalStatus != "error" {
		t.Errorf("outcome FinalStatus: got %+v, want error", o)
	}
}

func TestExecute_Success_RecordsTelemetryAndOutcomeFields(t *testing.T) {
	decision := &RouteDecision{Executor: syncOKExecutor(), ResolvedModel: "m1", ProviderName: "p1", DeploymentID: "d1"}
	rec := &mockTelemetryRecorder{}
	rt := New(WithRouter(&mockRouter{decision: decision}), WithTelemetryRecorder(rec))

	res, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.annotateCalls() != 1 {
		t.Errorf("AnnotateRouting: got %d, want 1", rec.annotateCalls())
	}
	if rec.completionCalls() != 1 {
		t.Errorf("RecordCompletion: got %d, want 1", rec.completionCalls())
	}
	o := res.RouteOutcome
	if o.FinalStatus != "success" {
		t.Errorf("FinalStatus: got %q, want success", o.FinalStatus)
	}
	if o.ActualDeploymentID != "d1" || o.ProviderName != "p1" || o.ResolvedModel != "m1" {
		t.Errorf("outcome identity wrong: %+v", o)
	}
	if o.FallbackUsed {
		t.Error("FallbackUsed: got true, want false")
	}
	if o.RetryCount != 0 {
		t.Errorf("RetryCount: got %d, want 0", o.RetryCount)
	}
	if o.Degraded {
		t.Error("Degraded: got true, want false")
	}
	if len(o.Attempts) != 1 {
		t.Errorf("Attempts: got %d, want 1", len(o.Attempts))
	}
}

func TestExecute_DegradedSuccess_OutcomePropagates(t *testing.T) {
	decision := &RouteDecision{Executor: syncOKExecutor(), ResolvedModel: "m1", ProviderName: "p1", DeploymentID: "d1", Degraded: true}
	rec := &mockTelemetryRecorder{}
	rt := New(WithRouter(&mockRouter{decision: decision}), WithTelemetryRecorder(rec))

	res, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.RouteOutcome.Degraded {
		t.Error("expected Degraded=true to propagate into outcome")
	}
}

func TestExecuteStream_Success_RecordsTelemetry(t *testing.T) {
	decision := &RouteDecision{Executor: streamOKExecutor(), ResolvedModel: "m1", ProviderName: "p1", DeploymentID: "d1"}
	rec := &mockTelemetryRecorder{completed: make(chan *core.RouteOutcome, 1)}
	rt := New(WithRouter(&mockRouter{decision: decision}), WithTelemetryRecorder(rec))

	res, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.annotateCalls() != 1 {
		t.Errorf("AnnotateRouting (routing time): got %d, want 1", rec.annotateCalls())
	}
	drainStream(res)
	select {
	case o := <-rec.completed:
		if o.FinalStatus != "success" {
			t.Errorf("FinalStatus: got %q, want success", o.FinalStatus)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for RecordCompletion after stream drain")
	}
	if rec.completionCalls() != 1 {
		t.Errorf("RecordCompletion: got %d, want 1", rec.completionCalls())
	}
}

// Streaming fallback: a retryable primary failure must advance to the fallback
// deployment (mirrors the sync path). Regression test for the wrapped-error bug
// where ClassifyError could not see the underlying ProviderError.
func TestExecuteStream_FallbackAdvancesOnRetryableError(t *testing.T) {
	primary := &RouteDecision{Executor: &mockExecutor{streamErr: retryableProviderErr()}, ResolvedModel: "m1", ProviderName: "p1", DeploymentID: "d1"}
	fb := RouteDecision{Executor: streamOKExecutor(), ResolvedModel: "m2", ProviderName: "p2", DeploymentID: "d2"}
	rec := &mockTelemetryRecorder{completed: make(chan *core.RouteOutcome, 1)}
	rt := New(WithRouter(&mockRouter{decision: primary, fallbacks: []RouteDecision{fb}}), WithTelemetryRecorder(rec))

	res, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("expected streaming fallback to succeed, got error: %v", err)
	}
	o := res.RouteOutcome
	if !o.FallbackUsed {
		t.Error("expected FallbackUsed=true after primary retryable failure")
	}
	if o.ProviderName != "p2" || o.ActualDeploymentID != "d2" {
		t.Errorf("expected fallback provider p2/d2, got %s/%s", o.ProviderName, o.ActualDeploymentID)
	}
	drainStream(res)
}

func TestExecute_FallbackAdvancesOnRetryableError(t *testing.T) {
	primary := &RouteDecision{Executor: &mockExecutor{compErr: retryableProviderErr()}, ResolvedModel: "m1", ProviderName: "p1", DeploymentID: "d1"}
	fb := RouteDecision{Executor: syncOKExecutor(), ResolvedModel: "m2", ProviderName: "p2", DeploymentID: "d2"}
	rec := &mockTelemetryRecorder{}
	rt := New(WithRouter(&mockRouter{decision: primary, fallbacks: []RouteDecision{fb}}), WithTelemetryRecorder(rec))

	res, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	o := res.RouteOutcome
	if !o.FallbackUsed {
		t.Error("expected FallbackUsed=true")
	}
	if o.ProviderName != "p2" || o.ActualDeploymentID != "d2" {
		t.Errorf("expected fallback provider p2/d2, got %s/%s", o.ProviderName, o.ActualDeploymentID)
	}
	if o.RetryCount != 1 {
		t.Errorf("RetryCount: got %d, want 1 (primary attempt + fallback attempt)", o.RetryCount)
	}
	if o.FinalStatus != "fallback" {
		t.Errorf("FinalStatus: got %q, want fallback", o.FinalStatus)
	}
	if rec.completionCalls() != 1 {
		t.Errorf("RecordCompletion: got %d, want 1", rec.completionCalls())
	}
}

func TestExecute_PostRoutePolicyDenial_RecordsTelemetry(t *testing.T) {
	decision := &RouteDecision{Executor: syncOKExecutor(), ResolvedModel: "m1", ProviderName: "p1", DeploymentID: "d1"}
	rec := &mockTelemetryRecorder{}
	rt := New(
		WithRouter(&mockRouter{decision: decision}),
		WithPolicy(&mockPolicyEvaluator{postRouteErr: fmt.Errorf("denied: %w", policy.ErrPolicyDenied)}),
		WithTelemetryRecorder(rec),
	)
	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected post-route policy denial error")
	}
	assertFailureTelemetry(t, rec)
}

func TestExecute_NonRetryable_RecordsTelemetry(t *testing.T) {
	decision := &RouteDecision{Executor: &mockExecutor{compErr: errors.New("bad request")}, ResolvedModel: "m1", ProviderName: "p1", DeploymentID: "d1"}
	rec := &mockTelemetryRecorder{}
	rt := New(WithRouter(&mockRouter{decision: decision}), WithTelemetryRecorder(rec))
	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected non-retryable error")
	}
	assertFailureTelemetry(t, rec)
}

func TestExecuteStream_NonRetryable_RecordsTelemetry(t *testing.T) {
	decision := &RouteDecision{Executor: &mockExecutor{streamErr: errors.New("bad request")}, ResolvedModel: "m1", ProviderName: "p1", DeploymentID: "d1"}
	rec := &mockTelemetryRecorder{}
	rt := New(WithRouter(&mockRouter{decision: decision}), WithTelemetryRecorder(rec))
	_, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected non-retryable stream error")
	}
	assertFailureTelemetry(t, rec)
}

func TestExecute_ContextCancel_RecordsTelemetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	decision := &RouteDecision{Executor: &cancelingExecutor{cancel: cancel}, ResolvedModel: "m1", ProviderName: "p1", DeploymentID: "d1"}
	rec := &mockTelemetryRecorder{}
	rt := New(WithRouter(&mockRouter{decision: decision}), WithTelemetryRecorder(rec))
	_, err := rt.Execute(ctx, testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected context cancellation error")
	}
	assertFailureTelemetry(t, rec)
}

func TestExecuteStream_ContextCancel_RecordsTelemetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	decision := &RouteDecision{Executor: &cancelingExecutor{cancel: cancel}, ResolvedModel: "m1", ProviderName: "p1", DeploymentID: "d1"}
	rec := &mockTelemetryRecorder{}
	rt := New(WithRouter(&mockRouter{decision: decision}), WithTelemetryRecorder(rec))
	_, err := rt.ExecuteStream(ctx, testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected context cancellation error")
	}
	assertFailureTelemetry(t, rec)
}

func TestExecuteStream_AllDeploymentsFailed_RecordsTelemetry(t *testing.T) {
	primary := &RouteDecision{Executor: &mockExecutor{streamErr: retryableProviderErr()}, ResolvedModel: "m1", ProviderName: "p1", DeploymentID: "d1"}
	fb := RouteDecision{Executor: &mockExecutor{streamErr: retryableProviderErr()}, ResolvedModel: "m2", ProviderName: "p2", DeploymentID: "d2"}
	rec := &mockTelemetryRecorder{}
	rt := New(WithRouter(&mockRouter{decision: primary, fallbacks: []RouteDecision{fb}}), WithTelemetryRecorder(rec))
	_, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected all-deployments-failed error")
	}
	assertFailureTelemetry(t, rec)
}

func TestExecute_AllFilteredOut_RecordsTelemetry(t *testing.T) {
	filtered := &FilteredRouteError{
		Err: errors.New("all candidates filtered"),
		FilteredCandidates: []core.FilteredCandidate{
			{DeploymentID: "d1", ProviderName: "p1", ModelID: "m1", FilterName: "health", Reason: "unhealthy"},
			{DeploymentID: "d2", ProviderName: "p2", ModelID: "m2", FilterName: "authz", Reason: "unauthorized"},
		},
	}
	rec := &mockTelemetryRecorder{}
	rt := New(WithRouter(&mockRouter{err: filtered}), WithTelemetryRecorder(rec))
	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected all-filtered-out error")
	}
	assertFailureTelemetry(t, rec)
	o := rec.last()
	if len(o.Attempts) != 2 {
		t.Fatalf("expected 2 skipped attempts, got %d", len(o.Attempts))
	}
	reasons := map[string]bool{}
	for _, a := range o.Attempts {
		if !a.Skipped {
			t.Errorf("attempt %s: expected Skipped=true", a.DeploymentID)
		}
		reasons[a.SkipReason] = true
	}
	if !reasons["unhealthy"] || !reasons["unauthorized"] {
		t.Errorf("expected skip reasons {unhealthy, unauthorized}, got %v", reasons)
	}
}

// ExecuteStream has its own all-filtered-out branch (separate from Execute); it
// must record telemetry with preserved skip reasons just like the sync path.
func TestExecuteStream_AllFilteredOut_RecordsTelemetry(t *testing.T) {
	filtered := &FilteredRouteError{
		Err: errors.New("all candidates filtered"),
		FilteredCandidates: []core.FilteredCandidate{
			{DeploymentID: "d1", ProviderName: "p1", ModelID: "m1", FilterName: "health", Reason: "unhealthy"},
			{DeploymentID: "d2", ProviderName: "p2", ModelID: "m2", FilterName: "authz", Reason: "unauthorized"},
		},
	}
	rec := &mockTelemetryRecorder{}
	rt := New(WithRouter(&mockRouter{err: filtered}), WithTelemetryRecorder(rec))
	_, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected all-filtered-out error")
	}
	assertFailureTelemetry(t, rec)
	o := rec.last()
	if len(o.Attempts) != 2 {
		t.Fatalf("expected 2 skipped attempts, got %d", len(o.Attempts))
	}
	reasons := map[string]bool{}
	for _, a := range o.Attempts {
		if !a.Skipped {
			t.Errorf("attempt %s: expected Skipped=true", a.DeploymentID)
		}
		reasons[a.SkipReason] = true
	}
	if !reasons["unhealthy"] || !reasons["unauthorized"] {
		t.Errorf("expected skip reasons {unhealthy, unauthorized}, got %v", reasons)
	}
}

// Stream-drain regression: even when the handler stops consuming and cancels the
// request context, the detached-context forwarding goroutine must still call
// RecordCompletion exactly once, with final latency and attempts populated.
func TestExecuteStream_RecordsCompletionAfterDrainOnEarlyReturn(t *testing.T) {
	decision := &RouteDecision{Executor: streamOKExecutor(), ResolvedModel: "m1", ProviderName: "p1", DeploymentID: "d1"}
	rec := &mockTelemetryRecorder{completed: make(chan *core.RouteOutcome, 1)}
	rt := New(WithRouter(&mockRouter{decision: decision}), WithTelemetryRecorder(rec))

	ctx, cancel := context.WithCancel(context.Background())
	res, err := rt.ExecuteStream(ctx, testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Simulate handler early return: stop consuming chunks and cancel the request.
	cancel()

	select {
	case o := <-rec.completed:
		if o == nil {
			t.Fatal("received nil outcome")
		}
		if o.TotalLatency <= 0 {
			t.Error("expected TotalLatency to be populated after drain")
		}
		if len(o.Attempts) == 0 {
			t.Error("expected Attempts to be populated after drain")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for RecordCompletion after early return")
	}
	if got := rec.completionCalls(); got != 1 {
		t.Errorf("RecordCompletion: got %d, want exactly 1", got)
	}
	drainStream(res)
}
