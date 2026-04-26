package policy

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// Mock stage for testing
type mockStage struct {
	name string
	err  error
}

func (m *mockStage) Name() string {
	return m.name
}

func (m *mockStage) Evaluate(_ context.Context, _ *Request) error {
	return m.err
}

// Mock post-route stage for testing
type mockPostRouteStage struct {
	name string
	err  error
}

func (m *mockPostRouteStage) Name() string {
	return m.name
}

func (m *mockPostRouteStage) Evaluate(_ context.Context, _ *Request, _ *RouteInfo) error {
	return m.err
}

func TestPipeline_EvaluatePreflight(t *testing.T) {
	ctx := context.Background()
	principal := core.Principal{
		ID:          uuid.New(),
		SubjectType: core.SubjectTypeUser,
		AuthMethod:  core.AuthMethodSession,
	}
	req := &Request{
		Principal:   principal,
		Model:       "test-model",
		WorkspaceID: nil,
	}

	t.Run("empty pipeline passes", func(t *testing.T) {
		pipeline := NewPipeline()
		err := pipeline.EvaluatePreflight(ctx, req)
		if err != nil {
			t.Errorf("expected nil error for empty pipeline, got %v", err)
		}
	})

	t.Run("all stages pass", func(t *testing.T) {
		pipeline := NewPipeline(
			WithPreflightStages(
				&mockStage{name: "stage1", err: nil},
				&mockStage{name: "stage2", err: nil},
			),
		)
		err := pipeline.EvaluatePreflight(ctx, req)
		if err != nil {
			t.Errorf("expected nil error when all stages pass, got %v", err)
		}
	})

	t.Run("first stage fails — short circuit", func(t *testing.T) {
		expectedErr := errors.New("stage1 failed")
		pipeline := NewPipeline(
			WithPreflightStages(
				&mockStage{name: "stage1", err: expectedErr},
				&mockStage{name: "stage2", err: errors.New("should not reach")},
			),
		)
		err := pipeline.EvaluatePreflight(ctx, req)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !errors.Is(err, expectedErr) {
			t.Errorf("expected wrapped stage1 error, got %v", err)
		}
	})

	t.Run("error wraps stage name", func(t *testing.T) {
		stageErr := errors.New("denied")
		pipeline := NewPipeline(
			WithPreflightStages(
				&mockStage{name: "auth_check", err: stageErr},
			),
		)
		err := pipeline.EvaluatePreflight(ctx, req)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		// Error message should contain stage name
		if err.Error() == "" || err.Error() == stageErr.Error() {
			t.Errorf("expected error to wrap stage name, got: %v", err)
		}
	})
}

func TestPipeline_EvaluatePostRoute(t *testing.T) {
	ctx := context.Background()
	principal := core.Principal{
		ID:          uuid.New(),
		SubjectType: core.SubjectTypeUser,
		AuthMethod:  core.AuthMethodSession,
	}
	req := &Request{
		Principal:   principal,
		Model:       "test-model",
		WorkspaceID: nil,
	}
	route := &RouteInfo{
		ProviderName:  "test-provider",
		ResolvedModel: "resolved-model",
	}

	t.Run("empty post-route passes", func(t *testing.T) {
		pipeline := NewPipeline()
		err := pipeline.EvaluatePostRoute(ctx, req, route)
		if err != nil {
			t.Errorf("expected nil error for empty pipeline, got %v", err)
		}
	})

	t.Run("all post-route stages pass", func(t *testing.T) {
		pipeline := NewPipeline(
			WithPostRouteStages(
				&mockPostRouteStage{name: "provider_check", err: nil},
			),
		)
		err := pipeline.EvaluatePostRoute(ctx, req, route)
		if err != nil {
			t.Errorf("expected nil error when stage passes, got %v", err)
		}
	})

	t.Run("post-route stage fails", func(t *testing.T) {
		expectedErr := errors.New("provider denied")
		pipeline := NewPipeline(
			WithPostRouteStages(
				&mockPostRouteStage{name: "provider_check", err: expectedErr},
			),
		)
		err := pipeline.EvaluatePostRoute(ctx, req, route)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !errors.Is(err, expectedErr) {
			t.Errorf("expected wrapped provider error, got %v", err)
		}
	})
}

func TestPipeline_SatisfiesEvaluator(t *testing.T) {
	// Compile-time check that Pipeline satisfies Evaluator
	var _ Evaluator = (*Pipeline)(nil)
}
