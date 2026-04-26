//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/authz"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAuthzLayer_ServiceAccountPrincipal tests that service-account principals
// pass through RequirePermission correctly against real SpiceDB.
func TestAuthzLayer_ServiceAccountPrincipal(t *testing.T) {
	requireSpiceDB(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err, "failed to create SpiceDB client")

	workspaceID := "test-workspace-" + uuid.New().String()
	saID := uuid.New()
	saSubject := saID.String()

	// Write workspace:integration_admin relation for service account
	err = client.WriteRelationships(ctx, []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "workspace",
			ResourceID:   workspaceID,
			Relation:     "integration_admin",
			SubjectType:  "service_account",
			SubjectID:    saSubject,
		},
	})
	require.NoError(t, err, "failed to write test relationship")

	// Construct service-account principal context
	principal := &auth.PrincipalContext{
		PrincipalType:     auth.PrincipalServiceAccount,
		PrincipalID:       "sa|" + saSubject,
		AuthMethod:        auth.AuthMethodClientCredential,
		ServiceAccountID:  &saID,
		KeycloakSubject:   "sa|keycloak-subject",
	}
	ctxWithPrincipal := auth.WithPrincipal(ctx, principal)

	t.Run("service account with integration_admin passes manage_integrations check", func(t *testing.T) {
		err := authz.RequirePermission(ctxWithPrincipal, client, authz.Target{
			ResourceType: "workspace",
			ResourceID:   workspaceID,
			Permission:   "manage_integrations",
		})
		assert.NoError(t, err, "service account with integration_admin relation should have manage_integrations permission")
	})

	t.Run("different service account without relationship fails", func(t *testing.T) {
		otherSA := uuid.New()
		otherPrincipal := &auth.PrincipalContext{
			PrincipalType:     auth.PrincipalServiceAccount,
			PrincipalID:       "sa|other",
			AuthMethod:        auth.AuthMethodClientCredential,
			ServiceAccountID:  &otherSA,
		}
		otherCtx := auth.WithPrincipal(ctx, otherPrincipal)

		err := authz.RequirePermission(otherCtx, client, authz.Target{
			ResourceType: "workspace",
			ResourceID:   workspaceID,
			Permission:   "manage_integrations",
		})
		assert.Error(t, err, "service account without relationship should NOT have manage_integrations permission")
	})

	// Cleanup
	err = client.WriteRelationships(ctx, []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipDelete,
			ResourceType: "workspace",
			ResourceID:   workspaceID,
			Relation:     "integration_admin",
			SubjectType:  "service_account",
			SubjectID:    saSubject,
		},
	})
	require.NoError(t, err, "cleanup failed")
}

// TestAuthzLayer_UserPrincipal tests that user principals pass through RequirePermission
// correctly against real SpiceDB.
func TestAuthzLayer_UserPrincipal(t *testing.T) {
	requireSpiceDB(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err, "failed to create SpiceDB client")

	workspaceID := "test-workspace-" + uuid.New().String()
	userID := uuid.New()

	// Write workspace:admin relation for user
	err = client.WriteRelationships(ctx, []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "workspace",
			ResourceID:   workspaceID,
			Relation:     "admin",
			SubjectType:  "user",
			SubjectID:    userID.String(),
		},
	})
	require.NoError(t, err, "failed to write test relationship")

	// Construct user principal context
	principal := &auth.PrincipalContext{
		PrincipalType:   auth.PrincipalUser,
		PrincipalID:     "auth0|user123",
		AuthMethod:      auth.AuthMethodSession,
		UserID:          &userID,
		KeycloakSubject: "auth0|user123",
	}
	ctxWithPrincipal := auth.WithPrincipal(ctx, principal)

	t.Run("user with admin relation passes manage check", func(t *testing.T) {
		err := authz.RequirePermission(ctxWithPrincipal, client, authz.Target{
			ResourceType: "workspace",
			ResourceID:   workspaceID,
			Permission:   "manage",
		})
		assert.NoError(t, err, "user with admin relation should have manage permission")
	})

	// Cleanup
	err = client.WriteRelationships(ctx, []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipDelete,
			ResourceType: "workspace",
			ResourceID:   workspaceID,
			Relation:     "admin",
			SubjectType:  "user",
			SubjectID:    userID.String(),
		},
	})
	require.NoError(t, err, "cleanup failed")
}
