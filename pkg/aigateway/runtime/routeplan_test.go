package runtime

import (
	"testing"
	"time"
)

func TestDefaultRetryPolicy(t *testing.T) {
	p := DefaultRetryPolicy()

	if p.MaxRetries != 1 {
		t.Errorf("MaxRetries = %d, want 1", p.MaxRetries)
	}
	if p.BackoffInitial != 100*time.Millisecond {
		t.Errorf("BackoffInitial = %v, want 100ms", p.BackoffInitial)
	}
	if p.BackoffMax != 2*time.Second {
		t.Errorf("BackoffMax = %v, want 2s", p.BackoffMax)
	}
}

func TestNoRetryPolicy(t *testing.T) {
	p := NoRetryPolicy()

	if p.MaxRetries != 0 {
		t.Errorf("MaxRetries = %d, want 0", p.MaxRetries)
	}
}

func TestRoutePlan_SingleDeployment(t *testing.T) {
	plan := &RoutePlan{
		Primary: RouteDecision{
			ResolvedModel: "gpt-4o",
			ProviderName:  "openai",
			DeploymentID:  "deploy-1",
		},
		Fallbacks:   nil,
		RetryPolicy: NoRetryPolicy(),
	}

	if len(plan.Fallbacks) != 0 {
		t.Errorf("Fallbacks = %d, want 0", len(plan.Fallbacks))
	}
	if plan.RetryPolicy.MaxRetries != 0 {
		t.Errorf("RetryPolicy.MaxRetries = %d, want 0", plan.RetryPolicy.MaxRetries)
	}
}

func TestErrorClass_Constants(t *testing.T) {
	// Verify the three error classes are distinct
	classes := map[ErrorClass]string{
		ErrorClassNonRetryable: "non_retryable",
		ErrorClassRetryable:    "retryable",
		ErrorClassFallback:     "fallback",
	}

	if len(classes) != 3 {
		t.Error("ErrorClass constants are not distinct")
	}
}
