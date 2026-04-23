package auth

import "context"

// ActorInfo extracts actor type and ID from principal context for audit logging.
// Returns actor type and actor ID suitable for audit.LogEvent calls.
// Avoids import cycle by not depending on audit package.
func ActorInfo(ctx context.Context) (actorType string, actorID string) {
	principal := PrincipalFromContext(ctx)
	if principal == nil {
		return "unknown", ""
	}

	return string(principal.PrincipalType), principal.PrincipalID
}
