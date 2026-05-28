package router

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func defaultHealthConfig() HealthConfig {
	return HealthConfig{
		DegradedThreshold:  2,
		UnhealthyThreshold: 5,
		CooldownDuration:   30 * time.Second,
		RecoveryThreshold:  2,
	}
}

func TestHealthTracker_UnknownDeploymentIsHealthy(t *testing.T) {
	ht := NewHealthTracker(defaultHealthConfig())
	id := uuid.New()

	health := ht.GetHealth(id)
	if health.Status != StatusHealthy {
		t.Errorf("expected healthy, got %v", health.Status)
	}
	if !ht.IsAvailable(id) {
		t.Error("expected available for unknown deployment")
	}
}

func TestHealthTracker_TransitionToDegraded(t *testing.T) {
	ht := NewHealthTracker(defaultHealthConfig())
	id := uuid.New()

	ht.RecordFailure(id, "test")
	ht.RecordFailure(id, "test") // threshold = 2

	health := ht.GetHealth(id)
	if health.Status != StatusDegraded {
		t.Errorf("expected degraded, got %v", health.Status)
	}
	if !ht.IsAvailable(id) {
		t.Error("degraded should still be available")
	}
}

func TestHealthTracker_TransitionToUnhealthy(t *testing.T) {
	ht := NewHealthTracker(defaultHealthConfig())
	id := uuid.New()

	for i := 0; i < 5; i++ {
		ht.RecordFailure(id, "test")
	}

	health := ht.GetHealth(id)
	if health.Status != StatusUnhealthy {
		t.Errorf("expected unhealthy, got %v", health.Status)
	}
	if ht.IsAvailable(id) {
		t.Error("unhealthy with active cooldown should not be available")
	}
}

func TestHealthTracker_CooldownExpiry(t *testing.T) {
	cfg := defaultHealthConfig()
	cfg.CooldownDuration = 1 * time.Millisecond
	ht := NewHealthTracker(cfg)
	id := uuid.New()

	for i := 0; i < 5; i++ {
		ht.RecordFailure(id, "test")
	}

	time.Sleep(5 * time.Millisecond)

	if !ht.IsAvailable(id) {
		t.Error("expected available after cooldown expiry")
	}
}

func TestHealthTracker_TryRecoveryProbe_Exclusivity(t *testing.T) {
	cfg := defaultHealthConfig()
	cfg.CooldownDuration = 1 * time.Millisecond
	ht := NewHealthTracker(cfg)
	id := uuid.New()

	for i := 0; i < 5; i++ {
		ht.RecordFailure(id, "test")
	}

	time.Sleep(5 * time.Millisecond)

	// First caller gets the probe
	if !ht.TryRecoveryProbe(id) {
		t.Error("first caller should get recovery probe")
	}

	// Second caller is denied
	if ht.TryRecoveryProbe(id) {
		t.Error("second caller should be denied recovery probe")
	}
}

func TestHealthTracker_RecordSuccess_ResetsToHealthy(t *testing.T) {
	ht := NewHealthTracker(defaultHealthConfig())
	id := uuid.New()

	// Single failure doesn't reach degraded threshold
	ht.RecordFailure(id, "test")
	ht.RecordSuccess(id, "test")

	health := ht.GetHealth(id)
	if health.Status != StatusHealthy {
		t.Errorf("expected healthy after success, got %v", health.Status)
	}
	if health.ConsecutiveFailures != 0 {
		t.Errorf("expected 0 failures, got %d", health.ConsecutiveFailures)
	}
}

func TestHealthTracker_RecoveryHysteresis(t *testing.T) {
	cfg := defaultHealthConfig()
	cfg.RecoveryThreshold = 2
	ht := NewHealthTracker(cfg)
	id := uuid.New()

	// Get to degraded
	ht.RecordFailure(id, "test")
	ht.RecordFailure(id, "test")

	if ht.GetHealth(id).Status != StatusDegraded {
		t.Fatal("expected degraded")
	}

	// First success: should stay degraded (need 2 for recovery)
	ht.RecordSuccess(id, "test")
	if ht.GetHealth(id).Status != StatusDegraded {
		t.Errorf("expected still degraded after 1 success, got %v", ht.GetHealth(id).Status)
	}

	// Second success: should transition to healthy
	ht.RecordSuccess(id, "test")
	if ht.GetHealth(id).Status != StatusHealthy {
		t.Errorf("expected healthy after 2 successes, got %v", ht.GetHealth(id).Status)
	}
}

