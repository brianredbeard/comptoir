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

// RequireScope checks if the request carries the required scope.
//
// Scopes constrain credential types that are explicitly scope-limited — Personal
// Access Tokens and gateway keys. Session/OIDC principals are governed by ReBAC
// and are not scope-limited. The decision is keyed on the principal's AuthMethod,
// NOT on whether scopes are present: a scope-limited credential created with no
// scopes has an empty/nil scope set and must therefore be denied (least
// privilege), rather than being mistaken for a session and granted full access.
func RequireScope(scope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal := PrincipalFromContext(r.Context())

			// Only scope-limited credentials (PAT, gateway key) are gated here.
			// Anything else (session, OIDC bearer, client credentials, or
			// unauthenticated paths that reach here) is not restricted.
			if principal == nil || !isScopeLimited(principal.AuthMethod) {
				next.ServeHTTP(w, r)
				return
			}

			// Scope-limited auth — the requested scope must be explicitly granted.
			for _, s := range principal.Scopes {
				if s == scope {
					next.ServeHTTP(w, r)
					return
				}
			}

			api.WriteError(w, http.StatusForbidden, "SCOPE_INSUFFICIENT", "credential does not have required scope: "+scope)
		})
	}
}

// isScopeLimited reports whether a credential type is constrained by explicit
// scopes (as opposed to session/OIDC principals governed by ReBAC).
func isScopeLimited(m AuthMethod) bool {
	return m == AuthMethodPAT || m == AuthMethodGatewayKey
}

// RejectGatewayKey denies requests authenticated with a gateway key. Gateway
// keys are confined to the AI-gateway (/openai/v1) surface; apply this to the
// regular app route groups so a gk_ credential cannot act as its owner on
// non-gateway routes (conversations, admin, PAT management, etc.). A nil or
// non-gateway-key principal passes through — authentication is enforced by the
// auth middleware, not here.
func RejectGatewayKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := PrincipalFromContext(r.Context()); p != nil && p.AuthMethod == AuthMethodGatewayKey {
			api.WriteError(w, http.StatusForbidden, "GATEWAY_KEY_NOT_ALLOWED", "gateway keys may only be used on the /openai/v1 endpoints")
			return
		}
		next.ServeHTTP(w, r)
	})
}
