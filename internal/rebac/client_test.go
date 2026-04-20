package rebac

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckerInterface(t *testing.T) {
	// Verify that Client implements Checker
	var _ Checker = (*Client)(nil)
}

func TestCheckRequest(t *testing.T) {
	req := CheckRequest{
		ResourceType: "conversation",
		ResourceID:   "conv-123",
		Permission:   "view",
		SubjectType:  "user",
		SubjectID:    "user-456",
	}

	assert.Equal(t, "conversation", req.ResourceType)
	assert.Equal(t, "view", req.Permission)
}

func TestRelationshipUpdate(t *testing.T) {
	update := RelationshipUpdate{
		Operation:    RelationshipCreate,
		ResourceType: "conversation",
		ResourceID:   "conv-123",
		Relation:     "owner",
		SubjectType:  "user",
		SubjectID:    "user-456",
	}

	assert.Equal(t, RelationshipCreate, update.Operation)
	assert.Equal(t, "owner", update.Relation)
}

func TestNewClient_InvalidEndpoint(t *testing.T) {
	// Client creation should succeed (lazy connect)
	client, err := NewClient("invalid:99999", "test-token", true)
	require.NoError(t, err)
	assert.NotNil(t, client)
	defer client.Close()

	// But actual operations should fail
	allowed, err := client.Check(context.Background(), CheckRequest{
		ResourceType: "conversation",
		ResourceID:   "test",
		Permission:   "view",
		SubjectType:  "user",
		SubjectID:    "test",
	})
	assert.Error(t, err)
	assert.False(t, allowed)
}

func TestReadRelationships_InterfaceImplementation(t *testing.T) {
	// Verify ReadRelationships is part of Checker interface
	var _ Checker = (*Client)(nil)
}

func TestReadRelationships_InvalidEndpoint(t *testing.T) {
	client, err := NewClient("invalid:99999", "test-token", true)
	require.NoError(t, err)
	defer client.Close()

	relationships, err := client.ReadRelationships(context.Background(), ReadRelationshipsRequest{
		ResourceType: "workspace",
		ResourceID:   "ws-123",
	})
	assert.Error(t, err)
	assert.Nil(t, relationships)
}
