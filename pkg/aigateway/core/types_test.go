package core

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestPrincipal_Fields(t *testing.T) {
	principal := Principal{
		ID:          uuid.New(),
		SubjectType: SubjectTypeUser,
		AuthMethod:  AuthMethodSession,
		Scopes:      []string{"chat:read", "chat:write"},
	}

	if principal.ID == uuid.Nil {
		t.Error("expected non-nil ID")
	}
	if principal.SubjectType != SubjectTypeUser {
		t.Errorf("expected SubjectTypeUser, got %v", principal.SubjectType)
	}
	if principal.AuthMethod != AuthMethodSession {
		t.Errorf("expected AuthMethodSession, got %v", principal.AuthMethod)
	}
	if len(principal.Scopes) != 2 {
		t.Errorf("expected 2 scopes, got %d", len(principal.Scopes))
	}
}

func TestBudgetResult_Fields(t *testing.T) {
	result := BudgetResult{
		Exceeded: true,
		Warning:  "90% used",
	}

	if !result.Exceeded {
		t.Error("expected Exceeded to be true")
	}
	if result.Warning != "90% used" {
		t.Errorf("expected warning message, got %q", result.Warning)
	}
}

func TestFilteredCandidate_Fields(t *testing.T) {
	fc := FilteredCandidate{
		DeploymentID: "deploy-uuid-123",
		ProviderName: "gemini",
		ModelID:      "models/gemini-2.5-flash",
		FilterName:   "health",
		Reason:       "unhealthy",
	}

	if fc.DeploymentID != "deploy-uuid-123" {
		t.Errorf("expected DeploymentID deploy-uuid-123, got %q", fc.DeploymentID)
	}
	if fc.FilterName != "health" {
		t.Errorf("expected FilterName health, got %q", fc.FilterName)
	}
	if fc.Reason != "unhealthy" {
		t.Errorf("expected Reason unhealthy, got %q", fc.Reason)
	}
}

func TestUsageEvent_Fields(t *testing.T) {
	workspaceID := uuid.New()
	event := UsageEvent{
		UserID:         uuid.New(),
		WorkspaceID:    &workspaceID,
		ProviderName:   "gemini",
		ModelID:        "models/gemini-2.5-flash",
		ConversationID: uuid.New(),
		MessageID:      uuid.New(),
		InputTokens:    100,
		OutputTokens:   50,
	}

	if event.UserID == uuid.Nil {
		t.Error("expected non-nil UserID")
	}
	if event.WorkspaceID == nil {
		t.Error("expected non-nil WorkspaceID")
	}
	if event.ProviderName != "gemini" {
		t.Errorf("expected gemini, got %q", event.ProviderName)
	}
	if event.InputTokens != 100 {
		t.Errorf("expected 100 input tokens, got %d", event.InputTokens)
	}
	if event.OutputTokens != 50 {
		t.Errorf("expected 50 output tokens, got %d", event.OutputTokens)
	}
}

func TestUsageEvent_NilWorkspaceID(t *testing.T) {
	event := UsageEvent{
		UserID:         uuid.New(),
		WorkspaceID:    nil,
		ProviderName:   "openai",
		ModelID:        "gpt-4",
		ConversationID: uuid.Nil,
		MessageID:      uuid.Nil,
		InputTokens:    10,
		OutputTokens:   5,
	}

	if event.WorkspaceID != nil {
		t.Errorf("expected nil WorkspaceID, got %v", event.WorkspaceID)
	}
	if event.ConversationID != uuid.Nil {
		t.Error("expected uuid.Nil for ConversationID")
	}
}

func TestModelInfo_Fields(t *testing.T) {
	model := ModelInfo{
		ID:       "gemini/models/gemini-2.5-flash",
		Name:     "Gemini 2.5 Flash",
		Provider: "gemini",
	}

	if model.ID != "gemini/models/gemini-2.5-flash" {
		t.Errorf("unexpected ID: %q", model.ID)
	}
	if model.Name != "Gemini 2.5 Flash" {
		t.Errorf("unexpected Name: %q", model.Name)
	}
	if model.Provider != "gemini" {
		t.Errorf("unexpected Provider: %q", model.Provider)
	}
}

