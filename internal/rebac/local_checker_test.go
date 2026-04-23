package rebac

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocalChecker(t *testing.T) {
	ctx := context.Background()
	checker := NewLocalChecker("user-123")

	t.Run("implements Checker interface", func(t *testing.T) {
		var _ Checker = (*LocalChecker)(nil)
	})

	t.Run("Check always grants permission for authenticated user", func(t *testing.T) {
		allowed, err := checker.Check(ctx, CheckRequest{
			ResourceType: "conversation",
			ResourceID:   "conv-456",
			Permission:   "view",
			SubjectType:  "user",
			SubjectID:    "user-123",
		})

		require.NoError(t, err)
		assert.True(t, allowed, "authenticated user should have all permissions")
	})

	t.Run("Check denies unauthenticated request (empty subject)", func(t *testing.T) {
		allowed, err := checker.Check(ctx, CheckRequest{
			ResourceType: "conversation",
			ResourceID:   "conv-456",
			Permission:   "view",
			SubjectType:  "user",
			SubjectID:    "", // No authenticated user
		})

		require.NoError(t, err)
		assert.False(t, allowed, "unauthenticated request should be denied")
	})

	t.Run("LookupResources returns all requested resources for authenticated user", func(t *testing.T) {
		// In single-user LOCAL mode, there's no filtering - user owns everything
		// This is a simplified implementation; real lookup would query DB
		result, err := checker.LookupResources(ctx, LookupRequest{
			ResourceType: "workspace",
			Permission:   "view",
			SubjectType:  "user",
			SubjectID:    "user-123",
		})

		require.NoError(t, err)
		assert.NotNil(t, result)
	})

	t.Run("WriteRelationships is a no-op in single-user mode", func(t *testing.T) {
		err := checker.WriteRelationships(ctx, []RelationshipUpdate{
			{
				Operation:    RelationshipCreate,
				ResourceType: "workspace",
				ResourceID:   "ws-123",
				Relation:     "owner",
				SubjectType:  "user",
				SubjectID:    "user-123",
			},
		})

		require.NoError(t, err, "WriteRelationships should succeed as no-op")
	})

	t.Run("ReadRelationships returns empty list in single-user mode", func(t *testing.T) {
		rels, err := checker.ReadRelationships(ctx, ReadRelationshipsRequest{
			ResourceType: "workspace",
			ResourceID:   "ws-123",
		})

		require.NoError(t, err)
		assert.Empty(t, rels, "single-user mode has no relationships to read")
	})
}