func TestHealthTracker_RecoveryProbe_SuccessResetsToHealthy(t *testing.T) {
	cfg := defaultHealthConfig()
	cfg.CooldownDuration = 1 * time.Millisecond
	cfg.RecoveryThreshold = 1 // single success sufficient for recovery from probing
	ht := NewHealthTracker(cfg)
	id := uuid.New()

	// Get to unhealthy
	for i := 0; i < 5; i++ {
		ht.RecordFailure(id, "test")
	}

	time.Sleep(5 * time.Millisecond)
	ht.TryRecoveryProbe(id)
	ht.RecordSuccess(id, "test")

	health := ht.GetHealth(id)
	if health.Status != StatusHealthy {
		t.Errorf("expected healthy after probe success, got %v", health.Status)
	}
}

func TestHealthTracker_RecoveryProbe_FailureResetsCooldown(t *testing.T) {
	cfg := defaultHealthConfig()
	cfg.CooldownDuration = 50 * time.Millisecond
	ht := NewHealthTracker(cfg)
	id := uuid.New()

	// Get to unhealthy
	for i := 0; i < 5; i++ {
		ht.RecordFailure(id, "test")
	}

	time.Sleep(55 * time.Millisecond) // wait for cooldown
	ht.TryRecoveryProbe(id)
	ht.RecordFailure(id, "test") // probe failed

	health := ht.GetHealth(id)
	if health.Status != StatusUnhealthy {
		t.Errorf("expected still unhealthy, got %v", health.Status)
	}
	if health.Probing {
		t.Error("probing should be cleared after failure")
	}
	// New cooldown should be set
	if ht.IsAvailable(id) {
		t.Error("should not be available right after failed probe")
	}
}

func TestHealthTracker_ProviderCooldowns(t *testing.T) {
	cfg := defaultHealthConfig()
	cfg.CooldownDuration = 1 * time.Hour // global: very long
	cfg.ProviderCooldowns = map[string]time.Duration{
		"fast-provider": 1 * time.Millisecond,
	}
	ht := NewHealthTracker(cfg)
	id := uuid.New()

	// Get to unhealthy
	for i := 0; i < 5; i++ {
		ht.RecordFailure(id, "test")
	}

	time.Sleep(5 * time.Millisecond)

	// Global cooldown hasn't expired, but this deployment's provider type is "fast-provider"
	// We need a way to pass provider type — this test verifies the CooldownFor method
	cd := ht.CooldownFor("fast-provider")
	if cd != 1*time.Millisecond {
		t.Errorf("expected 1ms cooldown for fast-provider, got %v", cd)
	}

	cd = ht.CooldownFor("other-provider")
	if cd != 1*time.Hour {
		t.Errorf("expected 1h cooldown for other-provider, got %v", cd)
	}
}

// HealthFilter tests

func TestHealthFilter_HealthyPass(t *testing.T) {
	ht := NewHealthTracker(defaultHealthConfig())
	hf := NewHealthFilter(ht, true)
	deps := testDeployments(3)

	result, err := hf.Filter(context.Background(), deps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 3 {
		t.Errorf("expected 3 candidates, got %d", len(result))
	}
}

func TestHealthFilter_UnhealthyExcluded(t *testing.T) {
	ht := NewHealthTracker(defaultHealthConfig())
	hf := NewHealthFilter(ht, true)
	deps := testDeployments(3)

	// Make first deployment unhealthy
	for i := 0; i < 5; i++ {
		ht.RecordFailure(deps[0].ID, "test")
	}

	result, err := hf.Filter(context.Background(), deps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Errorf("expected 2 candidates (unhealthy excluded), got %d", len(result))
	}
}

func TestHealthFilter_DegradedConfigurable(t *testing.T) {
	ht := NewHealthTracker(defaultHealthConfig())
	deps := testDeployments(3)

	// Make first deployment degraded
	ht.RecordFailure(deps[0].ID, "test")
	ht.RecordFailure(deps[0].ID, "test")

	// includeDegraded = true
	hf := NewHealthFilter(ht, true)
	result, err := hf.Filter(context.Background(), deps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 3 {
		t.Errorf("with includeDegraded=true: expected 3, got %d", len(result))
	}

	// includeDegraded = false
	hf = NewHealthFilter(ht, false)
	result, err = hf.Filter(context.Background(), deps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Errorf("with includeDegraded=false: expected 2, got %d", len(result))
	}
}

func TestHealthFilter_CooldownExpiredWithProbe(t *testing.T) {
	cfg := defaultHealthConfig()
	cfg.CooldownDuration = 1 * time.Millisecond
	ht := NewHealthTracker(cfg)
	hf := NewHealthFilter(ht, true)
	deps := testDeployments(2)

	// Make first deployment unhealthy
	for i := 0; i < 5; i++ {
		ht.RecordFailure(deps[0].ID, "test")
	}

	time.Sleep(5 * time.Millisecond)

	// After cooldown, filter should include the deployment (probe acquired)
	result, err := hf.Filter(context.Background(), deps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Errorf("expected 2 candidates (cooldown expired, probe acquired), got %d", len(result))
	}

	// Second filter call: probe already taken, should exclude
	result, err = hf.Filter(context.Background(), deps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Errorf("expected 1 candidate (probe already taken), got %d", len(result))
	}
}

func TestHealthFilter_AllUnhealthy(t *testing.T) {
	ht := NewHealthTracker(defaultHealthConfig())
	hf := NewHealthFilter(ht, true)
	deps := testDeployments(2)

	for _, d := range deps {
		for i := 0; i < 5; i++ {
			ht.RecordFailure(d.ID, "test")
		}
	}

	result, err := hf.Filter(context.Background(), deps)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 0 {
		t.Errorf("expected 0 candidates (all unhealthy), got %d", len(result))
	}
}

func TestHealthTracker_ConcurrentAccess(t *testing.T) {
	ht := NewHealthTracker(defaultHealthConfig())
	id := uuid.New()

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			ht.RecordFailure(id, "test")
		}()
		go func() {
			defer wg.Done()
			ht.RecordSuccess(id, "test")
		}()
	}
	wg.Wait()

	// Should not panic or race — actual state is non-deterministic
	_ = ht.GetHealth(id)
	_ = ht.IsAvailable(id)
}

