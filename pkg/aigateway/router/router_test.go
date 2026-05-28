package router

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/runtime"
)

// Mock implementations

type mockDeploymentSource struct {
	candidates []core.Deployment
	err        error
}

func (m *mockDeploymentSource) ListCandidates(_ context.Context, _, _ string) ([]core.Deployment, error) {
	return m.candidates, m.err
}

type mockAuthFilter struct {
	result []core.Deployment
	err    error
}

func (m *mockAuthFilter) FilterAuthorized(_ context.Context, _ core.Principal, deployments []core.Deployment) ([]core.Deployment, error) {
	if m.result != nil {
		return m.result, m.err
	}
	return deployments, m.err
}

type mockExecFactory struct {
	executor runtime.Executor
	err      error
}

func (m *mockExecFactory) CreateExecutor(_ context.Context, _ string) (runtime.Executor, error) {
	return m.executor, m.err
}

type stubExecutor struct{}

func (s *stubExecutor) Completion(_ context.Context, _ providers.CompletionParams) (*providers.ChatCompletion, error) {
	return &providers.ChatCompletion{ID: "stub"}, nil
}

func (s *stubExecutor) CompletionStream(_ context.Context, _ providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	ch := make(chan providers.ChatCompletionChunk)
	errCh := make(chan error)
	close(ch)
	close(errCh)
	return ch, errCh
}

// Helpers

func testDeployment(providerName, modelID string) core.Deployment {
	return core.Deployment{
		ID:           uuid.New(),
		ProviderName: providerName,
		ProviderType: providerName,
		ModelID:      modelID,
		Enabled:      true,
	}
}

func testPrincipal() core.Principal {
	return core.Principal{
		ID:          uuid.New(),
		SubjectType: core.SubjectTypeUser,
		AuthMethod:  core.AuthMethodSession,
	}
}

// Tests

func TestRoute_NilDeploymentSource(t *testing.T) {
	r := New()

	_, err := r.Route(context.Background(), &core.RouteRequest{Model: "openai/gpt-4o"})
	if err == nil {
		t.Fatal("expected error with nil deployment source")
	}
	if !errors.Is(err, core.ErrNotConfigured) {
		t.Errorf("expected ErrNotConfigured, got %v", err)
	}
}

func TestRoute_UnqualifiedModel(t *testing.T) {
	r := New(
		WithDeploymentSource(&mockDeploymentSource{}),
		WithExecutorFactory(&mockExecFactory{executor: &stubExecutor{}}),
	)

	_, err := r.Route(context.Background(), &core.RouteRequest{Model: "gpt-4"})
	if err == nil {
		t.Fatal("expected error for unqualified model")
	}
	if !errors.Is(err, core.ErrRouteNotFound) {
		t.Errorf("expected ErrRouteNotFound, got %v", err)
	}
}

