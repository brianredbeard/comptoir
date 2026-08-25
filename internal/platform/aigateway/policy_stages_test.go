package aigateway

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/policy"
)

// Mock rebac.Checker for testing
type mockChecker struct {
	allowed            bool
	err                error
	lastCheck          rebac.CheckRequest
	capturedReqs       []rebac.CheckRequest
	capturedRelUpdates []rebac.RelationshipUpdate // For SeedBudgetTuples tests
}

func (m *mockChecker) Check(_ context.Context, req rebac.CheckRequest) (bool, error) {
	m.lastCheck = req
	if m.capturedReqs != nil {
		m.capturedReqs = append(m.capturedReqs, req)
	}
	return m.allowed, m.err
}

func (m *mockChecker) LookupResources(_ context.Context, _ rebac.LookupRequest) (*rebac.LookupResult, error) {
	return nil, errors.New("not implemented")
}

func (m *mockChecker) LookupSubjects(_ context.Context, _ rebac.LookupRequest) ([]string, error) {
	return nil, errors.New("not implemented")
}

func (m *mockChecker) WriteRelationships(_ context.Context, updates []rebac.RelationshipUpdate) error {
	if m.err != nil {
		return m.err
	}
	if m.capturedRelUpdates != nil {
		m.capturedRelUpdates = append(m.capturedRelUpdates, updates...)
	}
	return nil
}

func (m *mockChecker) ReadRelationships(_ context.Context, req rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	if m.err != nil {
		return nil, m.err
	}
	// For budget authorization tests: return non-empty if checking budget resource
	// This simulates "budget tuple exists" for authorization checks
	if req.ResourceType == "budget" && req.ResourceID != "" {
		// Return a dummy relation to signal "budget exists"
		return []rebac.Relationship{
			{
				ResourceType: req.ResourceType,
				ResourceID:   req.ResourceID,
				Relation:     "admin",
				SubjectType:  "workspace",
				SubjectID:    "ws-123",
			},
		}, nil
	}
	return []rebac.Relationship{}, nil
}

func (m *mockChecker) CheckBulk(_ context.Context, reqs []rebac.CheckRequest) ([]bool, error) {
	if m.err != nil {
		return nil, m.err
	}
	// Return m.allowed for all requests
	results := make([]bool, len(reqs))
	for i := range results {
		results[i] = m.allowed
	}
	// Capture for verification
	if m.capturedReqs != nil {
		m.capturedReqs = append(m.capturedReqs, reqs...)
	}
	return results, nil
}

func TestWorkspaceInvokeStage_Allowed(t *testing.T) {
	checker := &mockChecker{allowed: true}
	stage := NewWorkspaceInvokeStage(checker)

	workspaceID := uuid.New()
	userID := uuid.New()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          userID,
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		WorkspaceID:    &workspaceID,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("expected nil for allowed check, got %v", err)
	}

	// Verify CheckRequest fields
	if checker.lastCheck.ResourceType != "workspace" {
		t.Errorf("expected workspace resource type, got %q", checker.lastCheck.ResourceType)
	}
	if checker.lastCheck.ResourceID != workspaceID.String() {
		t.Errorf("expected workspace ID %s, got %q", workspaceID, checker.lastCheck.ResourceID)
	}
	if checker.lastCheck.Permission != "invoke_gateway" {
		t.Errorf("expected invoke_gateway permission, got %q", checker.lastCheck.Permission)
	}
	if checker.lastCheck.SubjectType != "user" {
		t.Errorf("expected user subject type, got %q", checker.lastCheck.SubjectType)
	}
	if checker.lastCheck.SubjectID != userID.String() {
		t.Errorf("expected user ID %s, got %q", userID, checker.lastCheck.SubjectID)
	}
}

func TestWorkspaceInvokeStage_Denied(t *testing.T) {
	checker := &mockChecker{allowed: false}
	stage := NewWorkspaceInvokeStage(checker)

	workspaceID := uuid.New()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		WorkspaceID:    &workspaceID,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err == nil {
		t.Fatal("expected error for denied check, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied, got %v", err)
	}
}

