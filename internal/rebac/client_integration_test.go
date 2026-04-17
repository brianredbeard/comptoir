//go:build integration

package rebac

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func getTestClient(t *testing.T) *Client {
	endpoint := os.Getenv("CHATPLATFORM_SPICEDB_ENDPOINT")
	if endpoint == "" {
		endpoint = "berstuk:50051"
	}
	token := os.Getenv("CHATPLATFORM_SPICEDB_TOKEN")
	if token == "" {
		token = "chatplatform-dev-token"
	}

	client, err := NewClient(endpoint, token, true)
	require.NoError(t, err, "failed to create SpiceDB client")
	return client
}

func TestIntegration_WriteCheckDelete(t *testing.T) {
	client := getTestClient(t)
	ctx := context.Background()

	userID := "integration-test-user"
	convID := "integration-test-conv"

	// Write owner relationship
	err := client.WriteRelationships(ctx, []RelationshipUpdate{
		{
			Operation:    RelationshipCreate,
			ResourceType: "conversation",
			ResourceID:   convID,
			Relation:     "owner",
			SubjectType:  "user",
			SubjectID:    userID,
		},
	})
	require.NoError(t, err, "write relationship failed")

	// Check permission — owner should have view
	allowed, err := client.Check(ctx, CheckRequest{
		ResourceType: "conversation",
		ResourceID:   convID,
		Permission:   "view",
		SubjectType:  "user",
		SubjectID:    userID,
	})
	require.NoError(t, err)
	assert.True(t, allowed, "owner should have view permission")

	// Check manage permission — owner should have manage
	allowed, err = client.Check(ctx, CheckRequest{
		ResourceType: "conversation",
		ResourceID:   convID,
		Permission:   "manage",
		SubjectType:  "user",
		SubjectID:    userID,
	})
	require.NoError(t, err)
	assert.True(t, allowed, "owner should have manage permission")

	// Other user should NOT have permission
	allowed, err = client.Check(ctx, CheckRequest{
		ResourceType: "conversation",
		ResourceID:   convID,
		Permission:   "view",
		SubjectType:  "user",
		SubjectID:    "other-user",
	})
	require.NoError(t, err)
	assert.False(t, allowed, "other user should NOT have view permission")

	// LookupResources — should find the conversation
	result, err := client.LookupResources(ctx, LookupRequest{
		ResourceType: "conversation",
		Permission:   "view",
		SubjectType:  "user",
		SubjectID:    userID,
		Limit:        10,
	})
	require.NoError(t, err)
	assert.Contains(t, result.ResourceIDs, convID)

	// Cleanup — delete the relationship
	err = client.WriteRelationships(ctx, []RelationshipUpdate{
		{
			Operation:    RelationshipDelete,
			ResourceType: "conversation",
			ResourceID:   convID,
			Relation:     "owner",
			SubjectType:  "user",
			SubjectID:    userID,
		},
	})
	require.NoError(t, err, "delete relationship failed")

	// Verify deletion — should no longer have permission
	allowed, err = client.Check(ctx, CheckRequest{
		ResourceType: "conversation",
		ResourceID:   convID,
		Permission:   "view",
		SubjectType:  "user",
		SubjectID:    userID,
	})
	require.NoError(t, err)
	assert.False(t, allowed, "should NOT have permission after deletion")
}
