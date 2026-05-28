//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/platform/aigateway"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/policy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGatewayPipeline_FullAuthorizationChain tests all 7 policy stages against real SpiceDB.
func TestGatewayPipeline_FullAuthorizationChain(t *testing.T) {
	requireSpiceDB(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err, "failed to create SpiceDB client")
	defer client.Close()

	workspaceID := uuid.New()
	userID := uuid.New()
	endpointID := uuid.New()
	deploymentID := uuid.New().String()
	budgetID := "budget-" + workspaceID.String()
	modelID := "test/model-1"
	providerName := "test-provider"
	toolID := "weather_lookup"

	// Setup: grant all permissions
	err = client.WriteRelationships(ctx, []rebac.RelationshipUpdate{
		// gateway_endpoint#invoke
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "gateway_endpoint",
			ResourceID:   endpointID.String(),
			Relation:     "invoker",
			SubjectType:  "user",
			SubjectID:    userID.String(),
		},
		// workspace#invoke_gateway
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "workspace",
			ResourceID:   workspaceID.String(),
			Relation:     "gateway_invoker",
			SubjectType:  "user",
			SubjectID:    userID.String(),
		},
		// budget#consume
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "budget",
			ResourceID:   budgetID,
			Relation:     "consumer",
			SubjectType:  "user",
			SubjectID:    userID.String(),
		},
		// model#use
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "model",
			ResourceID:   modelID,
			Relation:     "user_access",
			SubjectType:  "user",
			SubjectID:    userID.String(),
		},
		// tool#use
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "tool",
			ResourceID:   toolID,
			Relation:     "user_access",
			SubjectType:  "user",
			SubjectID:    userID.String(),
		},
		// provider#use
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "provider",
			ResourceID:   providerName,
			Relation:     "user_access",
			SubjectType:  "user",
			SubjectID:    userID.String(),
		},
		// model_deployment#use
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "model_deployment",
			ResourceID:   deploymentID,
			Relation:     "user_access",
			SubjectType:  "user",
			SubjectID:    userID.String(),
		},
	})
	require.NoError(t, err, "failed to setup permissions")

	// Build pipeline with all 7 stages
	pipeline := policy.NewPipeline(
		policy.WithPreflightStages(
			aigateway.NewGatewayEntryStage(client),
			aigateway.NewWorkspaceInvokeStageWithMode(client, aigateway.ModeEnforce),
			aigateway.NewBudgetAuthzStage(client),
			aigateway.NewModelUseStage(client),
			aigateway.NewToolUseStageWithMode(client, aigateway.ModeEnforce),
		),
		policy.WithPostRouteStages(
			aigateway.NewProviderUseStage(client),
			aigateway.NewDeploymentUseStage(client),
		),
	)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          userID,
			SubjectType: core.SubjectTypeUser,
		},
		Model:       modelID,
		WorkspaceID: &workspaceID,
		GatewayContext: core.GatewayContext{
			RequestMode: core.ModeWorkspaceScoped,
			EndpointID:  &endpointID,
			WorkspaceID: &workspaceID,
		},
		ToolIDs: []string{toolID},
	}

	// All permissions granted → should pass
	err = pipeline.EvaluatePreflight(ctx, req)
	assert.NoError(t, err, "preflight should pass when all permissions granted")

	route := &policy.RouteInfo{
		ProviderName:  providerName,
		ResolvedModel: "resolved-model",
		DeploymentID:  deploymentID,
	}

	err = pipeline.EvaluatePostRoute(ctx, req, route)
	assert.NoError(t, err, "post-route should pass when all permissions granted")
}