func TestWorkspaceInvokeStage_NilWorkspaceSkipped(t *testing.T) {
	checker := &mockChecker{allowed: false} // Would deny if called
	stage := NewWorkspaceInvokeStage(checker)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		WorkspaceID:    nil, // No workspace context
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("expected nil when workspace is nil (skipped), got %v", err)
	}
}

func TestWorkspaceInvokeStage_CheckerError(t *testing.T) {
	checkerErr := errors.New("SpiceDB connection failed")
	checker := &mockChecker{err: checkerErr}
	stage := NewWorkspaceInvokeStage(checker)

	workspaceID := uuid.New()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		WorkspaceID:    &workspaceID,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err == nil {
		t.Fatal("expected error from checker, got nil")
	}
	if !errors.Is(err, checkerErr) {
		t.Errorf("expected wrapped checker error, got %v", err)
	}
}

func TestWorkspaceInvokeStage_ServiceAccountSubject(t *testing.T) {
	// Service accounts bypass workspace check entirely (checker never called)
	checker := &mockChecker{allowed: true}
	stage := NewWorkspaceInvokeStage(checker)

	workspaceID := uuid.New()
	saID := uuid.New()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          saID,
			SubjectType: core.SubjectTypeServiceAccount,
		},
		Model:          "test-model",
		WorkspaceID:    &workspaceID,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("expected nil for service account bypass, got %v", err)
	}

	// Verify checker was NOT called (service account bypass)
	if checker.lastCheck.ResourceType != "" {
		t.Error("expected checker NOT to be called for service account, but was called")
	}
}

func TestModelUseStage_Allowed(t *testing.T) {
	checker := &mockChecker{allowed: true}
	stage := NewModelUseStage(checker)

	userID := uuid.New()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          userID,
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "gemini/models/gemini-2.5-flash",
		WorkspaceID:    nil,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("expected nil for allowed check, got %v", err)
	}

	// Verify CheckRequest fields
	if checker.lastCheck.ResourceType != "model" {
		t.Errorf("expected model resource type, got %q", checker.lastCheck.ResourceType)
	}
	if checker.lastCheck.ResourceID != "gemini/models/gemini-2=2e5-flash" {
		t.Errorf("expected encoded model ID, got %q", checker.lastCheck.ResourceID)
	}
	if checker.lastCheck.Permission != "use" {
		t.Errorf("expected use permission, got %q", checker.lastCheck.Permission)
	}
}

func TestModelUseStage_Denied(t *testing.T) {
	checker := &mockChecker{allowed: false}
	stage := NewModelUseStage(checker)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "restricted-model",
		WorkspaceID:    nil,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err == nil {
		t.Fatal("expected error for denied check, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied, got %v", err)
	}
}

func TestModelUseStage_CheckerError(t *testing.T) {
	checkerErr := errors.New("ReBAC error")
	checker := &mockChecker{err: checkerErr}
	stage := NewModelUseStage(checker)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		WorkspaceID:    nil,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err == nil {
		t.Fatal("expected checker error, got nil")
	}
	if !errors.Is(err, checkerErr) {
		t.Errorf("expected wrapped checker error, got %v", err)
	}
}

func TestProviderUseStage_Allowed(t *testing.T) {
	checker := &mockChecker{allowed: true}
	stage := NewProviderUseStage(checker)

	userID := uuid.New()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          userID,
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		WorkspaceID:    nil,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	route := &policy.RouteInfo{
		ProviderName:  "ramalama",
		ResolvedModel: "models/gemini-2.5-flash",
	}

	err := stage.Evaluate(context.Background(), req, route)
	if err != nil {
		t.Errorf("expected nil for allowed check, got %v", err)
	}

	// Verify CheckRequest uses provider name from route
	if checker.lastCheck.ResourceType != "provider" {
		t.Errorf("expected provider resource type, got %q", checker.lastCheck.ResourceType)
	}
	if checker.lastCheck.ResourceID != "ramalama" {
		t.Errorf("expected provider name ramalama, got %q", checker.lastCheck.ResourceID)
	}
	if checker.lastCheck.Permission != "use" {
		t.Errorf("expected use permission, got %q", checker.lastCheck.Permission)
	}
}

