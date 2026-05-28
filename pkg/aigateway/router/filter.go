package router

import (
	"context"

	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// CandidateFilter removes deployments from a candidate set based on filter-specific criteria.
type CandidateFilter interface {
	Filter(ctx context.Context, candidates []core.Deployment) ([]core.Deployment, error)
}

// FilterChain runs filters sequentially, short-circuiting on empty result or error.
type FilterChain struct {
	filters []CandidateFilter
}

// NewFilterChain creates a FilterChain with the given filters.
func NewFilterChain(filters ...CandidateFilter) *FilterChain {
	return &FilterChain{filters: filters}
}

// Filter applies each filter in order. Stops early if the candidate set becomes empty.
func (fc *FilterChain) Filter(ctx context.Context, candidates []core.Deployment) ([]core.Deployment, error) {
	for _, f := range fc.filters {
		var err error
		candidates, err = f.Filter(ctx, candidates)
		if err != nil {
			return nil, err
		}
		if len(candidates) == 0 {
			return nil, nil
		}
	}
	return candidates, nil
}

// AuthorizationCandidateFilter adapts AuthorizationFilter to CandidateFilter.
// Constructed per-request with Principal bound at creation time.
type AuthorizationCandidateFilter struct {
	authz     AuthorizationFilter
	principal core.Principal
}

// NewAuthorizationCandidateFilter creates a CandidateFilter that delegates to an AuthorizationFilter
// with the given principal. Create this per-request in Router.Route().
func NewAuthorizationCandidateFilter(authz AuthorizationFilter, principal core.Principal) *AuthorizationCandidateFilter {
	return &AuthorizationCandidateFilter{authz: authz, principal: principal}
}

// Filter delegates to the wrapped AuthorizationFilter.FilterAuthorized.
func (a *AuthorizationCandidateFilter) Filter(ctx context.Context, candidates []core.Deployment) ([]core.Deployment, error) {
	passed, _, err := a.FilterWithTrace(ctx, candidates)
	return passed, err
}

// FilterWithTrace implements TracingFilter by delegating to FilterAuthorized and diffing to identify removed candidates.
func (a *AuthorizationCandidateFilter) FilterWithTrace(ctx context.Context, candidates []core.Deployment) ([]core.Deployment, []core.FilteredCandidate, error) {
	passed, err := a.authz.FilterAuthorized(ctx, a.principal, candidates)
	if err != nil {
		return nil, nil, err
	}

	// Build map of survivors for fast lookup
	survivorIDs := make(map[string]bool, len(passed))
	for _, p := range passed {
		survivorIDs[p.ID.String()] = true
	}

	// Diff to find what was removed
	var filtered []core.FilteredCandidate
	for _, c := range candidates {
		if !survivorIDs[c.ID.String()] {
			filtered = append(filtered, core.FilteredCandidate{
				DeploymentID: c.ID.String(),
				ProviderName: c.ProviderName,
				ModelID:      c.ModelID,
				FilterName:   "authorization",
				Reason:       "unauthorized",
			})
		}
	}

	return passed, filtered, nil
}