// TestGatewayPipeline_RevokeOnePermission tests that revoking any single permission causes denial.
func TestGatewayPipeline_RevokeOnePermission(t *testing.T) {
	requireSpiceDB(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err)
	defer client.Close()

	userID := uuid.New()
	modelID := "test/model-revoke"

	// Setup: grant model#use
	err = client.WriteRelationships(ctx, []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "model",
			ResourceID:   modelID,
			Relation:     "user_access",
			SubjectType:  "user",
			SubjectID:    userID.String(),
		},
	})
	require.NoError(t, err)

	// Build pipeline with just ModelUseStage for focused test
	pipeline := policy.NewPipeline(
		policy.WithPreflightStages(
			aigateway.NewModelUseStage(client),
		),
	)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          userID,
			SubjectType: core.SubjectTypeUser,
		},
		Model:          modelID,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	// Should pass with permission
	err = pipeline.EvaluatePreflight(ctx, req)
	assert.NoError(t, err, "should pass with model#use granted")

	// Revoke permission
	err = client.WriteRelationships(ctx, []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipDelete,
			ResourceType: "model",
			ResourceID:   modelID,
			Relation:     "user_access",
			SubjectType:  "user",
			SubjectID:    userID.String(),
		},
	})
	require.NoError(t, err)

	// Should now fail
	err = pipeline.EvaluatePreflight(ctx, req)
	assert.Error(t, err, "should fail after revoking model#use")
	assert.ErrorIs(t, err, policy.ErrPolicyDenied)
}

// TestGatewayPipeline_ServiceAccountBypass tests that service accounts bypass workspace and budget checks.
func TestGatewayPipeline_ServiceAccountBypass(t *testing.T) {
	requireSpiceDB(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err)
	defer client.Close()

	saID := uuid.New()
	modelID := "test/sa-model"

	// Grant only model#use (no workspace or budget permissions)
	err = client.WriteRelationships(ctx, []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "model",
			ResourceID:   modelID,
			Relation:     "user_access",
			SubjectType:  "service_account",
			SubjectID:    saID.String(),
		},
	})
	require.NoError(t, err)

	// Grant gateway_endpoint#invoke for service account (mirrors bootstrap)
	endpointID := uuid.New()
	err = client.WriteRelationships(ctx, []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "gateway_endpoint",
			ResourceID:   endpointID.String(),
			Relation:     "invoker",
			SubjectType:  "service_account",
			SubjectID:    saID.String(),
		},
	})
	require.NoError(t, err)

	// Grant provider#use, model_deployment#use, and tool#use for full pipeline coverage
	deploymentID := uuid.New().String()
	providerName := "test-sa-provider"
	toolID := "sa_test_tool"
	err = client.WriteRelationships(ctx, []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "provider",
			ResourceID:   providerName,
			Relation:     "user_access",
			SubjectType:  "service_account",
			SubjectID:    saID.String(),
		},
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "model_deployment",
			ResourceID:   deploymentID,
			Relation:     "user_access",
			SubjectType:  "service_account",
			SubjectID:    saID.String(),
		},
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "tool",
			ResourceID:   toolID,
			Relation:     "user_access",
			SubjectType:  "service_account",
			SubjectID:    saID.String(),
		},
	})
	require.NoError(t, err)

	// Build pipeline with ALL production stages including post-route
	pipeline := policy.NewPipeline(
		policy.WithPreflightStages(
			aigateway.NewGatewayEntryStage(client),
			aigateway.NewWorkspaceInvokeStageWithMode(client, aigateway.ModeEnforce),
			aigateway.NewBudgetAuthzStage(client),
			aigateway.NewModelUseStage(client),
			aigateway.NewToolUseStageWithMode(client, aigateway.ModeEnforce),
		),
		policy.WithPostRouteStages(
			aigateway.NewProviderUseStage(client),
			aigateway.NewDeploymentUseStage(client),
		),
	)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          saID,
			SubjectType: core.SubjectTypeServiceAccount,
		},
		Model:       modelID,
		WorkspaceID: nil, // No workspace
		GatewayContext: core.GatewayContext{
			RequestMode: core.ModeServiceAccount,
			EndpointID:  &endpointID,
		},
		ToolIDs: []string{toolID},
	}

	// Preflight should pass — service accounts bypass workspace and budget, tools checked against provisioned tuples
	err = pipeline.EvaluatePreflight(ctx, req)
	assert.NoError(t, err, "service account should bypass workspace and budget checks")

	// Post-route should also pass with provisioned provider/deployment tuples
	route := &policy.RouteInfo{
		ProviderName:  providerName,
		ResolvedModel: "resolved-model",
		DeploymentID:  deploymentID,
	}
	err = pipeline.EvaluatePostRoute(ctx, req, route)
	assert.NoError(t, err, "service account should pass post-route checks with provisioned tuples")
}