func TestProviderUseStage_Denied(t *testing.T) {
	checker := &mockChecker{allowed: false}
	stage := NewProviderUseStage(checker)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		WorkspaceID:    nil,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	route := &policy.RouteInfo{
		ProviderName:  "restricted-provider",
		ResolvedModel: "some-model",
	}

	err := stage.Evaluate(context.Background(), req, route)
	if err == nil {
		t.Fatal("expected error for denied check, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied, got %v", err)
	}
}

func TestProviderUseStage_CheckerError(t *testing.T) {
	checkerErr := errors.New("ReBAC lookup failed")
	checker := &mockChecker{err: checkerErr}
	stage := NewProviderUseStage(checker)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		WorkspaceID:    nil,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	route := &policy.RouteInfo{
		ProviderName:  "test-provider",
		ResolvedModel: "test-model",
	}

	err := stage.Evaluate(context.Background(), req, route)
	if err == nil {
		t.Fatal("expected checker error, got nil")
	}
	if !errors.Is(err, checkerErr) {
		t.Errorf("expected wrapped checker error, got %v", err)
	}
}

// Test compile-time interface satisfaction
func TestPolicyStages_SatisfyInterfaces(t *testing.T) {
	checker := &mockChecker{}

	var _ policy.Stage = NewWorkspaceInvokeStage(checker)
	var _ policy.Stage = NewModelUseStage(checker)
	var _ policy.PostRouteStage = NewProviderUseStage(checker)
}

func TestGatewayEntryStage_Allowed(t *testing.T) {
	checker := &mockChecker{allowed: true}
	stage := NewGatewayEntryStage(checker)

	endpointID := uuid.New()
	userID := uuid.New()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          userID,
			SubjectType: core.SubjectTypeUser,
		},
		Model: "test-model",
		GatewayContext: core.GatewayContext{
			EndpointID: &endpointID,
		},
		ToolIDs: nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("expected nil for allowed check, got %v", err)
	}

	// Verify CheckRequest fields
	if checker.lastCheck.ResourceType != "gateway_endpoint" {
		t.Errorf("expected gateway_endpoint resource type, got %q", checker.lastCheck.ResourceType)
	}
	if checker.lastCheck.ResourceID != endpointID.String() {
		t.Errorf("expected endpoint ID %s, got %q", endpointID, checker.lastCheck.ResourceID)
	}
	if checker.lastCheck.Permission != "invoke" {
		t.Errorf("expected invoke permission, got %q", checker.lastCheck.Permission)
	}
	if checker.lastCheck.SubjectType != "user" {
		t.Errorf("expected user subject type, got %q", checker.lastCheck.SubjectType)
	}
}

func TestGatewayEntryStage_Denied(t *testing.T) {
	checker := &mockChecker{allowed: false}
	stage := NewGatewayEntryStage(checker)

	endpointID := uuid.New()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model: "test-model",
		GatewayContext: core.GatewayContext{
			EndpointID: &endpointID,
		},
		ToolIDs: nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err == nil {
		t.Fatal("expected error for denied check, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied, got %v", err)
	}
}

func TestGatewayEntryStage_NilEndpointSkipped(t *testing.T) {
	checker := &mockChecker{allowed: false}
	stage := NewGatewayEntryStage(checker)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model: "test-model",
		GatewayContext: core.GatewayContext{
			EndpointID: nil,
		},
		ToolIDs: nil,
	}

	// Should NOT call checker (backward compat)
	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("expected nil for nil endpoint (backward compat), got %v", err)
	}

	// Verify checker was NOT called
	if checker.lastCheck.ResourceType != "" {
		t.Errorf("expected checker NOT to be called, but got call for %s", checker.lastCheck.ResourceType)
	}
}

func TestGatewayEntryStage_CheckerError(t *testing.T) {
	checkerErr := errors.New("spicedb connection failed")
	checker := &mockChecker{err: checkerErr}
	stage := NewGatewayEntryStage(checker)

	endpointID := uuid.New()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model: "test-model",
		GatewayContext: core.GatewayContext{
			EndpointID: &endpointID,
		},
		ToolIDs: nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err == nil {
		t.Fatal("expected error from checker, got nil")
	}
	if !errors.Is(err, checkerErr) {
		t.Errorf("expected wrapped checker error, got %v", err)
	}
}

