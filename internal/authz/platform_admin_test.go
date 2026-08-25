package authz

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeChecker is a minimal rebac.Checker for authz unit tests.
type fakeChecker struct {
	allow  bool
	err    error
	gotReq rebac.CheckRequest
	called bool
}

func (f *fakeChecker) Check(_ context.Context, req rebac.CheckRequest) (bool, error) {
	f.called = true
	f.gotReq = req
	return f.allow, f.err
}
func (f *fakeChecker) CheckBulk(context.Context, []rebac.CheckRequest) ([]bool, error) {
	return nil, nil
}
func (f *fakeChecker) LookupResources(context.Context, rebac.LookupRequest) (*rebac.LookupResult, error) {
	return nil, nil
}
func (f *fakeChecker) LookupSubjects(context.Context, rebac.LookupRequest) ([]string, error) {
	return nil, nil
}
func (f *fakeChecker) WriteRelationships(context.Context, []rebac.RelationshipUpdate) error {
	return nil
}
func (f *fakeChecker) ReadRelationships(context.Context, rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

func adminCtx(t *testing.T) context.Context {
	t.Helper()
	id := uuid.New()
	return auth.WithPrincipal(context.Background(), &auth.PrincipalContext{
		PrincipalType: auth.PrincipalUser,
		UserID:        &id,
		PrincipalID:   id.String(),
	})
}

func TestRequirePlatformAdmin(t *testing.T) {
	t.Run("allows when checker returns true", func(t *testing.T) {
		fc := &fakeChecker{allow: true}
		err := RequirePlatformAdmin(adminCtx(t), fc)
		require.NoError(t, err)
		assert.Equal(t, PlatformResourceType, fc.gotReq.ResourceType)
		assert.Equal(t, PlatformSystemID, fc.gotReq.ResourceID)
		assert.Equal(t, PermAdminister, fc.gotReq.Permission)
	})

	t.Run("denies when checker returns false", func(t *testing.T) {
		err := RequirePlatformAdmin(adminCtx(t), &fakeChecker{allow: false})
		require.Error(t, err)
	})

	t.Run("fails closed on checker error", func(t *testing.T) {
		err := RequirePlatformAdmin(adminCtx(t), &fakeChecker{err: errors.New("spicedb down")})
		require.Error(t, err)
	})

	t.Run("fails closed on nil checker", func(t *testing.T) {
		require.Error(t, RequirePlatformAdmin(adminCtx(t), nil))
	})

	t.Run("fails closed with no principal", func(t *testing.T) {
		require.Error(t, RequirePlatformAdmin(context.Background(), &fakeChecker{allow: true}))
	})
}