func TestSentinelErrors_Defined(t *testing.T) {
	tests := []struct {
		name string
		err  error
		msg  string
	}{
		{"ErrUnauthorized", ErrUnauthorized, "unauthorized"},
		{"ErrBudgetExceeded", ErrBudgetExceeded, "budget exceeded"},
		{"ErrPricingNotConfigured", ErrPricingNotConfigured, "pricing not configured"},
		{"ErrProviderUnavailable", ErrProviderUnavailable, "provider unavailable"},
		{"ErrRouteNotFound", ErrRouteNotFound, "route not found"},
		{"ErrNotConfigured", ErrNotConfigured, "not configured"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.err == nil {
				t.Fatalf("%s is nil", tt.name)
			}
			if tt.err.Error() != tt.msg {
				t.Errorf("expected %q, got %q", tt.msg, tt.err.Error())
			}
			// Verify errors.Is works
			if !errors.Is(tt.err, tt.err) {
				t.Errorf("errors.Is failed for %s", tt.name)
			}
		})
	}
}

func TestSentinelErrors_Wrapping(t *testing.T) {
	wrapped := errors.New("context: budget exceeded")
	if errors.Is(wrapped, ErrBudgetExceeded) {
		t.Error("bare error should not match ErrBudgetExceeded without wrapping")
	}

	// Test proper wrapping with %w
	properlyWrapped := errors.Join(ErrBudgetExceeded, errors.New("additional context"))
	if !errors.Is(properlyWrapped, ErrBudgetExceeded) {
		t.Error("errors.Join should preserve errors.Is matching")
	}
}

func TestSplitModelID(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		provider string
		model    string
	}{
		{
			name:     "gemini with internal slashes",
			input:    "gemini/models/gemini-2.5-flash",
			provider: "gemini",
			model:    "models/gemini-2.5-flash",
		},
		{
			name:     "openai simple",
			input:    "openai/gpt-4o",
			provider: "openai",
			model:    "gpt-4o",
		},
		{
			name:     "unqualified model",
			input:    "gpt-4",
			provider: "",
			model:    "gpt-4",
		},
		{
			name:     "empty string",
			input:    "",
			provider: "",
			model:    "",
		},
		{
			name:     "multiple slashes",
			input:    "a/b/c/d",
			provider: "a",
			model:    "b/c/d",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider, model := SplitModelID(tt.input)
			if provider != tt.provider {
				t.Errorf("provider: expected %q, got %q", tt.provider, provider)
			}
			if model != tt.model {
				t.Errorf("model: expected %q, got %q", tt.model, model)
			}
		})
	}
}

func TestDeployment_Fields(t *testing.T) {
	deployment := Deployment{
		ID:                 uuid.New(),
		ProviderName:       "gemini",
		ProviderType:       "gemini",
		ModelID:            "models/gemini-2.5-flash",
		DisplayName:        "Gemini 2.5 Flash",
		Enabled:            true,
		CostPerInputToken:  0.00001,
		CostPerOutputToken: 0.00003,
		SupportsTools:      true,
	}

	if deployment.ID == uuid.Nil {
		t.Error("expected non-nil ID")
	}
	if deployment.ProviderName != "gemini" {
		t.Errorf("expected gemini, got %q", deployment.ProviderName)
	}
	if deployment.ModelID != "models/gemini-2.5-flash" {
		t.Errorf("expected models/gemini-2.5-flash, got %q", deployment.ModelID)
	}
	if !deployment.Enabled {
		t.Error("expected Enabled to be true")
	}
	if !deployment.SupportsTools {
		t.Error("expected SupportsTools to be true")
	}
}

func TestRouteRequest_Fields(t *testing.T) {
	workspaceID := uuid.New()
	req := RouteRequest{
		Principal: Principal{
			ID:          uuid.New(),
			SubjectType: SubjectTypeUser,
			AuthMethod:  AuthMethodSession,
		},
		WorkspaceID: &workspaceID,
		Model:       "gemini/models/gemini-2.5-flash",
	}

	if req.Principal.ID == uuid.Nil {
		t.Error("expected non-nil Principal.ID")
	}
	if req.WorkspaceID == nil {
		t.Error("expected non-nil WorkspaceID")
	}
	if *req.WorkspaceID != workspaceID {
		t.Errorf("WorkspaceID mismatch")
	}
	if req.Model != "gemini/models/gemini-2.5-flash" {
		t.Errorf("expected model, got %q", req.Model)
	}
}

func TestRouteRequest_NilWorkspaceID(t *testing.T) {
	req := RouteRequest{
		Principal: Principal{
			ID:          uuid.New(),
			SubjectType: SubjectTypeServiceAccount,
			AuthMethod:  AuthMethodClientCredential,
		},
		WorkspaceID: nil,
		Model:       "openai/gpt-4o",
	}

	if req.WorkspaceID != nil {
		t.Errorf("expected nil WorkspaceID, got %v", req.WorkspaceID)
	}
	if req.Principal.SubjectType != SubjectTypeServiceAccount {
		t.Errorf("expected service_account, got %v", req.Principal.SubjectType)
	}
}