func TestWorkspaceInvokeStage_EnforcementModeLog(t *testing.T) {
	// ModeLog: nil workspace → log + allow (checker not called)
	checker := &mockChecker{allowed: false}
	stage := NewWorkspaceInvokeStageWithMode(checker, ModeLog)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		WorkspaceID:    nil,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("ModeLog should allow nil workspace, got error: %v", err)
	}

	// Checker should not be called
	if checker.lastCheck.ResourceType != "" {
		t.Error("expected no checker call in ModeLog for nil workspace")
	}
}

func TestWorkspaceInvokeStage_EnforcementModeWarn(t *testing.T) {
	// ModeWarn: nil workspace → log warning + allow
	checker := &mockChecker{allowed: false}
	stage := NewWorkspaceInvokeStageWithMode(checker, ModeWarn)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		WorkspaceID:    nil,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("ModeWarn should allow nil workspace, got error: %v", err)
	}
}

func TestWorkspaceInvokeStage_EnforcementModeEnforce(t *testing.T) {
	// ModeEnforce: nil workspace → deny
	checker := &mockChecker{allowed: false}
	stage := NewWorkspaceInvokeStageWithMode(checker, ModeEnforce)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		WorkspaceID:    nil,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err == nil {
		t.Fatal("ModeEnforce should deny nil workspace for non-service-account, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied, got %v", err)
	}
}

func TestWorkspaceInvokeStage_ServiceAccountBypassAllModes(t *testing.T) {
	// Service accounts bypass workspace check in ALL modes
	checker := &mockChecker{allowed: false}

	modes := []EnforcementMode{ModeLog, ModeWarn, ModeEnforce}
	for _, mode := range modes {
		t.Run(string(mode), func(t *testing.T) {
			stage := NewWorkspaceInvokeStageWithMode(checker, mode)

			req := &policy.Request{
				Principal: core.Principal{
					ID:          uuid.New(),
					SubjectType: core.SubjectTypeServiceAccount,
				},
				Model:          "test-model",
				WorkspaceID:    nil,
				GatewayContext: core.GatewayContext{},
				ToolIDs:        nil,
			}

			err := stage.Evaluate(context.Background(), req)
			if err != nil {
				t.Errorf("service account should bypass in %s mode, got error: %v", mode, err)
			}

			// Checker should not be called
			if checker.lastCheck.ResourceType != "" {
				t.Errorf("service account should bypass checker in %s mode", mode)
			}
		})
	}
}

func TestWorkspaceInvokeStage_EnforceModeWithWorkspace(t *testing.T) {
	// ModeEnforce with workspace present → normal check
	checker := &mockChecker{allowed: true}
	stage := NewWorkspaceInvokeStageWithMode(checker, ModeEnforce)

	workspaceID := uuid.New()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		WorkspaceID:    &workspaceID,
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("expected nil with workspace present, got %v", err)
	}

	// Verify checker was called
	if checker.lastCheck.ResourceType != "workspace" {
		t.Error("expected workspace check when workspace present")
	}
}

// mockCheckerWithBulk extends mockChecker to capture bulk check requests
type mockCheckerWithBulk struct {
	mockChecker
	bulkResults      []bool
	bulkErr          error
	capturedBulkReqs []rebac.CheckRequest
}

func (m *mockCheckerWithBulk) CheckBulk(_ context.Context, reqs []rebac.CheckRequest) ([]bool, error) {
	if m.capturedBulkReqs != nil {
		m.capturedBulkReqs = append(m.capturedBulkReqs, reqs...)
	}
	return m.bulkResults, m.bulkErr
}