// Phase 8B filter trace tests

func TestHealthFilter_FilterWithTrace_UnhealthyReason(t *testing.T) {
	ht := NewHealthTracker(defaultHealthConfig())
	id1 := uuid.New()
	id2 := uuid.New()

	// Mark id1 as unhealthy (5 failures)
	for i := 0; i < 5; i++ {
		ht.RecordFailure(id1, "test")
	}

	deps := testDeployments(2)
	deps[0].ID = id1
	deps[1].ID = id2

	hf := NewHealthFilter(ht, true)
	passed, filtered, err := hf.FilterWithTrace(context.Background(), deps)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(passed) != 1 {
		t.Errorf("expected 1 passed candidate, got %d", len(passed))
	}
	if len(filtered) != 1 {
		t.Fatalf("expected 1 filtered candidate, got %d", len(filtered))
	}
	if filtered[0].DeploymentID != id1.String() {
		t.Errorf("expected filtered deployment %s, got %s", id1, filtered[0].DeploymentID)
	}
	if filtered[0].FilterName != "health" {
		t.Errorf("expected FilterName health, got %s", filtered[0].FilterName)
	}
	// Reason should be either "unhealthy" or "cooldown" depending on timing
	if filtered[0].Reason != "unhealthy" && filtered[0].Reason != "cooldown" {
		t.Errorf("expected Reason unhealthy or cooldown, got %s", filtered[0].Reason)
	}
}

func TestHealthFilter_FilterWithTrace_DegradedExcluded(t *testing.T) {
	ht := NewHealthTracker(defaultHealthConfig())
	id1 := uuid.New()

	// Mark as degraded (2 failures, threshold = 2)
	ht.RecordFailure(id1, "test")
	ht.RecordFailure(id1, "test")

	deps := testDeployments(1)
	deps[0].ID = id1

	hf := NewHealthFilter(ht, false) // includeDegraded=false
	passed, filtered, err := hf.FilterWithTrace(context.Background(), deps)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(passed) != 0 {
		t.Errorf("expected 0 passed candidates (degraded excluded), got %d", len(passed))
	}
	if len(filtered) != 1 {
		t.Fatalf("expected 1 filtered candidate, got %d", len(filtered))
	}
	if filtered[0].Reason != "degraded+excluded" {
		t.Errorf("expected Reason degraded+excluded, got %s", filtered[0].Reason)
	}
}

func TestHealthFilter_FilterWithTrace_AllHealthy(t *testing.T) {
	ht := NewHealthTracker(defaultHealthConfig())
	deps := testDeployments(2)

	hf := NewHealthFilter(ht, true)
	passed, filtered, err := hf.FilterWithTrace(context.Background(), deps)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(passed) != 2 {
		t.Errorf("expected 2 passed candidates, got %d", len(passed))
	}
	if len(filtered) != 0 {
		t.Errorf("expected 0 filtered candidates (all healthy), got %d", len(filtered))
	}
}