func TestCapabilities_Fields(t *testing.T) {
	caps := Capabilities{
		SupportsTools:    true,
		MaxContextTokens: 128000,
	}

	if !caps.SupportsTools {
		t.Error("expected SupportsTools=true")
	}
	if caps.MaxContextTokens != 128000 {
		t.Errorf("expected 128000, got %d", caps.MaxContextTokens)
	}
}

func TestCapabilities_ZeroValues(t *testing.T) {
	var caps Capabilities

	if caps.SupportsTools {
		t.Error("expected zero value SupportsTools=false")
	}
	if caps.MaxContextTokens != 0 {
		t.Errorf("expected zero value 0, got %d", caps.MaxContextTokens)
	}
}

func TestModelDetail_Fields(t *testing.T) {
	detail := ModelDetail{
		ID:           "gemini/models/gemini-2.5-flash",
		Name:         "Gemini 2.5 Flash",
		Provider:     "gemini",
		ProviderType: "gemini",
		Capabilities: Capabilities{
			SupportsTools:    true,
			MaxContextTokens: 1000000,
		},
		CreatedAt: 1234567890,
	}

	if detail.ID != "gemini/models/gemini-2.5-flash" {
		t.Errorf("unexpected ID: %q", detail.ID)
	}
	if detail.Name != "Gemini 2.5 Flash" {
		t.Errorf("unexpected Name: %q", detail.Name)
	}
	if detail.Provider != "gemini" {
		t.Errorf("unexpected Provider: %q", detail.Provider)
	}
	if detail.ProviderType != "gemini" {
		t.Errorf("unexpected ProviderType: %q", detail.ProviderType)
	}
	if !detail.Capabilities.SupportsTools {
		t.Error("expected SupportsTools=true")
	}
	if detail.Capabilities.MaxContextTokens != 1000000 {
		t.Errorf("expected 1000000, got %d", detail.Capabilities.MaxContextTokens)
	}
	if detail.CreatedAt != 1234567890 {
		t.Errorf("expected 1234567890, got %d", detail.CreatedAt)
	}
}

func TestErrModelNotFound_Defined(t *testing.T) {
	if ErrModelNotFound == nil {
		t.Fatal("ErrModelNotFound is nil")
	}
	if ErrModelNotFound.Error() != "model not found" {
		t.Errorf("expected 'model not found', got %q", ErrModelNotFound.Error())
	}
	if !errors.Is(ErrModelNotFound, ErrModelNotFound) {
		t.Error("errors.Is failed for ErrModelNotFound")
	}
}

func TestRequestMode_StringRepresentation(t *testing.T) {
	tests := []struct {
		name     string
		mode     RequestMode
		expected string
	}{
		{"workspace scoped", ModeWorkspaceScoped, "workspace_scoped"},
		{"user personal", ModeUserPersonal, "user_personal"},
		{"service account", ModeServiceAccount, "service_account"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if string(tt.mode) != tt.expected {
				t.Errorf("expected %q, got %q", tt.expected, string(tt.mode))
			}
		})
	}
}

func TestGatewayContext_ZeroValue(t *testing.T) {
	var ctx GatewayContext

	if ctx.RequestMode != "" {
		t.Errorf("expected empty RequestMode, got %q", ctx.RequestMode)
	}
	if ctx.EndpointID != nil {
		t.Errorf("expected nil EndpointID, got %v", ctx.EndpointID)
	}
	if ctx.WorkspaceID != nil {
		t.Errorf("expected nil WorkspaceID, got %v", ctx.WorkspaceID)
	}
	if ctx.IntegrationKeyID != nil {
		t.Errorf("expected nil IntegrationKeyID, got %v", ctx.IntegrationKeyID)
	}
}

func TestGatewayContext_Fields(t *testing.T) {
	endpointID := uuid.New()
	workspaceID := uuid.New()
	keyID := uuid.New()

	ctx := GatewayContext{
		RequestMode:      ModeWorkspaceScoped,
		EndpointID:       &endpointID,
		WorkspaceID:      &workspaceID,
		IntegrationKeyID: &keyID,
	}

	if ctx.RequestMode != ModeWorkspaceScoped {
		t.Errorf("expected ModeWorkspaceScoped, got %q", ctx.RequestMode)
	}
	if ctx.EndpointID == nil {
		t.Fatal("expected non-nil EndpointID")
	}
	if *ctx.EndpointID != endpointID {
		t.Errorf("EndpointID mismatch")
	}
	if ctx.WorkspaceID == nil {
		t.Fatal("expected non-nil WorkspaceID")
	}
	if *ctx.WorkspaceID != workspaceID {
		t.Errorf("WorkspaceID mismatch")
	}
	if ctx.IntegrationKeyID == nil {
		t.Fatal("expected non-nil IntegrationKeyID")
	}
	if *ctx.IntegrationKeyID != keyID {
		t.Errorf("IntegrationKeyID mismatch")
	}
}