func TestToolUseStage_AllToolsAllowed(t *testing.T) {
	checker := &mockCheckerWithBulk{
		bulkResults:      []bool{true, true, true},
		capturedBulkReqs: []rebac.CheckRequest{},
	}
	stage := NewToolUseStage(checker)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		ToolIDs:        []string{"weather_lookup", "calculator", "search"},
		GatewayContext: core.GatewayContext{},
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("expected nil when all tools allowed, got %v", err)
	}

	// Verify bulk check was called with correct parameters
	if len(checker.capturedBulkReqs) != 3 {
		t.Errorf("expected 3 bulk check requests, got %d", len(checker.capturedBulkReqs))
	}
	for i, req := range checker.capturedBulkReqs {
		if req.ResourceType != "tool" {
			t.Errorf("check[%d]: expected tool resource type, got %q", i, req.ResourceType)
		}
		if req.Permission != "use" {
			t.Errorf("check[%d]: expected use permission, got %q", i, req.Permission)
		}
	}
}

func TestToolUseStage_OneDenied(t *testing.T) {
	// Tool 2 (calculator) is denied — request fails in enforce mode
	checker := &mockCheckerWithBulk{
		bulkResults: []bool{true, false, true},
	}
	stage := NewToolUseStageWithMode(checker, ModeEnforce)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		ToolIDs:        []string{"weather_lookup", "calculator", "search"},
		GatewayContext: core.GatewayContext{},
	}

	err := stage.Evaluate(context.Background(), req)
	if err == nil {
		t.Fatal("expected error when tool denied, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied, got %v", err)
	}
}

func TestToolUseStage_NoToolsInRequest(t *testing.T) {
	// Should be no-op when ToolIDs is nil or empty
	checker := &mockCheckerWithBulk{}
	stage := NewToolUseStage(checker)

	tests := []struct {
		name    string
		toolIDs []string
	}{
		{"nil toolIDs", nil},
		{"empty toolIDs", []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := &policy.Request{
				Principal: core.Principal{
					ID:          uuid.New(),
					SubjectType: core.SubjectTypeUser,
				},
				Model:          "test-model",
				ToolIDs:        tt.toolIDs,
				GatewayContext: core.GatewayContext{},
			}

			err := stage.Evaluate(context.Background(), req)
			if err != nil {
				t.Errorf("expected nil for %s, got %v", tt.name, err)
			}

			// Verify CheckBulk was NOT called
			if len(checker.capturedBulkReqs) > 0 {
				t.Errorf("expected no bulk check for %s, but got %d calls", tt.name, len(checker.capturedBulkReqs))
			}
		})
	}
}

func TestToolUseStage_SpiceDBError(t *testing.T) {
	checkerErr := errors.New("spicedb connection failed")
	checker := &mockCheckerWithBulk{
		bulkErr: checkerErr,
	}
	stage := NewToolUseStageWithMode(checker, ModeEnforce)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		ToolIDs:        []string{"weather_lookup"},
		GatewayContext: core.GatewayContext{},
	}

	err := stage.Evaluate(context.Background(), req)
	if err == nil {
		t.Fatal("expected error from checker, got nil")
	}
	if !errors.Is(err, checkerErr) {
		t.Errorf("expected wrapped checker error, got %v", err)
	}
}

func TestDeploymentUseStage_Allowed(t *testing.T) {
	checker := &mockChecker{allowed: true}
	stage := NewDeploymentUseStage(checker)

	deploymentID := uuid.New().String()
	userID := uuid.New()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          userID,
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}
	route := &policy.RouteInfo{
		ProviderName:  "gemini",
		ResolvedModel: "models/gemini-2.5-flash",
		DeploymentID:  deploymentID,
	}

	err := stage.Evaluate(context.Background(), req, route)
	if err != nil {
		t.Errorf("expected nil for allowed check, got %v", err)
	}

	// Verify CheckRequest fields
	if checker.lastCheck.ResourceType != "model_deployment" {
		t.Errorf("expected model_deployment resource type, got %q", checker.lastCheck.ResourceType)
	}
	if checker.lastCheck.ResourceID != deploymentID {
		t.Errorf("expected deployment ID %s, got %q", deploymentID, checker.lastCheck.ResourceID)
	}
	if checker.lastCheck.Permission != "use" {
		t.Errorf("expected use permission, got %q", checker.lastCheck.Permission)
	}
	if checker.lastCheck.SubjectType != "user" {
		t.Errorf("expected user subject type, got %q", checker.lastCheck.SubjectType)
	}
}

