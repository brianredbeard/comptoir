package aigateway

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/policy"
)

// mapSubject converts a core.Principal to SpiceDB subject type and ID.
func mapSubject(p core.Principal) (subjectType, subjectID string) {
	switch p.SubjectType {
	case core.SubjectTypeUser:
		return "user", p.ID.String()
	case core.SubjectTypeServiceAccount:
		return "service_account", p.ID.String()
	default:
		return "user", p.ID.String()
	}
}

// WorkspaceInvokeStage checks workspace#invoke_gateway permission.
// Skips when WorkspaceID is nil (no workspace context provided).
type WorkspaceInvokeStage struct {
	checker rebac.Checker
}

// NewWorkspaceInvokeStage creates a workspace invoke policy stage.
func NewWorkspaceInvokeStage(checker rebac.Checker) *WorkspaceInvokeStage {
	return &WorkspaceInvokeStage{checker: checker}
}

// Name returns the stage name.
func (s *WorkspaceInvokeStage) Name() string {
	return "workspace_invoke_gateway"
}

// Evaluate checks workspace#invoke_gateway permission.
func (s *WorkspaceInvokeStage) Evaluate(ctx context.Context, req *policy.Request) error {
	if req.WorkspaceID == nil {
		slog.Debug("workspace invoke check skipped — no workspace context")
		return nil
	}

	subjectType, subjectID := mapSubject(req.Principal)

	checkReq := rebac.CheckRequest{
		ResourceType: "workspace",
		ResourceID:   req.WorkspaceID.String(),
		Permission:   "invoke_gateway",
		SubjectType:  subjectType,
		SubjectID:    subjectID,
	}

	allowed, err := s.checker.Check(ctx, checkReq)
	if err != nil {
		return fmt.Errorf("workspace %s invoke_gateway check failed: %w", req.WorkspaceID, err)
	}

	if !allowed {
		return fmt.Errorf("workspace %s: invoke_gateway denied: %w", req.WorkspaceID, policy.ErrPolicyDenied)
	}

	return nil
}

// ModelUseStage checks model#use permission.
type ModelUseStage struct {
	checker rebac.Checker
}

// NewModelUseStage creates a model use policy stage.
func NewModelUseStage(checker rebac.Checker) *ModelUseStage {
	return &ModelUseStage{checker: checker}
}

// Name returns the stage name.
func (m *ModelUseStage) Name() string {
	return "model_use"
}

// Evaluate checks model#use permission.
func (m *ModelUseStage) Evaluate(ctx context.Context, req *policy.Request) error {
	subjectType, subjectID := mapSubject(req.Principal)

	checkReq := rebac.CheckRequest{
		ResourceType: "model",
		ResourceID:   sanitizeSpiceDBID(req.Model),
		Permission:   "use",
		SubjectType:  subjectType,
		SubjectID:    subjectID,
	}

	allowed, err := m.checker.Check(ctx, checkReq)
	if err != nil {
		return fmt.Errorf("model %s use check failed: %w", req.Model, err)
	}

	if !allowed {
		return fmt.Errorf("model %s: use denied: %w", req.Model, policy.ErrPolicyDenied)
	}

	return nil
}

// ProviderUseStage checks provider#use permission.
type ProviderUseStage struct {
	checker rebac.Checker
}

// NewProviderUseStage creates a provider use policy stage.
func NewProviderUseStage(checker rebac.Checker) *ProviderUseStage {
	return &ProviderUseStage{checker: checker}
}

// Name returns the stage name.
func (p *ProviderUseStage) Name() string {
	return "provider_use"
}

// Evaluate checks provider#use permission.
func (p *ProviderUseStage) Evaluate(ctx context.Context, req *policy.Request, route *policy.RouteInfo) error {
	subjectType, subjectID := mapSubject(req.Principal)

	checkReq := rebac.CheckRequest{
		ResourceType: "provider",
		ResourceID:   sanitizeSpiceDBID(route.ProviderName),
		Permission:   "use",
		SubjectType:  subjectType,
		SubjectID:    subjectID,
	}

	allowed, err := p.checker.Check(ctx, checkReq)
	if err != nil {
		return fmt.Errorf("provider %s use check failed: %w", route.ProviderName, err)
	}

	if !allowed {
		return fmt.Errorf("provider %s: use denied: %w", route.ProviderName, policy.ErrPolicyDenied)
	}

	return nil
}
