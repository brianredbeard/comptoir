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
