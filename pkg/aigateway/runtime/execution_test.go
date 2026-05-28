package runtime

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// retryableExecutor fails N times with a retryable error, then succeeds.
type retryableExecutor struct {
	failCount   int
	callCount   int
	statusCode  int
}

func (e *retryableExecutor) Completion(_ context.Context, params providers.CompletionParams) (*providers.ChatCompletion, error) {
	e.callCount++
	if e.callCount <= e.failCount {
		return nil, &ProviderError{Err: errors.New("provider error"), StatusCode: e.statusCode}
	}
	return &providers.ChatCompletion{
		ID:    "ok",
		Usage: &providers.Usage{PromptTokens: 10, CompletionTokens: 5},
	}, nil
}

func (e *retryableExecutor) CompletionStream(_ context.Context, _ providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	return nil, nil
}

// alwaysFailExecutor always fails with the given error.
type alwaysFailExecutor struct {
	err error
}

func (e *alwaysFailExecutor) Completion(_ context.Context, _ providers.CompletionParams) (*providers.ChatCompletion, error) {
	return nil, e.err
}

func (e *alwaysFailExecutor) CompletionStream(_ context.Context, _ providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	return nil, nil
}

// healthRecorderMock captures health reports.
type healthRecorderMock struct {
	successes []uuid.UUID
	failures  []uuid.UUID
}

func (h *healthRecorderMock) ReportSuccess(id uuid.UUID, _ string)         { h.successes = append(h.successes, id) }
func (h *healthRecorderMock) ReportFailure(id uuid.UUID, _ string, _ error) { h.failures = append(h.failures, id) }

func retryPlan(primary, fallback Executor) *RoutePlan {
	plan := &RoutePlan{
		Primary: RouteDecision{
			Executor:      primary,
			ResolvedModel: "test-model",
			ProviderName:  "test",
			DeploymentID:  uuid.New().String(),
		},
		RetryPolicy: DefaultRetryPolicy(),
	}
	if fallback != nil {
		plan.Fallbacks = []RouteDecision{
			{
				Executor:      fallback,
				ResolvedModel: "test-model",
				ProviderName:  "test",
				DeploymentID:  uuid.New().String(),
			},
		}
	}
	return plan
}

type planRouter struct {
	plan *RoutePlan
}

func (r *planRouter) Route(_ context.Context, _ *core.RouteRequest) (*RoutePlan, error) {
	return r.plan, nil
}

func TestExecute_RetryAfterTransientFailure(t *testing.T) {
	// Primary fails once with 429, then succeeds
	executor := &retryableExecutor{failCount: 1, statusCode: 429}
	plan := retryPlan(executor, nil)
	plan.RetryPolicy = RetryPolicy{MaxRetries: 2, BackoffInitial: 0}

	rt := New(WithRouter(&planRouter{plan: plan}))

	result, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("expected success after retry, got: %v", err)
	}
	if result.Response.ID != "ok" {
		t.Error("expected successful response")
	}
	if executor.callCount != 2 {
		t.Errorf("expected 2 calls (1 fail + 1 success), got %d", executor.callCount)
	}
}

func TestExecute_FallbackAfterPrimaryExhaustion(t *testing.T) {
	// Primary always fails with 500
	primary := &alwaysFailExecutor{err: &ProviderError{Err: errors.New("fail"), StatusCode: 500}}
	// Fallback succeeds
	fallback := &retryableExecutor{failCount: 0, statusCode: 0}

	plan := retryPlan(primary, fallback)
	plan.RetryPolicy = RetryPolicy{MaxRetries: 1, BackoffInitial: 0}

	rt := New(WithRouter(&planRouter{plan: plan}))

	result, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("expected fallback success, got: %v", err)
	}
	if result.Response.ID != "ok" {
		t.Error("expected successful response from fallback")
	}
}

func TestExecute_AllFail_ReturnsErrAllFallbacksFailed(t *testing.T) {
	primary := &alwaysFailExecutor{err: &ProviderError{Err: errors.New("fail"), StatusCode: 500}}
	fallback := &alwaysFailExecutor{err: &ProviderError{Err: errors.New("also fail"), StatusCode: 500}}

	plan := retryPlan(primary, fallback)
	plan.RetryPolicy = RetryPolicy{MaxRetries: 0, BackoffInitial: 0}

	rt := New(WithRouter(&planRouter{plan: plan}))

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected error when all fail")
	}
	if !errors.Is(err, core.ErrAllFallbacksFailed) {
		t.Errorf("expected ErrAllFallbacksFailed, got: %v", err)
	}
}

func TestExecute_NonRetryable_ImmediateFail(t *testing.T) {
	// 400 = non-retryable — should not retry or fallback
	primary := &alwaysFailExecutor{err: &ProviderError{Err: errors.New("bad request"), StatusCode: 400}}
	fallback := &retryableExecutor{failCount: 0}

	plan := retryPlan(primary, fallback)
	plan.RetryPolicy = RetryPolicy{MaxRetries: 3, BackoffInitial: 0}

	rt := New(WithRouter(&planRouter{plan: plan}))

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected immediate failure for non-retryable error")
	}
	// Non-retryable should not try fallback
	if fallback.callCount > 0 {
		t.Error("fallback should not be attempted for non-retryable errors")
	}
}

func TestExecute_HealthReportOnSuccess(t *testing.T) {
	executor := &retryableExecutor{failCount: 0}
	plan := retryPlan(executor, nil)
	plan.RetryPolicy = NoRetryPolicy()

	hr := &healthRecorderMock{}
	rt := New(WithRouter(&planRouter{plan: plan}), WithHealthReporter(hr))

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(hr.successes) != 1 {
		t.Errorf("expected 1 health success report, got %d", len(hr.successes))
	}
}

func TestExecute_HealthReportOnFailure(t *testing.T) {
	primary := &alwaysFailExecutor{err: &ProviderError{Err: errors.New("fail"), StatusCode: 500}}
	plan := retryPlan(primary, nil)
	plan.RetryPolicy = NoRetryPolicy()

	hr := &healthRecorderMock{}
	rt := New(WithRouter(&planRouter{plan: plan}), WithHealthReporter(hr))

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if len(hr.failures) < 1 {
		t.Errorf("expected at least 1 health failure report, got %d", len(hr.failures))
	}
}

func TestExecute_PostRoutePolicyFatal(t *testing.T) {
	executor := &retryableExecutor{failCount: 0}
	plan := retryPlan(executor, nil)

	policyErr := fmt.Errorf("deployment denied: %w", errors.New("policy denied"))
	rt := New(
		WithRouter(&planRouter{plan: plan}),
		WithPolicy(&mockPolicyEvaluator{postRouteErr: policyErr}),
	)

	_, err := rt.Execute(context.Background(), testPrincipal(), nil, testParams(), core.GatewayContext{}, nil)
	if err == nil {
		t.Fatal("expected fatal policy error")
	}
}
