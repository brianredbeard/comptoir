package authz

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockChecker implements rebac.Checker for testing
type mockChecker struct {
	checkResult bool
	checkErr    error
	checkCalled bool
}

func (m *mockChecker) Check(ctx context.Context, req rebac.CheckRequest) (bool, error) {
	m.checkCalled = true
	return m.checkResult, m.checkErr
}

func (m *mockChecker) LookupResources(ctx context.Context, req rebac.LookupRequest) (*rebac.LookupResult, error) {
	return nil, nil
}

func (m *mockChecker) LookupSubjects(ctx context.Context, req rebac.LookupRequest) ([]string, error) {
	return nil, nil
}

func (m *mockChecker) WriteRelationships(ctx context.Context, updates []rebac.RelationshipUpdate) error {
	return nil
}

func (m *mockChecker) ReadRelationships(ctx context.Context, req rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

func (m *mockChecker) CheckBulk(_ context.Context, _ []rebac.CheckRequest) ([]bool, error) {
	return nil, nil
}

func TestRequirePermission_UserPrincipal(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()

	principal := &auth.PrincipalContext{
		PrincipalType:   auth.PrincipalUser,
		PrincipalID:     "auth0|user123",
		AuthMethod:      auth.AuthMethodSession,
		UserID:          &userID,
		KeycloakSubject: "auth0|user123",
	}
	ctx = auth.WithPrincipal(ctx, principal)

	checker := &mockChecker{checkResult: true}
	target := Target{
		ResourceType: "workspace",
		ResourceID:   "ws-123",
		Permission:   "view",
	}

	err := RequirePermission(ctx, checker, target)

	require.NoError(t, err)
	assert.True(t, checker.checkCalled, "SpiceDB check should be called for user principal")
}

func TestRequirePermission_ServiceAccountPrincipal(t *testing.T) {
	ctx := context.Background()
	saID := uuid.New()

	principal := &auth.PrincipalContext{
		PrincipalType:    auth.PrincipalServiceAccount,
		PrincipalID:      "client-id-123",
		AuthMethod:       auth.AuthMethodClientCredential,
		ServiceAccountID: &saID,
		KeycloakClientID: stringPtr("client-id-123"),
	}
	ctx = auth.WithPrincipal(ctx, principal)

	checker := &mockChecker{checkResult: true}
	target := Target{
		ResourceType: "workspace",
		ResourceID:   "ws-456",
		Permission:   "use_tools",
	}

	err := RequirePermission(ctx, checker, target)

	require.NoError(t, err)
	assert.True(t, checker.checkCalled, "SpiceDB check should be called for service account principal")
}

func TestRequirePermission_PATScopeDeniesBeforeChecker(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()

	// PAT with limited scopes
	principal := &auth.PrincipalContext{
		PrincipalType:   auth.PrincipalUser,
		PrincipalID:     "auth0|user123",
		AuthMethod:      auth.AuthMethodPAT,
		UserID:          &userID,
		Scopes:          []string{"chat:read"}, // Missing "workspace:write"
		KeycloakSubject: "auth0|user123",
	}
	ctx = auth.WithPrincipal(ctx, principal)

	checker := &mockChecker{checkResult: true}
	target := Target{
		ResourceType:  "workspace",
		ResourceID:    "ws-123",
		Permission:    "edit",
		RequiredScope: "workspace:write",
	}

	err := RequirePermission(ctx, checker, target)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "insufficient scope")
	assert.False(t, checker.checkCalled, "SpiceDB check should NOT be called when PAT scope is missing")
}

func TestRequirePermission_PATScopeAllowsChecker(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()

	// PAT with required scope
	principal := &auth.PrincipalContext{
		PrincipalType:   auth.PrincipalUser,
		PrincipalID:     "auth0|user123",
		AuthMethod:      auth.AuthMethodPAT,
		UserID:          &userID,
		Scopes:          []string{"workspace:write"},
		KeycloakSubject: "auth0|user123",
	}
	ctx = auth.WithPrincipal(ctx, principal)

	checker := &mockChecker{checkResult: true}
	target := Target{
		ResourceType:  "workspace",
		ResourceID:    "ws-123",
		Permission:    "edit",
		RequiredScope: "workspace:write",
	}

	err := RequirePermission(ctx, checker, target)

	require.NoError(t, err)
	assert.True(t, checker.checkCalled, "SpiceDB check should be called after PAT scope passes")
}

func TestRequirePermission_ServiceAccountDeniedWithoutWorkspaceRelationship(t *testing.T) {
	ctx := context.Background()
	saID := uuid.New()

	principal := &auth.PrincipalContext{
		PrincipalType:    auth.PrincipalServiceAccount,
		PrincipalID:      "client-bot",
		AuthMethod:       auth.AuthMethodClientCredential,
		ServiceAccountID: &saID,
		KeycloakClientID: stringPtr("client-bot"),
	}
	ctx = auth.WithPrincipal(ctx, principal)

	// Checker denies (no SpiceDB relationship exists)
	checker := &mockChecker{checkResult: false}
	target := Target{
		ResourceType: "workspace",
		ResourceID:   "ws-789",
		Permission:   "view",
	}

	err := RequirePermission(ctx, checker, target)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "permission denied")
	assert.True(t, checker.checkCalled, "SpiceDB check should be called")
}

func TestRequirePermission_NilCheckerFailsClosed(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()

	principal := &auth.PrincipalContext{
		PrincipalType:   auth.PrincipalUser,
		PrincipalID:     "auth0|user123",
		AuthMethod:      auth.AuthMethodSession,
		UserID:          &userID,
		KeycloakSubject: "auth0|user123",
	}
	ctx = auth.WithPrincipal(ctx, principal)

	target := Target{
		ResourceType: "workspace",
		ResourceID:   "w1",
		Permission:   "view",
	}

	err := RequirePermission(ctx, nil, target)

	require.Error(t, err, "RequirePermission must not panic with nil checker")
	assert.Contains(t, err.Error(), "authorization unavailable")
}

func stringPtr(s string) *string {
	return &s
}
