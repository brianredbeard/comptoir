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
		Principal:      principal,
		Model:          "test-model",
		WorkspaceID:    nil,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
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
		Principal:      principal,
		Model:          "test-model",
		WorkspaceID:    nil,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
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

func TestRequest_WithGatewayContext(t *testing.T) {
	endpointID := uuid.New()
	workspaceID := uuid.New()
	keyID := uuid.New()

	req := Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
			AuthMethod:  core.AuthMethodSession,
		},
		Model:       "gemini/models/gemini-2.5-flash",
		WorkspaceID: &workspaceID,
		GatewayContext: core.GatewayContext{
			RequestMode:      core.ModeWorkspaceScoped,
			EndpointID:       &endpointID,
			WorkspaceID:      &workspaceID,
			IntegrationKeyID: &keyID,
		},
	}

	if req.GatewayContext.RequestMode != core.ModeWorkspaceScoped {
		t.Errorf("expected ModeWorkspaceScoped, got %q", req.GatewayContext.RequestMode)
	}
	if req.GatewayContext.EndpointID == nil {
		t.Fatal("expected non-nil EndpointID")
	}
	if *req.GatewayContext.EndpointID != endpointID {
		t.Errorf("EndpointID mismatch")
	}
}

func TestRequest_WithToolIDs(t *testing.T) {
	req := Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
			AuthMethod:  core.AuthMethodSession,
		},
		Model:   "openai/gpt-4o",
		ToolIDs: []string{"weather_lookup", "calculator", "search_tool"},
	}

	if len(req.ToolIDs) != 3 {
		t.Errorf("expected 3 tool IDs, got %d", len(req.ToolIDs))
	}
	if req.ToolIDs[0] != "weather_lookup" {
		t.Errorf("expected first tool ID weather_lookup, got %q", req.ToolIDs[0])
	}
}

func TestRequest_ZeroValueToolIDs(t *testing.T) {
	req := Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeServiceAccount,
		},
		Model:   "test-model",
		ToolIDs: nil,
	}

	if req.ToolIDs != nil {
		t.Errorf("expected nil ToolIDs, got %v", req.ToolIDs)
	}
}

func TestRouteInfo_WithDeploymentID(t *testing.T) {
	deploymentID := uuid.New().String()
	route := RouteInfo{
		ProviderName:  "gemini",
		ResolvedModel: "models/gemini-2.5-flash",
		DeploymentID:  deploymentID,
	}

	if route.DeploymentID != deploymentID {
		t.Errorf("expected deployment ID %s, got %s", deploymentID, route.DeploymentID)
	}
	if route.ProviderName != "gemini" {
		t.Errorf("expected gemini, got %q", route.ProviderName)
	}
}

func TestRouteInfo_EmptyDeploymentID(t *testing.T) {
	route := RouteInfo{
		ProviderName:  "openai",
		ResolvedModel: "gpt-4o",
		DeploymentID:  "",
	}

	if route.DeploymentID != "" {
		t.Errorf("expected empty DeploymentID, got %q", route.DeploymentID)
	}
}
