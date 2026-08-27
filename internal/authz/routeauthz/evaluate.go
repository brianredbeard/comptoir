package routeauthz

import (
	"context"

	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz"
	"github.com/redhat/chatplatform/internal/rebac"
)

// Evaluate applies a Policy to an authenticated principal and returns nil to
// allow or a *Denial. urlParam resolves a matched chi URL param (for Permission).
// checker may be nil for policies that don't consult ReBAC.
func Evaluate(ctx context.Context, p Policy, principal *auth.PrincipalContext, urlParam func(string) string, checker rebac.Checker) *Denial {
	// 1. Gateway keys are confined to routes that opt in (replaces RejectGatewayKey).
	if principal != nil && principal.AuthMethod == auth.AuthMethodGatewayKey && !p.AllowGatewayKey {
		return &Denial{Status: 403, Code: "GATEWAY_KEY_NOT_ALLOWED", Msg: "gateway keys may only be used on the /openai/v1 endpoints"}
	}

	// 2. Scope constraint applies only to scope-limited credentials (PAT, gk).
	if principal != nil && isScopeLimited(principal.AuthMethod) {
		for _, want := range p.Scopes {
			if !hasScope(principal.Scopes, want) {
				return &Denial{Status: 403, Code: "SCOPE_INSUFFICIENT", Msg: "credential does not have required scope: " + want}
			}
		}
	}

	// 3. Authorization axis.
	switch p.Authz {
	case Public:
		return nil
	case Authenticated, HandlerEnforced:
		if principal == nil {
			return unauthenticated()
		}
		return nil
	case PlatformAdmin:
		if principal == nil {
			return unauthenticated()
		}
		if err := authz.RequirePlatformAdmin(ctx, checker); err != nil {
			return &Denial{Status: 403, Code: "FORBIDDEN", Msg: "platform admin required"}
		}
		return nil
	case Permission:
		if principal == nil {
			return unauthenticated()
		}
		err := authz.RequirePermission(ctx, checker, authz.Target{
			ResourceType: p.ResourceType,
			ResourceID:   urlParam(p.IDParam),
			Permission:   p.Perm,
		})
		if err != nil {
			// 404-on-deny: do not disclose resource existence to unauthorized callers.
			return &Denial{Status: 404, Code: "NOT_FOUND", Msg: "not found"}
		}
		return nil
	default:
		// Unknown axis fails closed.
		return &Denial{Status: 403, Code: "FORBIDDEN", Msg: "authorization policy error"}
	}
}

func unauthenticated() *Denial {
	return &Denial{Status: 401, Code: "UNAUTHORIZED", Msg: "not authenticated"}
}

func isScopeLimited(m auth.AuthMethod) bool {
	return m == auth.AuthMethodPAT || m == auth.AuthMethodGatewayKey
}

func hasScope(scopes []string, want string) bool {
	for _, s := range scopes {
		if s == want {
			return true
		}
	}
	return false
}
