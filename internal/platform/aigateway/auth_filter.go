package aigateway

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// ReBACSAuthFilter implements router.AuthorizationFilter using SpiceDB model_deployment#use checks.
type ReBACSAuthFilter struct {
	checker    rebac.Checker
	strictMode bool
}

// NewReBACSAuthFilter creates an authorization filter.
// When strictMode is false (default), SpiceDB errors cause candidates to be included (fail-open).
// When strictMode is true, SpiceDB errors cause candidates to be excluded.
func NewReBACSAuthFilter(checker rebac.Checker, strictMode bool) *ReBACSAuthFilter {
	return &ReBACSAuthFilter{checker: checker, strictMode: strictMode}
}

// FilterAuthorized checks model_deployment#use for each candidate and returns only authorized ones.
func (f *ReBACSAuthFilter) FilterAuthorized(ctx context.Context, principal core.Principal, deployments []core.Deployment) ([]core.Deployment, error) {
	subjectType, subjectID := mapSubject(principal)

	var authorized []core.Deployment
	for _, d := range deployments {
		allowed, err := f.checker.Check(ctx, rebac.CheckRequest{
			ResourceType: "model_deployment",
			ResourceID:   d.ID.String(),
			Permission:   "use",
			SubjectType:  subjectType,
			SubjectID:    subjectID,
		})
		if err != nil {
			if f.strictMode {
				return nil, fmt.Errorf("model_deployment %s auth check: %w", d.ID, err)
			}
			slog.Warn("model_deployment auth check failed, including candidate (fail-open)",
				"deployment_id", d.ID, "subject_type", subjectType, "subject_id", subjectID, "error", err)
			authorized = append(authorized, d)
			continue
		}
		if allowed {
			authorized = append(authorized, d)
		}
	}
	return authorized, nil
}
