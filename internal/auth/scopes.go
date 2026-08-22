package auth

import (
	"context"
	"net/http"

	"github.com/redhat/chatplatform/pkg/api"
)

type scopeContextKey string

const patScopesKey scopeContextKey = "pat_scopes"

// WithScopes stores PAT scopes in the context
func WithScopes(ctx context.Context, scopes []string) context.Context {
	return context.WithValue(ctx, patScopesKey, scopes)
}

// ScopesFromContext retrieves PAT scopes from the context (nil if not a PAT auth)
func ScopesFromContext(ctx context.Context) []string {
	scopes, _ := ctx.Value(patScopesKey).([]string)
	return scopes
}

// RequireScope checks if the request has the required PAT scope.
//
// Scopes constrain Personal Access Tokens only; session/OIDC principals are
// governed by ReBAC and are not scope-limited. The decision is keyed on the
// principal's AuthMethod, NOT on whether scopes are present: a PAT created with
// no scopes has an empty/nil scope set and must therefore be denied (least
// privilege), rather than being mistaken for a session and granted full access.
func RequireScope(scope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal := PrincipalFromContext(r.Context())

			// Only PATs are scope-gated. Anything else (session, OIDC bearer,
			// client credentials, gateway key, or unauthenticated paths that
			// reach here) is not restricted by this middleware.
			if principal == nil || principal.AuthMethod != AuthMethodPAT {
				next.ServeHTTP(w, r)
				return
			}

			// PAT auth — the requested scope must be explicitly granted.
			for _, s := range principal.Scopes {
				if s == scope {
					next.ServeHTTP(w, r)
					return
				}
			}

			api.WriteError(w, http.StatusForbidden, "SCOPE_INSUFFICIENT", "PAT does not have required scope: "+scope)
		})
	}
}
