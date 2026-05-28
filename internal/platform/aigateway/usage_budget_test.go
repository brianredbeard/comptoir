package aigateway

import (
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

func TestUsageAdapter_CheckBudgetMulti_WorkspaceExceeded(t *testing.T) {
	// Test verifies that when workspace budget is exceeded, the check returns Exceeded=true
	// and ExceededScope="workspace"

	// This test requires a real DB with budgets table — deferred to integration tests
	// Unit test just verifies the interface exists and compiles

	adapter := NewUsageAdapter(nil) // Will panic if called
	adapter.multiScopeEnabled = true

	principal := core.Principal{
		ID:          uuid.New(),
		SubjectType: core.SubjectTypeUser,
	}

	gatewayCtx := core.GatewayContext{
		WorkspaceID: func() *uuid.UUID { id := uuid.New(); return &id }(),
	}

	// This will panic with nil store — actual test needs DB pool
	// Real test is in test/integration/aigateway_budget_test.go
	_ = adapter
	_ = principal
	_ = gatewayCtx

	t.Skip("Requires DB pool — tested in integration tests")
}

func TestUsageAdapter_CheckBudgetMulti_Disabled(t *testing.T) {
	// When multiScopeEnabled=false, CheckBudget should use the old user-only path
	// This is tested via regression tests in Task 9
	t.Skip("Covered by integration regression test")
}

func TestUsageAdapter_CheckBudgetMulti_EvaluationOrder(t *testing.T) {
	// Verify evaluation order: workspace → integration_key → user → service_account
	// When multiple scopes are exceeded, ExceededScope should report the first in this order
	t.Skip("Requires DB pool with multiple budgets — tested in integration tests")
}

func TestUsageAdapter_CheckBudgetMulti_UserLegacyFallback(t *testing.T) {
	// Task 11: Verify that when multiScopeEnabled=true and user has no budget in unified table,
	// CheckBudgetMulti falls back to users.monthly_budget_usd (backward compatibility)
	//
	// Expected behavior:
	// 1. Query budgets table for user scope → no result
	// 2. Query users.monthly_budget_usd → finds $100/month
	// 3. Evaluate budget using legacy value
	// 4. User spend $120 → Exceeded=true, ExceededScope="user"
	//
	// This ensures smooth migration: users with budgets only in old columns still get enforced
	// when multi-scope feature flag is enabled
	t.Skip("Requires DB pool with users table — tested in integration tests")
}
