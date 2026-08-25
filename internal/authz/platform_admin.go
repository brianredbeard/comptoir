package authz

import (
	"context"
	"fmt"

	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
)

// Platform object coordinates for the singleton platform-admin resource (TM-004).
const (
	PlatformResourceType = "platform"
	PlatformSystemID     = "system"
	PermAdminister       = "administer"
)

// RequirePlatformAdmin returns nil iff the principal in context holds
// platform:system#administer. It is the single shared primitive for platform-admin
// authorization (used by the route dispatcher in Phase 2 and by non-HTTP callers).
// Fail-closed: nil principal, nil checker, check error, or a denied check all deny.
func RequirePlatformAdmin(ctx context.Context, checker rebac.Checker) error {
	principal := auth.PrincipalFromContext(ctx)
	if principal == nil {
		return fmt.Errorf("no principal in context")
	}
	if checker == nil {
		return fmt.Errorf("authorization unavailable")
	}
	subjectType, subjectID := MapPrincipalToSubject(principal)
	allowed, err := checker.Check(ctx, rebac.CheckRequest{
		ResourceType: PlatformResourceType,
		ResourceID:   PlatformSystemID,
		Permission:   PermAdminister,
		SubjectType:  subjectType,
		SubjectID:    subjectID,
	})
	if err != nil {
		return fmt.Errorf("platform admin check failed: %w", err)
	}
	if !allowed {
		return fmt.Errorf("platform admin required")
	}
	return nil
}