func TestDeploymentUseStage_Denied(t *testing.T) {
	checker := &mockChecker{allowed: false}
	stage := NewDeploymentUseStage(checker)

	deploymentID := uuid.New().String()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}
	route := &policy.RouteInfo{
		ProviderName:  "openai",
		ResolvedModel: "gpt-4o",
		DeploymentID:  deploymentID,
	}

	err := stage.Evaluate(context.Background(), req, route)
	if err == nil {
		t.Fatal("expected error for denied check, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied, got %v", err)
	}
}

func TestDeploymentUseStage_MissingDeploymentID(t *testing.T) {
	// Should be no-op when DeploymentID is empty (backward compat)
	checker := &mockChecker{allowed: false}
	stage := NewDeploymentUseStage(checker)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}
	route := &policy.RouteInfo{
		ProviderName:  "test",
		ResolvedModel: "test-model",
		DeploymentID:  "",
	}

	err := stage.Evaluate(context.Background(), req, route)
	if err != nil {
		t.Errorf("expected nil for missing deployment ID (backward compat), got %v", err)
	}

	// Verify checker was NOT called
	if checker.lastCheck.ResourceType != "" {
		t.Error("expected no checker call for missing deployment ID")
	}
}

func TestDeploymentUseStage_CheckerError(t *testing.T) {
	checkerErr := errors.New("spicedb connection failed")
	checker := &mockChecker{err: checkerErr}
	stage := NewDeploymentUseStage(checker)

	deploymentID := uuid.New().String()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		GatewayContext: core.GatewayContext{},
		ToolIDs:        nil,
	}
	route := &policy.RouteInfo{
		ProviderName:  "gemini",
		ResolvedModel: "test-model",
		DeploymentID:  deploymentID,
	}

	err := stage.Evaluate(context.Background(), req, route)
	if err == nil {
		t.Fatal("expected error from checker, got nil")
	}
	if !errors.Is(err, checkerErr) {
		t.Errorf("expected wrapped checker error, got %v", err)
	}
}

func TestBudgetAuthzStage_WorkspaceScopedAllowed(t *testing.T) {
	checker := &mockChecker{
		allowed:      true,
		capturedReqs: []rebac.CheckRequest{},
	}
	stage := NewBudgetAuthzStage(checker)

	workspaceID := uuid.New()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:       "test-model",
		WorkspaceID: &workspaceID,
		GatewayContext: core.GatewayContext{
			RequestMode: core.ModeWorkspaceScoped,
			WorkspaceID: &workspaceID,
		},
		ToolIDs: nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("expected nil for allowed check, got %v", err)
	}

	// Verify budget check was made (single-scope mode)
	if len(checker.capturedReqs) == 0 {
		t.Fatal("expected at least one budget check, got none")
	}

	// Verify budget ID is workspace-based
	expectedBudgetID := "budget-" + workspaceID.String()

	// Find the workspace budget check in captured requests
	found := false
	for _, check := range checker.capturedReqs {
		if check.ResourceID == expectedBudgetID && check.ResourceType == "budget" && check.Permission == "consume" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected budget check for %s, not found in %d captured requests", expectedBudgetID, len(checker.capturedReqs))
	}
}

func TestBudgetAuthzStage_UserPersonalSkipped(t *testing.T) {
	// User-personal mode skips SpiceDB check — SQL enforcement handles user budgets
	checker := &mockChecker{allowed: false}
	stage := NewBudgetAuthzStage(checker)

	userID := uuid.New()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          userID,
			SubjectType: core.SubjectTypeUser,
		},
		Model:       "test-model",
		WorkspaceID: nil,
		GatewayContext: core.GatewayContext{
			RequestMode: core.ModeUserPersonal,
		},
		ToolIDs: nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("expected nil for user-personal (deferred to SQL), got %v", err)
	}

	// Verify checker was NOT called (user-personal skips SpiceDB)
	if checker.lastCheck.ResourceType != "" {
		t.Error("expected no checker call for user-personal mode")
	}
}

