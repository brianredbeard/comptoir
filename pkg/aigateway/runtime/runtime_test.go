package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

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

type mockRouter struct {
	decision    *RouteDecision
	err         error
	capturedReq *core.RouteRequest
}

func (m *mockRouter) Route(_ context.Context, req *core.RouteRequest) (*RouteDecision, error) {
	if m.capturedReq != nil {
		*m.capturedReq = *req
	}
	return m.decision, m.err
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	result, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	result, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	result, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, params)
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	result, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams())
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

	result, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams())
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
	if receivedErr.Error() != streamErr.Error() {
		t.Errorf("expected error %v, got %v", streamErr, receivedErr)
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

	result, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams())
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
	// Create an executor that sends error on unbuffered channel before chunks complete
	// This would deadlock if the runtime reads chunks sequentially then errors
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

	result, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams())
	if err != nil {
		t.Fatalf("unexpected preflight error: %v", err)
	}

	// Drain both channels concurrently to verify no deadlock
	done := make(chan struct{})
	go func() {
		for range result.Chunks {
		}
		for range result.Errors {
		}
		close(done)
	}()

	// Should complete without deadlock
	<-done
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

	result, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams())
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
	if receivedErr.Error() != "error 1" {
		t.Errorf("expected first error, got %v", receivedErr)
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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
	_, err := rt.Execute(context.Background(), testPrincipal(), &workspaceID, testParams())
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	_, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams())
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

	_, err := rt.ExecuteStream(context.Background(), testPrincipal(), nil, testParams())
	if err == nil {
		t.Fatal("expected post-route error, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied from post-route, got %v", err)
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
	result, err := rt.Execute(context.Background(), testPrincipal(), &workspaceID, testParams())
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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

	_, err := rt.Execute(context.Background(), principal, &workspaceID, params)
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

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams())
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
