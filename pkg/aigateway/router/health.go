package router

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// DeploymentStatus represents the health state of a deployment.
type DeploymentStatus int

const (
	StatusHealthy   DeploymentStatus = iota
	StatusDegraded                   // errors observed but below unhealthy threshold
	StatusUnhealthy                  // above failure threshold, in cooldown
)

// DeploymentHealth holds per-deployment health state.
type DeploymentHealth struct {
	Status               DeploymentStatus
	ConsecutiveFailures  int
	ConsecutiveSuccesses int       // for recovery hysteresis (RecoveryThreshold)
	LastFailureTime      time.Time
	CooldownExpiry       time.Time
	Probing              bool   // true when a recovery probe is in flight (TryRecoveryProbe)
	ProviderType         string // provider type for per-provider cooldown lookup
}

// HealthConfig holds health tracker configuration.
type HealthConfig struct {
	DegradedThreshold  int                      // consecutive failures to enter degraded (default: 2)
	UnhealthyThreshold int                      // consecutive failures to enter unhealthy (default: 5)
	CooldownDuration   time.Duration            // time in unhealthy before recovery attempt (default: 30s)
	RecoveryThreshold  int                      // consecutive successes to exit degraded (default: 2)
	ProviderCooldowns  map[string]time.Duration // per-provider-type cooldown override (keyed by ProviderType)
}

// HealthTracker maintains in-memory health state for deployments.
type HealthTracker struct {
	mu     sync.RWMutex
	states map[uuid.UUID]*DeploymentHealth
	config HealthConfig
}

// NewHealthTracker creates a HealthTracker with the given configuration.
func NewHealthTracker(config HealthConfig) *HealthTracker {
	return &HealthTracker{
		states: make(map[uuid.UUID]*DeploymentHealth),
		config: config,
	}
}

// getOrCreate returns the health state for a deployment, creating a healthy default if absent.
// Caller must hold at least a read lock; if creating, must hold write lock.
func (ht *HealthTracker) getOrCreate(id uuid.UUID) *DeploymentHealth {
	h, ok := ht.states[id]
	if !ok {
		h = &DeploymentHealth{Status: StatusHealthy}
		ht.states[id] = h
	}
	return h
}

// RecordSuccess records a successful execution for a deployment.
// If healthy: no-op. If degraded: increment ConsecutiveSuccesses, transition to healthy
// when >= RecoveryThreshold. If probing: same recovery logic.
func (ht *HealthTracker) RecordSuccess(deploymentID uuid.UUID, providerType string) {
	ht.mu.Lock()
	defer ht.mu.Unlock()

	h := ht.getOrCreate(deploymentID)
	h.ConsecutiveFailures = 0

	switch h.Status {
	case StatusHealthy:
		// Already healthy, no-op
		return
	case StatusDegraded:
		h.ConsecutiveSuccesses++
		if h.ConsecutiveSuccesses >= ht.config.RecoveryThreshold {
			h.Status = StatusHealthy
			h.ConsecutiveSuccesses = 0
		}
	case StatusUnhealthy:
		if h.Probing {
			h.ConsecutiveSuccesses++
			if h.ConsecutiveSuccesses >= ht.config.RecoveryThreshold {
				h.Status = StatusHealthy
				h.ConsecutiveSuccesses = 0
				h.Probing = false
			}
		}
	}
}

// RecordFailure records a failed execution for a deployment.
func (ht *HealthTracker) RecordFailure(deploymentID uuid.UUID, providerType string) {
	ht.mu.Lock()
	defer ht.mu.Unlock()

	h := ht.getOrCreate(deploymentID)
	h.ProviderType = providerType
	h.ConsecutiveFailures++
	h.ConsecutiveSuccesses = 0
	h.LastFailureTime = time.Now()

	cooldown := ht.CooldownFor(providerType)

	if h.Probing {
		// Recovery probe failed — reset cooldown, stay unhealthy
		h.Probing = false
		h.CooldownExpiry = time.Now().Add(cooldown)
		return
	}

	if h.ConsecutiveFailures >= ht.config.UnhealthyThreshold {
		h.Status = StatusUnhealthy
		h.CooldownExpiry = time.Now().Add(cooldown)
	} else if h.ConsecutiveFailures >= ht.config.DegradedThreshold {
		h.Status = StatusDegraded
	}
}

// GetHealth returns the current health state for a deployment.
// Returns healthy for unknown deployments.
func (ht *HealthTracker) GetHealth(deploymentID uuid.UUID) DeploymentHealth {
	ht.mu.RLock()
	defer ht.mu.RUnlock()

	h, ok := ht.states[deploymentID]
	if !ok {
		return DeploymentHealth{Status: StatusHealthy}
	}
	return *h
}

