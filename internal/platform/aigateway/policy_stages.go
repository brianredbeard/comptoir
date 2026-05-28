package aigateway

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/policy"
)

// EnforcementMode determines workspace enforcement behavior for nil workspace contexts.
type EnforcementMode string

const (
	ModeLog     EnforcementMode = "log"     // log + allow
	ModeWarn    EnforcementMode = "warn"    // log warning + allow
	ModeEnforce EnforcementMode = "enforce" // deny with ErrPolicyDenied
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
// Behavior for nil workspace depends on enforcement mode (log, warn, enforce).
// Service accounts always bypass workspace checks regardless of mode.
type WorkspaceInvokeStage struct {
	checker rebac.Checker
	mode    EnforcementMode
}

// NewWorkspaceInvokeStage creates a workspace invoke policy stage with default ModeLog.
func NewWorkspaceInvokeStage(checker rebac.Checker) *WorkspaceInvokeStage {
	return NewWorkspaceInvokeStageWithMode(checker, ModeLog)
}

// NewWorkspaceInvokeStageWithMode creates a workspace invoke policy stage with explicit enforcement mode.
func NewWorkspaceInvokeStageWithMode(checker rebac.Checker, mode EnforcementMode) *WorkspaceInvokeStage {
	return &WorkspaceInvokeStage{checker: checker, mode: mode}
}

// Name returns the stage name.
func (s *WorkspaceInvokeStage) Name() string {
	return "workspace_invoke_gateway"
}

// Evaluate checks workspace#invoke_gateway permission.
func (s *WorkspaceInvokeStage) Evaluate(ctx context.Context, req *policy.Request) error {
	// Service accounts bypass workspace checks in all modes
	if req.Principal.SubjectType == core.SubjectTypeServiceAccount {
		slog.Debug("workspace invoke check skipped — service account")
		return nil
	}

	if req.WorkspaceID == nil {
		// Handle nil workspace based on enforcement mode
		switch s.mode {
		case ModeLog:
			slog.Debug("workspace invoke check skipped — no workspace context (ModeLog)")
			return nil
		case ModeWarn:
			slog.Warn("workspace missing but allowed (ModeWarn) — principal bypasses workspace authz")
			return nil
		case ModeEnforce:
			return fmt.Errorf("workspace required for non-service-account principals: %w", policy.ErrPolicyDenied)
		default:
			// Unknown mode — default to log
			slog.Debug("workspace invoke check skipped — no workspace context (unknown mode, defaulting to log)")
			return nil
		}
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
		ResourceID:   encodeSpiceDBID(req.Model),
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
		ResourceID:   encodeSpiceDBID(route.ProviderName),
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

// GatewayEntryStage checks gateway_endpoint#invoke permission.
// Skips when GatewayContext.EndpointID is nil (backward compatibility).
type GatewayEntryStage struct {
	checker rebac.Checker
}

// NewGatewayEntryStage creates a gateway entry policy stage.
func NewGatewayEntryStage(checker rebac.Checker) *GatewayEntryStage {
	return &GatewayEntryStage{checker: checker}
}

// Name returns the stage name.
func (s *GatewayEntryStage) Name() string {
	return "gateway_entry"
}

// Evaluate checks gateway_endpoint#invoke permission.
func (s *GatewayEntryStage) Evaluate(ctx context.Context, req *policy.Request) error {
	if req.GatewayContext.EndpointID == nil {
		slog.Debug("gateway entry check skipped — no endpoint ID (backward compat)")
		return nil
	}

	subjectType, subjectID := mapSubject(req.Principal)

	checkReq := rebac.CheckRequest{
		ResourceType: "gateway_endpoint",
		ResourceID:   req.GatewayContext.EndpointID.String(),
		Permission:   "invoke",
		SubjectType:  subjectType,
		SubjectID:    subjectID,
	}

	allowed, err := s.checker.Check(ctx, checkReq)
	if err != nil {
		return fmt.Errorf("gateway_endpoint %s invoke check failed: %w", req.GatewayContext.EndpointID, err)
	}

	if !allowed {
		return fmt.Errorf("gateway_endpoint %s: invoke denied: %w", req.GatewayContext.EndpointID, policy.ErrPolicyDenied)
	}

	return nil
}

// ParseEnforcementMode converts a string to EnforcementMode.
// Returns ModeLog for invalid input.
func ParseEnforcementMode(s string) EnforcementMode {
	switch s {
	case "log":
		return ModeLog
	case "warn":
		return ModeWarn
	case "enforce":
		return ModeEnforce
	default:
		return ModeLog
	}
}

// ToolUseStage checks tool#use permission for all tools in the request.
// Uses batch SpiceDB check for efficient multi-tool authorization.
// Supports enforcement modes (log/warn/enforce) matching the workspace rollout pattern.
type ToolUseStage struct {
	checker rebac.Checker
	mode    EnforcementMode
}

// NewToolUseStage creates a tool use policy stage with default ModeLog.
func NewToolUseStage(checker rebac.Checker) *ToolUseStage {
	return NewToolUseStageWithMode(checker, ModeLog)
}

// NewToolUseStageWithMode creates a tool use policy stage with explicit enforcement mode.
func NewToolUseStageWithMode(checker rebac.Checker, mode EnforcementMode) *ToolUseStage {
	return &ToolUseStage{checker: checker, mode: mode}
}

// Name returns the stage name.
func (s *ToolUseStage) Name() string {
	return "tool_use"
}

// Evaluate checks tool#use permission for all tools in the request.
func (s *ToolUseStage) Evaluate(ctx context.Context, req *policy.Request) error {
	if len(req.ToolIDs) == 0 {
		return nil
	}

	subjectType, subjectID := mapSubject(req.Principal)

	// Build bulk check requests — encode tool IDs for SpiceDB compatibility
	checkReqs := make([]rebac.CheckRequest, len(req.ToolIDs))
	for i, toolID := range req.ToolIDs {
		checkReqs[i] = rebac.CheckRequest{
			ResourceType: "tool",
			ResourceID:   encodeSpiceDBID(toolID),
			Permission:   "use",
			SubjectType:  subjectType,
			SubjectID:    subjectID,
		}
	}

	// Batch check all tools
	results, err := s.checker.CheckBulk(ctx, checkReqs)
	if err != nil {
		switch s.mode {
		case ModeEnforce:
			return fmt.Errorf("tool use bulk check failed: %w", err)
		default:
			slog.Warn("tool use bulk check failed", "tool_count", len(req.ToolIDs), "mode", s.mode, "error", err)
			return nil
		}
	}

	// Validate result length matches request length (fail-closed if mismatch)
	if len(results) != len(checkReqs) {
		return fmt.Errorf("tool use check: result count mismatch (%d vs %d): %w", len(results), len(checkReqs), policy.ErrPolicyDenied)
	}

	// Check for denied tools — behavior depends on enforcement mode
	for i, allowed := range results {
		if !allowed {
			switch s.mode {
			case ModeLog:
				slog.Debug("tool use denied (ModeLog, allowing)", "tool", req.ToolIDs[i])
			case ModeWarn:
				slog.Warn("tool use denied (ModeWarn, allowing)", "tool", req.ToolIDs[i])
			case ModeEnforce:
				return fmt.Errorf("tool %s: use denied: %w", req.ToolIDs[i], policy.ErrPolicyDenied)
			}
		}
	}

	return nil
}

// DeploymentUseStage checks model_deployment#use permission.
// Complements ReBACSAuthFilter: filter prunes candidates at routing time,
// stage provides policy-level denial with proper error codes after selection.
// Skips when RouteInfo.DeploymentID is empty (backward compatibility).
type DeploymentUseStage struct {
	checker rebac.Checker
}

// NewDeploymentUseStage creates a deployment use policy stage.
func NewDeploymentUseStage(checker rebac.Checker) *DeploymentUseStage {
	return &DeploymentUseStage{checker: checker}
}

// Name returns the stage name.
func (s *DeploymentUseStage) Name() string {
	return "deployment_use"
}

// Evaluate checks model_deployment#use permission.
func (s *DeploymentUseStage) Evaluate(ctx context.Context, req *policy.Request, route *policy.RouteInfo) error {
	if route.DeploymentID == "" {
		slog.Debug("deployment use check skipped — no deployment ID (backward compat)")
		return nil
	}

	subjectType, subjectID := mapSubject(req.Principal)

	checkReq := rebac.CheckRequest{
		ResourceType: "model_deployment",
		ResourceID:   route.DeploymentID,
		Permission:   "use",
		SubjectType:  subjectType,
		SubjectID:    subjectID,
	}

	allowed, err := s.checker.Check(ctx, checkReq)
	if err != nil {
		return fmt.Errorf("model_deployment %s use check failed: %w", route.DeploymentID, err)
	}

	if !allowed {
		return fmt.Errorf("model_deployment %s: use denied: %w", route.DeploymentID, policy.ErrPolicyDenied)
	}

	return nil
}

// BudgetAuthzStage checks budget#consume permission.
// Splits authorization ("may consume?") from enforcement ("exceeded?").
// Phase 8: Expanded to support all principal-scoped budgets when multiScopeEnabled=true.
type BudgetAuthzStage struct {
	checker           rebac.Checker
	multiScopeEnabled bool // Phase 8: feature flag
}

// NewBudgetAuthzStage creates a budget authorization policy stage with default (single-scope) behavior.
func NewBudgetAuthzStage(checker rebac.Checker) *BudgetAuthzStage {
	return &BudgetAuthzStage{
		checker:           checker,
		multiScopeEnabled: false,
	}
}

// NewBudgetAuthzStageWithMultiScope creates a budget authorization policy stage with multi-scope flag.
func NewBudgetAuthzStageWithMultiScope(checker rebac.Checker, multiScopeEnabled bool) *BudgetAuthzStage {
	return &BudgetAuthzStage{
		checker:           checker,
		multiScopeEnabled: multiScopeEnabled,
	}
}

// Name returns the stage name.
func (s *BudgetAuthzStage) Name() string {
	return "budget_consume"
}

// Evaluate checks budget#consume permission.
// Phase 8: Uses ResolveBudgetIDs (plural) when multiScopeEnabled=true for all principal scopes.
func (s *BudgetAuthzStage) Evaluate(ctx context.Context, req *policy.Request) error {
	var budgetIDs []string

	if s.multiScopeEnabled {
		// Multi-scope path: check all principal-scoped budgets
		budgetIDs = ResolveBudgetIDs(req.GatewayContext, req.Principal)
	} else {
		// Single-scope path (backward compat): workspace-only
		// Service accounts bypass budget checks
		if req.Principal.SubjectType == core.SubjectTypeServiceAccount {
			slog.Debug("budget consume check skipped — service account (single-scope mode)")
			return nil
		}

		budgetID := ResolveBudgetID(req.GatewayContext, req.Principal)
		if budgetID != nil {
			budgetIDs = []string{*budgetID}
		}
	}

	if len(budgetIDs) == 0 {
		slog.Debug("budget consume check skipped — no budget context")
		return nil
	}

	subjectType, subjectID := mapSubject(req.Principal)

	// Phase 8: Only check budget IDs that have tuples in SpiceDB
	// This prevents denying principals when no budget is configured
	var budgetsWithTuples []string
	for _, budgetID := range budgetIDs {
		// Read relationships to see if this budget resource exists in SpiceDB
		rels, err := s.checker.ReadRelationships(ctx, rebac.ReadRelationshipsRequest{
			ResourceType: "budget",
			ResourceID:   budgetID,
			Relation:     "", // empty = all relations
		})
		if err != nil {
			slog.Error("failed to read budget tuples", "budget_id", budgetID, "error", err)
			// Fail-closed: SpiceDB errors should block the request (don't bypass authorization on transient failures)
			return fmt.Errorf("budget tuple discovery failed for %s: %w", budgetID, err)
		}
		if len(rels) > 0 {
			// Budget has tuples — check authorization
			budgetsWithTuples = append(budgetsWithTuples, budgetID)
		}
	}

	if len(budgetsWithTuples) == 0 {
		slog.Debug("budget consume check skipped — no budgets configured (no tuples found)")
		return nil
	}

	// Batch check budget IDs that have tuples
	checkReqs := make([]rebac.CheckRequest, len(budgetsWithTuples))
	for i, budgetID := range budgetsWithTuples {
		checkReqs[i] = rebac.CheckRequest{
			ResourceType: "budget",
			ResourceID:   budgetID,
			Permission:   "consume",
			SubjectType:  subjectType,
			SubjectID:    subjectID,
		}
	}

	results, err := s.checker.CheckBulk(ctx, checkReqs)
	if err != nil {
		return fmt.Errorf("budget consume bulk check failed: %w", err)
	}

	if len(results) != len(checkReqs) {
		return fmt.Errorf("budget consume check: result count mismatch (%d vs %d): %w", len(results), len(checkReqs), policy.ErrPolicyDenied)
	}

	// Check for denied budgets
	for i, allowed := range results {
		if !allowed {
			return fmt.Errorf("budget %s: consume denied: %w", budgetsWithTuples[i], policy.ErrPolicyDenied)
		}
	}

	return nil
}

// ResolveBudgetID resolves the SpiceDB budget resource ID from request context (single-scope, workspace-only).
// Deprecated: Use ResolveBudgetIDs for multi-scope budget enforcement.
// Returns budget-<workspace-uuid> for workspace-scoped requests (tuples seeded by bootstrap).
// Returns nil for user-personal and service accounts.
func ResolveBudgetID(gatewayCtx core.GatewayContext, principal core.Principal) *string {
	switch gatewayCtx.RequestMode {
	case core.ModeWorkspaceScoped:
		if gatewayCtx.WorkspaceID != nil {
			id := "budget-" + gatewayCtx.WorkspaceID.String()
			return &id
		}
	case core.ModeUserPersonal:
		return nil
	case core.ModeServiceAccount:
		return nil
	}
	return nil
}

// ResolveBudgetIDs resolves all applicable SpiceDB budget resource IDs for a request.
// Phase 8: Multi-scope budget authorization.
// Returns budget IDs for: workspace, integration_key, user, service_account (as applicable).
// Provider/deployment budgets are checked by router filter (Task 6), not policy stage.
// NOTE: This returns ALL possible budget IDs from context. The caller (BudgetAuthzStage) must
// filter to only check IDs that have tuples in SpiceDB to avoid denying principals with no budgets configured.
func ResolveBudgetIDs(gatewayCtx core.GatewayContext, principal core.Principal) []string {
	var ids []string

	// Workspace budget (if workspace-scoped)
	if gatewayCtx.WorkspaceID != nil {
		ids = append(ids, "budget-"+gatewayCtx.WorkspaceID.String())
	}

	// Integration key budget (if bound to a key)
	if gatewayCtx.IntegrationKeyID != nil {
		ids = append(ids, "budget-key-"+gatewayCtx.IntegrationKeyID.String())
	}

	// User budget (for user principals)
	if principal.SubjectType == core.SubjectTypeUser {
		ids = append(ids, "budget-user-"+principal.ID.String())
	}

	// Service account budget (for SA principals)
	if principal.SubjectType == core.SubjectTypeServiceAccount {
		ids = append(ids, "budget-sa-"+principal.ID.String())
	}

	return ids
}

// SeedBudgetTuples writes SpiceDB relationships for a budget resource.
// Phase 8: Called by admin API (Task 8) when budgets are created/updated.
// Task 10: Workspace budgets grant consume through workspace->use (schema: consume = manage + consumer + workspace->use).
// Consumer grant strategy differentiated by scope_type:
// - workspace: workspace members can consume via workspace->use (no explicit consumer grant needed)
// - user/service_account: specific grant (only the entity itself can consume)
// - integration_key: specific grant (key owner can consume)
func SeedBudgetTuples(ctx context.Context, checker rebac.Checker, scopeType string, scopeID uuid.UUID, workspaceID *uuid.UUID, ownerUserID ...uuid.UUID) error {
	var updates []rebac.RelationshipUpdate

	budgetResourceID := budgetResourceIDForScope(scopeType, scopeID)

	// workspace relation (if workspace-scoped)
	if workspaceID != nil {
		updates = append(updates, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "budget",
			ResourceID:   budgetResourceID,
			Relation:     "workspace",
			SubjectType:  "workspace",
			SubjectID:    workspaceID.String(),
		})
	}

	// consumer relation (grant strategy by scope_type)
	// Phase 8: No wildcard grants — prevents cross-tenant authorization
	switch scopeType {
	case "workspace":
		// Workspace budget: write both workspace and admin relations
		// workspace relation: enables arrow-based permission (workspace->invoke_gateway)
		// admin relation: grants management permissions
		// Task 10: budget#consume = manage + consumer + workspace->invoke_gateway
		if workspaceID != nil {
			updates = append(updates,
				rebac.RelationshipUpdate{
					Operation:    rebac.RelationshipCreate,
					ResourceType: "budget",
					ResourceID:   budgetResourceID,
					Relation:     "workspace",
					SubjectType:  "workspace",
					SubjectID:    workspaceID.String(),
				},
				rebac.RelationshipUpdate{
					Operation:    rebac.RelationshipCreate,
					ResourceType: "budget",
					ResourceID:   budgetResourceID,
					Relation:     "admin",
					SubjectType:  "workspace",
					SubjectID:    workspaceID.String(),
				},
			)
		}

	case "user":
		// Specific grant: only this user can consume their budget
		updates = append(updates, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "budget",
			ResourceID:   budgetResourceID,
			Relation:     "consumer",
			SubjectType:  "user",
			SubjectID:    scopeID.String(),
		})

	case "service_account":
		// Specific grant: only this SA can consume its budget
		updates = append(updates, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "budget",
			ResourceID:   budgetResourceID,
			Relation:     "consumer",
			SubjectType:  "service_account",
			SubjectID:    scopeID.String(),
		})

	case "integration_key":
		// Integration key budget: grant admin relation to workspace
		if workspaceID != nil {
			updates = append(updates, rebac.RelationshipUpdate{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "budget",
				ResourceID:   budgetResourceID,
				Relation:     "admin",
				SubjectType:  "workspace",
				SubjectID:    workspaceID.String(),
			})
		}
		// Task 5: Grant consumer to key owner so BudgetAuthzStage authorizes the actual requester
		if len(ownerUserID) > 0 {
			updates = append(updates, rebac.RelationshipUpdate{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "budget",
				ResourceID:   budgetResourceID,
				Relation:     "consumer",
				SubjectType:  "user",
				SubjectID:    ownerUserID[0].String(),
			})
		}

	// provider/deployment budgets: not enforced by policy stage (Task 6 router filter)
	default:
		// No consumer grant for provider/deployment scopes
	}

	if len(updates) == 0 {
		return nil
	}

	return checker.WriteRelationships(ctx, updates)
}

// budgetResourceIDForScope constructs a budget resource ID from scope type and ID.
// Follows the budget-<type>-<uuid> convention for non-workspace scopes.
func budgetResourceIDForScope(scopeType string, scopeID uuid.UUID) string {
	switch scopeType {
	case "workspace":
		return "budget-" + scopeID.String()
	case "user":
		return "budget-user-" + scopeID.String()
	case "service_account":
		return "budget-sa-" + scopeID.String()
	case "integration_key":
		return "budget-key-" + scopeID.String()
	case "provider":
		return "budget-provider-" + scopeID.String()
	case "deployment":
		return "budget-deployment-" + scopeID.String()
	default:
		return "budget-" + scopeID.String()
	}
}
