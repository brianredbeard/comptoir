package router

import (
	"context"
	"sort"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// ScoredCandidate pairs a deployment with a numeric score (higher = preferred).
// Phase 8B addition: HealthStatus flows health state from scorer to planner to RouteDecision.
type ScoredCandidate struct {
	Deployment   core.Deployment
	Score        float64
	HealthStatus DeploymentStatus // health state at scoring time (for X-Gateway-Degraded header)
}

// RouteScorer assigns scores to candidates for selection ordering.
type RouteScorer interface {
	Score(ctx context.Context, candidates []core.Deployment) []ScoredCandidate
}

// HealthStateProvider provides health state for scoring decisions.
// Decouples scorer from HealthTracker implementation.
type HealthStateProvider interface {
	GetHealth(deploymentID uuid.UUID) DeploymentHealth
}

// RoutePreference configures the scoring strategy.
type RoutePreference int

const (
	PreferHealthFirst   RoutePreference = iota // default: health > cost > input order
	PreferCheapestFirst                        // cost > health > input order
	PreferBalanced                             // weighted blend of health and cost
)

// PriorityScorer scores by health state and cost, deterministic within same inputs.
type PriorityScorer struct {
	health     HealthStateProvider
	preference RoutePreference
}

// NewPriorityScorer creates a scorer. Nil health provider = all candidates score equally.
func NewPriorityScorer(health HealthStateProvider, preference RoutePreference) *PriorityScorer {
	return &PriorityScorer{health: health, preference: preference}
}

// Score assigns scores and returns candidates sorted by score descending, stable-sorted.
// Phase 8B: also captures health status for threading to RouteDecision.Degraded.
func (ps *PriorityScorer) Score(_ context.Context, candidates []core.Deployment) []ScoredCandidate {
	scored := make([]ScoredCandidate, len(candidates))
	for i, c := range candidates {
		// Capture health status at scoring time for Phase 8B degraded header
		healthStatus := StatusHealthy // default when no health tracker
		if ps.health != nil {
			healthStatus = ps.health.GetHealth(c.ID).Status
		}

		scored[i] = ScoredCandidate{
			Deployment:   c,
			Score:        ps.computeScore(c),
			HealthStatus: healthStatus,
		}
	}

	// Stable sort preserves input order for equal scores (deterministic)
	sort.SliceStable(scored, func(i, j int) bool {
		return scored[i].Score > scored[j].Score
	})

	return scored
}

func (ps *PriorityScorer) computeScore(c core.Deployment) float64 {
	healthScore := ps.healthScore(c)
	costScore := ps.costScore(c)

	switch ps.preference {
	case PreferCheapestFirst:
		return costScore*1000 + healthScore
	case PreferBalanced:
		return healthScore*50 + costScore*50
	default: // PreferHealthFirst
		return healthScore*1000 + costScore
	}
}

func (ps *PriorityScorer) healthScore(c core.Deployment) float64 {
	if ps.health == nil {
		return 100 // no health provider = all equal
	}
	h := ps.health.GetHealth(c.ID)
	switch h.Status {
	case StatusHealthy:
		return 100
	case StatusDegraded:
		return 50
	default:
		return 0
	}
}

func (ps *PriorityScorer) costScore(c core.Deployment) float64 {
	totalCost := c.CostPerInputToken + c.CostPerOutputToken
	if totalCost == 0 {
		return 0 // unpriced deployments sort after priced ones
	}
	// Invert cost: cheaper = higher score. Cap at 100.
	// Use 1/cost scaled to a reasonable range.
	score := 1.0 / totalCost
	if score > 100 {
		score = 100
	}
	return score
}
