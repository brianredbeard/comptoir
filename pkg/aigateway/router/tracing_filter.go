package router

import (
	"context"

	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// TracingFilter is an optional extension of CandidateFilter that returns filter trace.
// Filters that implement this interface can surface specific reasons for candidate removal.
// Filters that don't implement it still work — applyFilters will diff input/output and
// generate generic "removed by {filter type}" entries.
type TracingFilter interface {
	// FilterWithTrace filters candidates and returns both survivors and a trace of what was removed.
	FilterWithTrace(ctx context.Context, candidates []core.Deployment) (
		passed []core.Deployment,
		filtered []core.FilteredCandidate,
		err error,
	)
}