// IsAvailable returns true if a deployment can receive requests.
// Healthy and degraded are available. Unhealthy is available only if cooldown has expired.
func (ht *HealthTracker) IsAvailable(deploymentID uuid.UUID) bool {
	ht.mu.RLock()
	defer ht.mu.RUnlock()

	h, ok := ht.states[deploymentID]
	if !ok {
		return true // unknown = healthy
	}

	switch h.Status {
	case StatusHealthy, StatusDegraded:
		return true
	case StatusUnhealthy:
		return time.Now().After(h.CooldownExpiry)
	}
	return false
}

// TryRecoveryProbe atomically transitions a cooldown-expired unhealthy deployment to probing state.
// Only the first caller after cooldown expiry gets true. Prevents thundering herd on recovery.
func (ht *HealthTracker) TryRecoveryProbe(deploymentID uuid.UUID) bool {
	ht.mu.Lock()
	defer ht.mu.Unlock()

	h, ok := ht.states[deploymentID]
	if !ok {
		return false // unknown = healthy, no probe needed
	}

	if h.Status != StatusUnhealthy {
		return false
	}
	if h.Probing {
		return false // already probing
	}
	if !time.Now().After(h.CooldownExpiry) {
		return false // cooldown not expired
	}

	h.Probing = true
	h.ConsecutiveSuccesses = 0
	return true
}

// IsCoolingDown returns true if a deployment is unhealthy with active cooldown.
func (ht *HealthTracker) IsCoolingDown(deploymentID uuid.UUID) bool {
	ht.mu.RLock()
	defer ht.mu.RUnlock()

	h, ok := ht.states[deploymentID]
	if !ok {
		return false
	}
	return h.Status == StatusUnhealthy && time.Now().Before(h.CooldownExpiry)
}

// ReportSuccess implements runtime.HealthReporter.
func (ht *HealthTracker) ReportSuccess(deploymentID uuid.UUID, providerType string) {
	ht.RecordSuccess(deploymentID, providerType)
}

// ReportFailure implements runtime.HealthReporter.
func (ht *HealthTracker) ReportFailure(deploymentID uuid.UUID, providerType string, _ error) {
	ht.RecordFailure(deploymentID, providerType)
}

// CooldownFor returns the cooldown duration for a given provider type.
// Falls back to the global CooldownDuration if no override is configured.
func (ht *HealthTracker) CooldownFor(providerType string) time.Duration {
	if d, ok := ht.config.ProviderCooldowns[providerType]; ok {
		return d
	}
	return ht.config.CooldownDuration
}

// HealthFilter implements CandidateFilter using HealthTracker state.
type HealthFilter struct {
	tracker         *HealthTracker
	includeDegraded bool // if true, degraded deployments pass (deprioritized by scorer)
}

// NewHealthFilter creates a HealthFilter.
func NewHealthFilter(tracker *HealthTracker, includeDegraded bool) *HealthFilter {
	return &HealthFilter{tracker: tracker, includeDegraded: includeDegraded}
}

// Filter removes unhealthy deployments from the candidate set.
// For cooldown-expired deployments, acquires a recovery probe token — only the first
// concurrent caller gets the deployment included.
func (hf *HealthFilter) Filter(ctx context.Context, candidates []core.Deployment) ([]core.Deployment, error) {
	passed, _, err := hf.FilterWithTrace(ctx, candidates)
	return passed, err
}

// FilterWithTrace implements TracingFilter by returning both survivors and filtered candidates with reasons.
func (hf *HealthFilter) FilterWithTrace(_ context.Context, candidates []core.Deployment) ([]core.Deployment, []core.FilteredCandidate, error) {
	passed := make([]core.Deployment, 0, len(candidates))
	var filtered []core.FilteredCandidate

	for _, c := range candidates {
		health := hf.tracker.GetHealth(c.ID)
		switch health.Status {
		case StatusHealthy:
			passed = append(passed, c)
		case StatusDegraded:
			if hf.includeDegraded {
				passed = append(passed, c)
			} else {
				filtered = append(filtered, core.FilteredCandidate{
					DeploymentID: c.ID.String(),
					ProviderName: c.ProviderName,
					ModelID:      c.ModelID,
					FilterName:   "health",
					Reason:       "degraded+excluded",
				})
			}
		case StatusUnhealthy:
			// Only include if cooldown expired AND we can acquire the probe token
			if hf.tracker.TryRecoveryProbe(c.ID) {
				passed = append(passed, c)
			} else {
				reason := "unhealthy"
				if health.CooldownExpiry.IsZero() {
					reason = "cooldown"
				}
				filtered = append(filtered, core.FilteredCandidate{
					DeploymentID: c.ID.String(),
					ProviderName: c.ProviderName,
					ModelID:      c.ModelID,
					FilterName:   "health",
					Reason:       reason,
				})
			}
		}
	}

	return passed, filtered, nil
}