func TestBudgetAuthzStage_Denied(t *testing.T) {
	checker := &mockChecker{allowed: false}
	stage := NewBudgetAuthzStage(checker)

	workspaceID := uuid.New()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:       "test-model",
		WorkspaceID: &workspaceID,
		GatewayContext: core.GatewayContext{
			RequestMode: core.ModeWorkspaceScoped,
			WorkspaceID: &workspaceID,
		},
		ToolIDs: nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err == nil {
		t.Fatal("expected error for denied budget, got nil")
	}
	if !errors.Is(err, policy.ErrPolicyDenied) {
		t.Errorf("expected ErrPolicyDenied, got %v", err)
	}
}

func TestBudgetAuthzStage_ServiceAccountBypass(t *testing.T) {
	// Service accounts should bypass budget check
	checker := &mockChecker{allowed: false}
	stage := NewBudgetAuthzStage(checker)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeServiceAccount,
		},
		Model: "test-model",
		GatewayContext: core.GatewayContext{
			RequestMode: core.ModeServiceAccount,
		},
		ToolIDs: nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("expected nil for service account bypass, got %v", err)
	}

	// Verify checker was NOT called
	if checker.lastCheck.ResourceType != "" {
		t.Error("expected no checker call for service account")
	}
}

func TestBudgetAuthzStage_WorkspaceMemberConsume(t *testing.T) {
	// Verify workspace members can consume workspace budgets through workspace->use
	// This test documents the expected behavior after schema fix (workspace->use added to consume permission)
	checker := &mockChecker{
		allowed:      true,
		capturedReqs: []rebac.CheckRequest{},
	}
	stage := NewBudgetAuthzStage(checker)

	workspaceID := uuid.New()
	memberID := uuid.New() // Regular member, not workspace admin/owner

	req := &policy.Request{
		Principal: core.Principal{
			ID:          memberID,
			SubjectType: core.SubjectTypeUser,
		},
		Model:       "test-model",
		WorkspaceID: &workspaceID,
		GatewayContext: core.GatewayContext{
			RequestMode: core.ModeWorkspaceScoped,
			WorkspaceID: &workspaceID,
		},
		ToolIDs: nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("expected nil for workspace member (has workspace->use), got %v", err)
	}

	// Verify budget check was made for workspace budget
	if len(checker.capturedReqs) == 0 {
		t.Fatal("expected budget check, got none")
	}

	expectedBudgetID := "budget-" + workspaceID.String()
	found := false
	for _, check := range checker.capturedReqs {
		if check.ResourceID == expectedBudgetID && check.ResourceType == "budget" && check.Permission == "consume" {
			found = true
			// Verify subject is the member, not the workspace
			if check.SubjectType != "user" || check.SubjectID != memberID.String() {
				t.Errorf("expected user:%s, got %s:%s", memberID, check.SubjectType, check.SubjectID)
			}
			break
		}
	}
	if !found {
		t.Errorf("expected budget#consume check for %s", expectedBudgetID)
	}
}

func TestBudgetAuthzStage_NoBudgetContext(t *testing.T) {
	// No workspace, no user personal mode → no budget to check
	checker := &mockChecker{allowed: false}
	stage := NewBudgetAuthzStage(checker)

	req := &policy.Request{
		Principal: core.Principal{
			ID:          uuid.New(),
			SubjectType: core.SubjectTypeUser,
		},
		Model:          "test-model",
		WorkspaceID:    nil,
		GatewayContext: core.GatewayContext{}, // No mode set
		ToolIDs:        nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("expected nil when no budget context, got %v", err)
	}

	// Verify checker was NOT called
	if checker.lastCheck.ResourceType != "" {
		t.Error("expected no checker call when no budget context")
	}
}

func TestParseEnforcementMode(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected EnforcementMode
	}{
		{"log", "log", ModeLog},
		{"warn", "warn", ModeWarn},
		{"enforce", "enforce", ModeEnforce},
		{"invalid defaults to log", "invalid", ModeLog},
		{"empty defaults to log", "", ModeLog},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ParseEnforcementMode(tt.input)
			if result != tt.expected {
				t.Errorf("expected %q, got %q", tt.expected, result)
			}
		})
	}
}
