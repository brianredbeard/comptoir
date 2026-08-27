package authz

import (
	"context"
	"fmt"

	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
)

// Target specifies a permission check target
type Target struct {
	ResourceType  string
	ResourceID    string
	Permission    string
	RequiredScope string // Optional: PAT scope required for this operation
}

// RequirePermission checks if the principal in context has permission on the target resource.
// Returns nil if authorized, error otherwise.
//
// Authorization flow:
// 1. Extract principal from context
// 2. If PAT auth + RequiredScope set: enforce scope first
// 3. Map principal to SpiceDB subject
// 4. Call SpiceDB checker
func RequirePermission(ctx context.Context, checker rebac.Checker, target Target) error {
	principal := auth.PrincipalFromContext(ctx)
	if principal == nil {
		return fmt.Errorf("no principal in context")
	}
	if checker == nil {
		return fmt.Errorf("authorization unavailable")
	}

	// PAT scope limiting (if applicable)
	if target.RequiredScope != "" && principal.AuthMethod == auth.AuthMethodPAT {
		if !hasScope(principal.Scopes, target.RequiredScope) {
			return fmt.Errorf("insufficient scope: PAT missing required scope %s", target.RequiredScope)
		}
	}

	// Map principal to SpiceDB subject
	subjectType, subjectID := MapPrincipalToSubject(principal)

	// SpiceDB permission check
	req := rebac.CheckRequest{
		ResourceType: target.ResourceType,
		ResourceID:   target.ResourceID,
		Permission:   target.Permission,
		SubjectType:  subjectType,
		SubjectID:    subjectID,
	}

	allowed, err := checker.Check(ctx, req)
	if err != nil {
		return fmt.Errorf("permission check failed: %w", err)
	}

	if !allowed {
		return fmt.Errorf("permission denied: %s does not have %s:%s on %s:%s",
			principal.PrincipalID, target.Permission, target.ResourceID, target.ResourceType, target.ResourceID)
	}

	return nil
}

// MapPrincipalToSubject converts a PrincipalContext to SpiceDB subject type and ID
func MapPrincipalToSubject(principal *auth.PrincipalContext) (string, string) {
	switch principal.PrincipalType {
	case auth.PrincipalUser:
		if principal.UserID != nil {
			return "user", principal.UserID.String()
		}
		// Fallback to Keycloak subject if no local user ID
		return "user", principal.KeycloakSubject
	case auth.PrincipalServiceAccount:
		if principal.ServiceAccountID != nil {
			return "service_account", principal.ServiceAccountID.String()
		}
		// Fallback to client ID
		if principal.KeycloakClientID != nil {
			return "service_account", *principal.KeycloakClientID
		}
		return "service_account", principal.PrincipalID
	default:
		// Default to user type for unknown principals
		return "user", principal.PrincipalID
	}
}

// hasScope checks if a scope is present in the list
func hasScope(scopes []string, required string) bool {
	for _, s := range scopes {
		if s == required {
			return true
		}
	}
	return false
}
