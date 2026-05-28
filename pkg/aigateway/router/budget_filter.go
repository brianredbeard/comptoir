package router

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// BudgetLookup queries provider and deployment budget state.
// Interface defined in pkg/aigateway/router/ (AGW-R12).
// Implemented by adapter in internal/platform/aigateway/budget_lookup_adapter.go.
type BudgetLookup interface {
	// GetDeploymentBudget looks up budget by deployment UUID.
	GetDeploymentBudget(ctx context.Context, deploymentID uuid.UUID) (*BudgetState, error)

	// GetProviderBudgetByID looks up budget by provider UUID.
	GetProviderBudgetByID(ctx context.Context, providerID uuid.UUID) (*BudgetState, error)
}

// BudgetState contains budget configuration and current spend for a scope.
type BudgetState struct {
	LimitUSD           float64 // budget limit in USD
	CurrentSpend       float64 // current period spend in USD
	Exceeded           bool    // true if CurrentSpend >= LimitUSD
	OverBudgetBehavior string  // "fail" or "fallback"
}

// BudgetCandidateFilter removes over-budget provider/deployment candidates from the routing set.
// Implements CandidateFilter and TracingFilter.
// Phase 8: Provider/deployment budget enforcement via router filter chain.
type BudgetCandidateFilter struct {
	lookup BudgetLookup
}

// NewBudgetCandidateFilter creates a budget filter with the given lookup.
func NewBudgetCandidateFilter(lookup BudgetLookup) *BudgetCandidateFilter {
	return &BudgetCandidateFilter{lookup: lookup}
}

// Filter implements CandidateFilter by removing over-budget deployments.
func (f *BudgetCandidateFilter) Filter(ctx context.Context, candidates []core.Deployment) ([]core.Deployment, error) {
	survivors, _, err := f.FilterWithTrace(ctx, candidates)
	return survivors, err
}

// FilterWithTrace implements TracingFilter by filtering candidates and returning removal trace.
func (f *BudgetCandidateFilter) FilterWithTrace(ctx context.Context, candidates []core.Deployment) ([]core.Deployment, []core.FilteredCandidate, error) {
	var survivors []core.Deployment
	var filtered []core.FilteredCandidate

	for _, candidate := range candidates {
		// Check deployment-specific budget first
		deploymentBudget, err := f.lookup.GetDeploymentBudget(ctx, candidate.ID)
		if err != nil {
			// Fail-closed: budget lookup errors should block deployment (don't bypass governance on DB errors)
			return nil, nil, fmt.Errorf("deployment budget lookup failed for %s: %w", candidate.ID, err)
		}

		if deploymentBudget != nil && deploymentBudget.Exceeded {
			if deploymentBudget.OverBudgetBehavior == "fail" {
				// Fail behavior: return error immediately (pre-scoring, pre-selection)
				// This short-circuits the entire FilterChain and causes Router.Route() to error
				return nil, nil, fmt.Errorf("deployment %s over budget: %w", candidate.ID, core.ErrBudgetExceeded)
			}
			// Fallback behavior: filter out this candidate
			filtered = append(filtered, core.FilteredCandidate{
				DeploymentID: candidate.ID.String(),
				ProviderName: candidate.ProviderName,
				ModelID:      candidate.ModelID,
				FilterName:   "budget",
				Reason:       "budget_exceeded",
			})
			continue
		}

		// Check provider budget (if no deployment-specific budget or deployment budget not exceeded)
		providerBudget, err := f.lookup.GetProviderBudgetByID(ctx, candidate.ProviderID)
		if err != nil {
			// Fail-closed: provider budget lookup errors block deployment
			return nil, nil, fmt.Errorf("provider budget lookup failed for %s: %w", candidate.ProviderName, err)
		}

		if providerBudget != nil && providerBudget.Exceeded {
			if providerBudget.OverBudgetBehavior == "fail" {
				// Fail behavior: error out
				return nil, nil, fmt.Errorf("provider %s over budget: %w", candidate.ProviderName, core.ErrBudgetExceeded)
			}
			// Fallback behavior: filter out
			filtered = append(filtered, core.FilteredCandidate{
				DeploymentID: candidate.ID.String(),
				ProviderName: candidate.ProviderName,
				ModelID:      candidate.ModelID,
				FilterName:   "budget",
				Reason:       "budget_exceeded",
			})
			continue
		}

		// No budget or under budget — pass through
		survivors = append(survivors, candidate)
	}

	return survivors, filtered, nil
}
