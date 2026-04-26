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
	allowed      bool
	err          error
	lastCheck    rebac.CheckRequest
	capturedReqs []rebac.CheckRequest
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

func (m *mockChecker) WriteRelationships(_ context.Context, _ []rebac.RelationshipUpdate) error {
	return errors.New("not implemented")
}

func (m *mockChecker) ReadRelationships(_ context.Context, _ rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, errors.New("not implemented")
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
		Model:       "test-model",
		WorkspaceID: &workspaceID,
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
		Model:       "test-model",
		WorkspaceID: &workspaceID,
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
		Model:       "test-model",
		WorkspaceID: nil, // No workspace context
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
		Model:       "test-model",
		WorkspaceID: &workspaceID,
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
	checker := &mockChecker{allowed: true}
	stage := NewWorkspaceInvokeStage(checker)

	workspaceID := uuid.New()
	saID := uuid.New()
	req := &policy.Request{
		Principal: core.Principal{
			ID:          saID,
			SubjectType: core.SubjectTypeServiceAccount,
		},
		Model:       "test-model",
		WorkspaceID: &workspaceID,
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("expected nil for allowed check, got %v", err)
	}

	// Verify subject mapping
	if checker.lastCheck.SubjectType != "service_account" {
		t.Errorf("expected service_account subject type, got %q", checker.lastCheck.SubjectType)
	}
	if checker.lastCheck.SubjectID != saID.String() {
		t.Errorf("expected SA ID %s, got %q", saID, checker.lastCheck.SubjectID)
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
		Model:       "gemini/models/gemini-2.5-flash",
		WorkspaceID: nil,
	}

	err := stage.Evaluate(context.Background(), req)
	if err != nil {
		t.Errorf("expected nil for allowed check, got %v", err)
	}

	// Verify CheckRequest fields
	if checker.lastCheck.ResourceType != "model" {
		t.Errorf("expected model resource type, got %q", checker.lastCheck.ResourceType)
	}
	if checker.lastCheck.ResourceID != "gemini/models/gemini-2.5-flash" {
		t.Errorf("expected model ID from request, got %q", checker.lastCheck.ResourceID)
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
		Model:       "restricted-model",
		WorkspaceID: nil,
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
		Model:       "test-model",
		WorkspaceID: nil,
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
		Model:       "test-model",
		WorkspaceID: nil,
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
		Model:       "test-model",
		WorkspaceID: nil,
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
		Model:       "test-model",
		WorkspaceID: nil,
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