func TestRouteRequest_WithGatewayContext(t *testing.T) {
	endpointID := uuid.New()
	workspaceID := uuid.New()

	req := RouteRequest{
		Principal: Principal{
			ID:          uuid.New(),
			SubjectType: SubjectTypeUser,
			AuthMethod:  AuthMethodSession,
		},
		WorkspaceID: &workspaceID,
		Model:       "gemini/models/gemini-2.5-flash",
		Gateway: GatewayContext{
			RequestMode: ModeWorkspaceScoped,
			EndpointID:  &endpointID,
			WorkspaceID: &workspaceID,
		},
	}

	if req.Gateway.RequestMode != ModeWorkspaceScoped {
		t.Errorf("expected ModeWorkspaceScoped, got %q", req.Gateway.RequestMode)
	}
	if req.Gateway.EndpointID == nil {
		t.Fatal("expected non-nil Gateway.EndpointID")
	}
	if *req.Gateway.EndpointID != endpointID {
		t.Errorf("Gateway.EndpointID mismatch")
	}
}

func TestResolvedModel_ResolvedCase(t *testing.T) {
	offeringID := uuid.New()
	familyID := uuid.New()

	resolved := ResolvedModel{
		RawInput:          "gpt-4o",
		OfferingID:        &offeringID,
		FamilyID:          &familyID,
		ProviderName:      "openai",
		UpstreamModelID:   "gpt-4o",
		CompatibilityAlias: "gpt-4o",
		IsPassthrough:     false,
	}

	if resolved.RawInput != "gpt-4o" {
		t.Errorf("unexpected RawInput: %q", resolved.RawInput)
	}
	if resolved.OfferingID == nil {
		t.Error("expected non-nil OfferingID for resolved case")
	}
	if *resolved.OfferingID != offeringID {
		t.Error("OfferingID mismatch")
	}
	if resolved.FamilyID == nil {
		t.Error("expected non-nil FamilyID for resolved case")
	}
	if *resolved.FamilyID != familyID {
		t.Error("FamilyID mismatch")
	}
	if resolved.ProviderName != "openai" {
		t.Errorf("unexpected ProviderName: %q", resolved.ProviderName)
	}
	if resolved.UpstreamModelID != "gpt-4o" {
		t.Errorf("unexpected UpstreamModelID: %q", resolved.UpstreamModelID)
	}
	if resolved.IsPassthrough {
		t.Error("expected IsPassthrough=false for resolved case")
	}
}

func TestResolvedModel_PassthroughCase(t *testing.T) {
	resolved := ResolvedModel{
		RawInput:        "customProvider/customModel",
		OfferingID:      nil,
		FamilyID:        nil,
		ProviderName:    "customProvider",
		UpstreamModelID: "customModel",
		IsPassthrough:   true,
	}

	if resolved.RawInput != "customProvider/customModel" {
		t.Errorf("unexpected RawInput: %q", resolved.RawInput)
	}
	if resolved.OfferingID != nil {
		t.Error("expected nil OfferingID for passthrough case")
	}
	if resolved.FamilyID != nil {
		t.Error("expected nil FamilyID for passthrough case")
	}
	if resolved.ProviderName != "customProvider" {
		t.Errorf("unexpected ProviderName: %q", resolved.ProviderName)
	}
	if resolved.UpstreamModelID != "customModel" {
		t.Errorf("unexpected UpstreamModelID: %q", resolved.UpstreamModelID)
	}
	if !resolved.IsPassthrough {
		t.Error("expected IsPassthrough=true for passthrough case")
	}
}

