package core

import (
	"testing"
)

func TestBudgetResult_BackwardCompatibility(t *testing.T) {
	// Verify that the expanded BudgetResult is backward-compatible with existing usage
	// The Exceeded and Warning fields remain unchanged

	result := BudgetResult{
		Exceeded:      true,
		ExceededScope: "workspace",
		Warning:       "80% used",
	}

	if !result.Exceeded {
		t.Error("Exceeded field should be true")
	}
	if result.Warning != "80% used" {
		t.Errorf("Warning = %q, want %q", result.Warning, "80% used")
	}
	if result.ExceededScope != "workspace" {
		t.Errorf("ExceededScope = %q, want %q", result.ExceededScope, "workspace")
	}
}

func TestBudgetResult_MultiScope(t *testing.T) {
	// Test multi-scope breakdown
	result := BudgetResult{
		Exceeded:      true,
		ExceededScope: "workspace",
		Warning:       "",
		ScopeResults: []ScopeResult{
			{
				ScopeType:    "workspace",
				ScopeID:      "ws-123",
				LimitUSD:     1000.00,
				CurrentSpend: 1050.00,
				Exceeded:     true,
				Warning:      "",
			},
			{
				ScopeType:    "user",
				ScopeID:      "user-456",
				LimitUSD:     500.00,
				CurrentSpend: 250.00,
				Exceeded:     false,
				Warning:      "50% used",
			},
		},
	}

	if len(result.ScopeResults) != 2 {
		t.Errorf("len(ScopeResults) = %d, want 2", len(result.ScopeResults))
	}

	// Verify workspace scope
	ws := result.ScopeResults[0]
	if ws.ScopeType != "workspace" || ws.Exceeded != true {
		t.Errorf("workspace scope: type=%q exceeded=%v, want type=workspace exceeded=true", ws.ScopeType, ws.Exceeded)
	}

	// Verify user scope
	user := result.ScopeResults[1]
	if user.ScopeType != "user" || user.Exceeded != false {
		t.Errorf("user scope: type=%q exceeded=%v, want type=user exceeded=false", user.ScopeType, user.Exceeded)
	}
}