func TestRoute_HappyPath(t *testing.T) {
	dep := testDeployment("openai", "gpt-4o")
	r := New(
		WithDeploymentSource(&mockDeploymentSource{candidates: []core.Deployment{dep}}),
		WithExecutorFactory(&mockExecFactory{executor: &stubExecutor{}}),
	)

	plan, err := r.Route(context.Background(), &core.RouteRequest{
		Principal: testPrincipal(),
		Model:     "openai/gpt-4o",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if plan.Primary.ProviderName != "openai" {
		t.Errorf("expected provider openai, got %q", plan.Primary.ProviderName)
	}
	if plan.Primary.ResolvedModel != "gpt-4o" {
		t.Errorf("expected model gpt-4o, got %q", plan.Primary.ResolvedModel)
	}
	if plan.Primary.DeploymentID != dep.ID.String() {
		t.Errorf("expected deployment ID %s, got %q", dep.ID, plan.Primary.DeploymentID)
	}
	if plan.Primary.Executor == nil {
		t.Error("expected non-nil executor")
	}
}

func TestRoute_NoCandidates(t *testing.T) {
	r := New(
		WithDeploymentSource(&mockDeploymentSource{candidates: []core.Deployment{}}),
		WithExecutorFactory(&mockExecFactory{executor: &stubExecutor{}}),
	)

	_, err := r.Route(context.Background(), &core.RouteRequest{Model: "openai/gpt-4o"})
	if err == nil {
		t.Fatal("expected error when no candidates")
	}
	if !errors.Is(err, core.ErrRouteNotFound) {
		t.Errorf("expected ErrRouteNotFound, got %v", err)
	}
}

func TestRoute_AllFilteredByAuth(t *testing.T) {
	dep1 := testDeployment("openai", "gpt-4o")
	dep2 := testDeployment("anthropic", "claude-3")
	r := New(
		WithDeploymentSource(&mockDeploymentSource{candidates: []core.Deployment{dep1, dep2}}),
		WithAuthorizationFilter(&mockAuthFilter{result: []core.Deployment{}}),
		WithExecutorFactory(&mockExecFactory{executor: &stubExecutor{}}),
	)

	_, err := r.Route(context.Background(), &core.RouteRequest{
		Principal: testPrincipal(),
		Model:     "openai/gpt-4o",
	})
	if err == nil {
		t.Fatal("expected error when all filtered")
	}
	if !errors.Is(err, core.ErrRouteNotFound) {
		t.Errorf("expected ErrRouteNotFound, got %v", err)
	}
}

func TestRoute_NilAuthFilter(t *testing.T) {
	dep1 := testDeployment("openai", "gpt-4o")
	dep2 := testDeployment("anthropic", "claude-3")
	r := New(
		WithDeploymentSource(&mockDeploymentSource{candidates: []core.Deployment{dep1, dep2}}),
		// No auth filter
		WithExecutorFactory(&mockExecFactory{executor: &stubExecutor{}}),
	)

	plan, err := r.Route(context.Background(), &core.RouteRequest{
		Principal: testPrincipal(),
		Model:     "openai/gpt-4o",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should pick first candidate
	if plan.Primary.DeploymentID != dep1.ID.String() {
		t.Errorf("expected first candidate selected, got deployment %q", plan.Primary.DeploymentID)
	}
}

func TestRoute_GeminiModelID(t *testing.T) {
	dep := testDeployment("gemini", "models/gemini-2.5-flash")
	r := New(
		WithDeploymentSource(&mockDeploymentSource{candidates: []core.Deployment{dep}}),
		WithExecutorFactory(&mockExecFactory{executor: &stubExecutor{}}),
	)

	plan, err := r.Route(context.Background(), &core.RouteRequest{
		Principal: testPrincipal(),
		Model:     "gemini/models/gemini-2.5-flash",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if plan.Primary.ProviderName != "gemini" {
		t.Errorf("expected provider gemini, got %q", plan.Primary.ProviderName)
	}
	if plan.Primary.ResolvedModel != "models/gemini-2.5-flash" {
		t.Errorf("expected model models/gemini-2.5-flash, got %q", plan.Primary.ResolvedModel)
	}
}

func TestRoute_SourceError(t *testing.T) {
	sourceErr := errors.New("database unavailable")
	r := New(
		WithDeploymentSource(&mockDeploymentSource{err: sourceErr}),
		WithExecutorFactory(&mockExecFactory{executor: &stubExecutor{}}),
	)

	_, err := r.Route(context.Background(), &core.RouteRequest{Model: "openai/gpt-4o"})
	if err == nil {
		t.Fatal("expected error from source")
	}
	if !errors.Is(err, sourceErr) {
		t.Errorf("expected source error, got %v", err)
	}
}

func TestRoute_FactoryError(t *testing.T) {
	dep := testDeployment("openai", "gpt-4o")
	factoryErr := errors.New("credentials expired")
	r := New(
		WithDeploymentSource(&mockDeploymentSource{candidates: []core.Deployment{dep}}),
		WithExecutorFactory(&mockExecFactory{err: factoryErr}),
	)

	_, err := r.Route(context.Background(), &core.RouteRequest{
		Principal: testPrincipal(),
		Model:     "openai/gpt-4o",
	})
	if err == nil {
		t.Fatal("expected factory error")
	}
	if !errors.Is(err, core.ErrProviderUnavailable) {
		t.Errorf("expected ErrProviderUnavailable, got %v", err)
	}
}

func TestRoute_WithResolvedModel(t *testing.T) {
	offeringUUID := uuid.New()
	familyUUID := uuid.New()

	dep := testDeployment("openai", "gpt-4o")
	r := New(
		WithDeploymentSource(&mockDeploymentSource{candidates: []core.Deployment{dep}}),
		WithExecutorFactory(&mockExecFactory{executor: &stubExecutor{}}),
	)

	req := &core.RouteRequest{
		Principal: testPrincipal(),
		Model:     "gpt-4o",
		Resolved: &core.ResolvedModel{
			RawInput:        "gpt-4o",
			OfferingID:      &offeringUUID,
			FamilyID:        &familyUUID,
			ProviderName:    "openai",
			UpstreamModelID: "gpt-4o",
			IsPassthrough:   false,
		},
	}

	plan, err := r.Route(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if plan.Primary.ProviderName != "openai" {
		t.Errorf("expected openai, got %s", plan.Primary.ProviderName)
	}
	if plan.Primary.ResolvedModel != "gpt-4o" {
		t.Errorf("expected gpt-4o, got %s", plan.Primary.ResolvedModel)
	}
}

func TestRoute_WithResolvedModel_Passthrough(t *testing.T) {
	dep := testDeployment("customProvider", "customModel")
	r := New(
		WithDeploymentSource(&mockDeploymentSource{candidates: []core.Deployment{dep}}),
		WithExecutorFactory(&mockExecFactory{executor: &stubExecutor{}}),
	)

	req := &core.RouteRequest{
		Principal: testPrincipal(),
		Model:     "customProvider/customModel",
		Resolved: &core.ResolvedModel{
			RawInput:        "customProvider/customModel",
			OfferingID:      nil,
			FamilyID:        nil,
			ProviderName:    "customProvider",
			UpstreamModelID: "customModel",
			IsPassthrough:   true,
		},
	}

	plan, err := r.Route(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if plan.Primary.ProviderName != "customProvider" {
		t.Errorf("expected customProvider, got %s", plan.Primary.ProviderName)
	}
}

func TestRoute_NilResolvedFallback(t *testing.T) {
	dep := testDeployment("gemini", "models/gemini-2.5-flash")
	r := New(
		WithDeploymentSource(&mockDeploymentSource{candidates: []core.Deployment{dep}}),
		WithExecutorFactory(&mockExecFactory{executor: &stubExecutor{}}),
	)

	// No Resolved field — should fall back to SplitModelID
	req := &core.RouteRequest{
		Principal: testPrincipal(),
		Model:     "gemini/models/gemini-2.5-flash",
		Resolved:  nil,
	}

	plan, err := r.Route(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if plan.Primary.ProviderName != "gemini" {
		t.Errorf("expected gemini, got %s", plan.Primary.ProviderName)
	}
}
