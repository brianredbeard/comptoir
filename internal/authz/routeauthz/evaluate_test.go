package routeauthz

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/stretchr/testify/assert"
)

// stubChecker returns a fixed Check result; other methods are no-ops.
type stubChecker struct {
	allow bool
	err   error
}

func (s stubChecker) Check(context.Context, rebac.CheckRequest) (bool, error) {
	return s.allow, s.err
}
func (stubChecker) CheckBulk(context.Context, []rebac.CheckRequest) ([]bool, error) { return nil, nil }
func (stubChecker) LookupResources(context.Context, rebac.LookupRequest) (*rebac.LookupResult, error) {
	return nil, nil
}
func (stubChecker) LookupSubjects(context.Context, rebac.LookupRequest) ([]string, error) {
	return nil, nil
}
func (stubChecker) WriteRelationships(context.Context, []rebac.RelationshipUpdate) error { return nil }
func (stubChecker) ReadRelationships(context.Context, rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

func userPrincipal() *auth.PrincipalContext {
	id := uuid.New()
	return &auth.PrincipalContext{PrincipalType: auth.PrincipalUser, UserID: &id, PrincipalID: id.String()}
}

func patPrincipal(scopes ...string) *auth.PrincipalContext {
	p := userPrincipal()
	p.AuthMethod = auth.AuthMethodPAT
	p.Scopes = scopes
	return p
}

func gkPrincipal() *auth.PrincipalContext {
	p := userPrincipal()
	p.AuthMethod = auth.AuthMethodGatewayKey
	return p
}

func noParam(string) string { return "" }

func TestEvaluate(t *testing.T) {
	ctxWith := func(p *auth.PrincipalContext) context.Context {
		return auth.WithPrincipal(context.Background(), p)
	}

	t.Run("public allows anyone", func(t *testing.T) {
		assert.Nil(t, Evaluate(context.Background(), Policy{Authz: Public}, nil, noParam, nil))
	})

	t.Run("authenticated requires a principal", func(t *testing.T) {
		d := Evaluate(context.Background(), Policy{Authz: Authenticated}, nil, noParam, nil)
		assert.Equal(t, 401, d.Status)
		assert.Nil(t, Evaluate(context.Background(), Policy{Authz: Authenticated}, userPrincipal(), noParam, nil))
	})

	t.Run("platform admin allow/deny", func(t *testing.T) {
		p := userPrincipal()
		assert.Nil(t, Evaluate(ctxWith(p), Policy{Authz: PlatformAdmin}, p, noParam, stubChecker{allow: true}))
		d := Evaluate(ctxWith(p), Policy{Authz: PlatformAdmin}, p, noParam, stubChecker{allow: false})
		assert.Equal(t, 403, d.Status)
	})

	t.Run("platform admin fails closed on checker error", func(t *testing.T) {
		p := userPrincipal()
		d := Evaluate(ctxWith(p), Policy{Authz: PlatformAdmin}, p, noParam, stubChecker{err: errors.New("down")})
		assert.Equal(t, 403, d.Status)
	})

	t.Run("permission uses url param and 404s on deny", func(t *testing.T) {
		p := userPrincipal()
		pol := Policy{Authz: Permission, ResourceType: "workspace", Perm: "manage", IDParam: "id"}
		param := func(k string) string {
			if k == "id" {
				return "ws-1"
			}
			return ""
		}
		assert.Nil(t, Evaluate(ctxWith(p), pol, p, param, stubChecker{allow: true}))
		d := Evaluate(ctxWith(p), pol, p, param, stubChecker{allow: false})
		assert.Equal(t, 404, d.Status)
	})

	t.Run("gateway key rejected unless allowed", func(t *testing.T) {
		gk := gkPrincipal()
		d := Evaluate(ctxWith(gk), Policy{Authz: Authenticated}, gk, noParam, nil)
		assert.Equal(t, 403, d.Status)
		assert.Equal(t, "GATEWAY_KEY_NOT_ALLOWED", d.Code)
		assert.Nil(t, Evaluate(ctxWith(gk), Policy{Authz: Authenticated, AllowGatewayKey: true}, gk, noParam, nil))
	})

	t.Run("scopes enforced only for scope-limited creds", func(t *testing.T) {
		pol := Policy{Authz: Authenticated, Scopes: []string{"chat:write"}}
		// PAT missing the scope → denied
		d := Evaluate(ctxWith(patPrincipal()), pol, patPrincipal(), noParam, nil)
		assert.Equal(t, 403, d.Status)
		assert.Equal(t, "SCOPE_INSUFFICIENT", d.Code)
		// PAT with the scope → allowed
		ok := patPrincipal("chat:write")
		assert.Nil(t, Evaluate(ctxWith(ok), pol, ok, noParam, nil))
		// session user (not scope-limited) → scope not required
		u := userPrincipal()
		assert.Nil(t, Evaluate(ctxWith(u), pol, u, noParam, nil))
	})

	t.Run("handler-enforced requires a principal then passes", func(t *testing.T) {
		assert.Equal(t, 401, Evaluate(context.Background(), Policy{Authz: HandlerEnforced}, nil, noParam, nil).Status)
		assert.Nil(t, Evaluate(context.Background(), Policy{Authz: HandlerEnforced}, userPrincipal(), noParam, nil))
	})
}
