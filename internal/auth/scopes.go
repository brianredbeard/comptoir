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
// If auth is via session/OIDC (no scopes), access is always granted.
// If auth is via PAT, the required scope must be present.
func RequireScope(scope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			scopes := ScopesFromContext(r.Context())
			if scopes == nil {
				// Not a PAT auth — full access
				next.ServeHTTP(w, r)
				return
			}

			// PAT auth — check scope
			for _, s := range scopes {
				if s == scope {
					next.ServeHTTP(w, r)
					return
				}
			}

			api.WriteError(w, http.StatusForbidden, "SCOPE_INSUFFICIENT", "PAT does not have required scope: "+scope)
		})
	}
}