func TestUsageEvent_DualWriteFields(t *testing.T) {
	workspaceID := uuid.New()
	offeringID := uuid.New()
	familyID := uuid.New()

	event := UsageEvent{
		UserID:              uuid.New(),
		WorkspaceID:         &workspaceID,
		ProviderName:        "openai",
		ModelID:             "gpt-4o",
		ProviderOfferingID:  &offeringID,
		ModelFamilyID:       &familyID,
		ConversationID:      uuid.New(),
		MessageID:           uuid.New(),
		InputTokens:         100,
		OutputTokens:        50,
	}

	// Legacy string fields
	if event.ProviderName != "openai" {
		t.Errorf("expected openai, got %q", event.ProviderName)
	}
	if event.ModelID != "gpt-4o" {
		t.Errorf("expected gpt-4o, got %q", event.ModelID)
	}

	// New UUID fields
	if event.ProviderOfferingID == nil {
		t.Error("expected non-nil ProviderOfferingID")
	}
	if *event.ProviderOfferingID != offeringID {
		t.Error("ProviderOfferingID mismatch")
	}
	if event.ModelFamilyID == nil {
		t.Error("expected non-nil ModelFamilyID")
	}
	if *event.ModelFamilyID != familyID {
		t.Error("ModelFamilyID mismatch")
	}
}

func TestUsageEvent_PassthroughNilIDs(t *testing.T) {
	event := UsageEvent{
		UserID:             uuid.New(),
		WorkspaceID:        nil,
		ProviderName:       "customProvider",
		ModelID:            "customModel",
		ProviderOfferingID: nil,
		ModelFamilyID:      nil,
		ConversationID:     uuid.Nil,
		MessageID:          uuid.Nil,
		InputTokens:        10,
		OutputTokens:       5,
	}

	// Passthrough: nil UUID fields
	if event.ProviderOfferingID != nil {
		t.Error("expected nil ProviderOfferingID for passthrough")
	}
	if event.ModelFamilyID != nil {
		t.Error("expected nil ModelFamilyID for passthrough")
	}

	// Legacy strings still populated
	if event.ProviderName != "customProvider" {
		t.Errorf("expected customProvider, got %q", event.ProviderName)
	}
	if event.ModelID != "customModel" {
		t.Errorf("expected customModel, got %q", event.ModelID)
	}
}

func TestRouteRequest_Helpers_WithResolvedModel(t *testing.T) {
	offeringID := uuid.New()
	familyID := uuid.New()

	req := RouteRequest{
		Principal: Principal{
			ID:          uuid.New(),
			SubjectType: SubjectTypeUser,
			AuthMethod:  AuthMethodSession,
		},
		WorkspaceID: nil,
		Model:       "gpt-4o", // raw alias
		Resolved: &ResolvedModel{
			RawInput:        "gpt-4o",
			OfferingID:      &offeringID,
			FamilyID:        &familyID,
			ProviderName:    "openai",
			UpstreamModelID: "gpt-4o",
			IsPassthrough:   false,
		},
	}

	// Helpers should prefer Resolved fields over SplitModelID
	if req.ProviderName() != "openai" {
		t.Errorf("expected openai from resolved, got %q", req.ProviderName())
	}
	if req.ModelID() != "gpt-4o" {
		t.Errorf("expected gpt-4o from resolved, got %q", req.ModelID())
	}
}

func TestRouteRequest_Helpers_FallbackToSplitModelID(t *testing.T) {
	req := RouteRequest{
		Principal: Principal{
			ID:          uuid.New(),
			SubjectType: SubjectTypeUser,
			AuthMethod:  AuthMethodSession,
		},
		WorkspaceID: nil,
		Model:       "gemini/models/gemini-2.5-flash", // composite ID
		Resolved:    nil,                               // no resolved model
	}

	// Helpers should fall back to SplitModelID when Resolved is nil
	if req.ProviderName() != "gemini" {
		t.Errorf("expected gemini from SplitModelID, got %q", req.ProviderName())
	}
	if req.ModelID() != "models/gemini-2.5-flash" {
		t.Errorf("expected models/gemini-2.5-flash from SplitModelID, got %q", req.ModelID())
	}
}

func TestRouteRequest_Helpers_PassthroughStillFallsBack(t *testing.T) {
	req := RouteRequest{
		Principal: Principal{
			ID:          uuid.New(),
			SubjectType: SubjectTypeUser,
			AuthMethod:  AuthMethodSession,
		},
		WorkspaceID: nil,
		Model:       "azure/gpt-4o",
		Resolved: &ResolvedModel{
			RawInput:        "azure/gpt-4o",
			OfferingID:      nil,
			FamilyID:        nil,
			ProviderName:    "azure",
			UpstreamModelID: "gpt-4o",
			IsPassthrough:   true,
		},
	}

	// Even with Resolved set, passthrough uses resolved fields (not SplitModelID)
	if req.ProviderName() != "azure" {
		t.Errorf("expected azure from resolved passthrough, got %q", req.ProviderName())
	}
	if req.ModelID() != "gpt-4o" {
		t.Errorf("expected gpt-4o from resolved passthrough, got %q", req.ModelID())
	}
}
