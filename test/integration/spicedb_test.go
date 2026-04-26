//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	v1 "github.com/authzed/authzed-go/proto/authzed/api/v1"
	"github.com/authzed/authzed-go/v1"
	"github.com/authzed/grpcutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func newSpiceDBClient(t *testing.T) *authzed.Client {
	t.Helper()

	opts := []grpc.DialOption{}
	if cfg.SpiceDBInsecure {
		opts = append(opts,
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			grpcutil.WithInsecureBearerToken(cfg.SpiceDBToken),
		)
	}

	client, err := authzed.NewClient(cfg.SpiceDBEndpoint, opts...)
	require.NoError(t, err, "failed to connect to SpiceDB at %s", cfg.SpiceDBEndpoint)
	return client
}

func TestSpiceDBConnection(t *testing.T) {
	requireSpiceDB(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client := newSpiceDBClient(t)

	resp, err := client.ReadSchema(ctx, &v1.ReadSchemaRequest{})
	require.NoError(t, err, "failed to read SpiceDB schema")
	require.NotEmpty(t, resp.SchemaText, "schema should not be empty")
}

func TestSpiceDBSchemaDefinitions(t *testing.T) {
	requireSpiceDB(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client := newSpiceDBClient(t)

	resp, err := client.ReadSchema(ctx, &v1.ReadSchemaRequest{})
	require.NoError(t, err)

	schema := resp.SchemaText

	expectedDefinitions := []string{
		"definition user",
		"definition team",
		"definition workspace",
		"definition conversation",
		"definition mcp_server",
		"definition model",
		"definition prompt_template",
		"definition document",
	}

	for _, def := range expectedDefinitions {
		assert.Contains(t, schema, def,
			"schema missing definition: %s", def)
	}
}

func TestSpiceDBPermissionCheck(t *testing.T) {
	requireSpiceDB(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client := newSpiceDBClient(t)

	// Write a test relationship: alice owns workspace "test-ws"
	_, err := client.WriteRelationships(ctx, &v1.WriteRelationshipsRequest{
		Updates: []*v1.RelationshipUpdate{
			{
				Operation: v1.RelationshipUpdate_OPERATION_TOUCH,
				Relationship: &v1.Relationship{
					Resource: &v1.ObjectReference{
						ObjectType: "workspace",
						ObjectId:   "test-ws",
					},
					Relation: "owner",
					Subject: &v1.SubjectReference{
						Object: &v1.ObjectReference{
							ObjectType: "user",
							ObjectId:   "alice",
						},
					},
				},
			},
		},
	})
	require.NoError(t, err, "failed to write test relationship")

	// Check: alice should have "view" permission on workspace "test-ws"
	checkResp, err := client.CheckPermission(ctx, &v1.CheckPermissionRequest{
		Consistency: &v1.Consistency{
			Requirement: &v1.Consistency_FullyConsistent{FullyConsistent: true},
		},
		Resource: &v1.ObjectReference{
			ObjectType: "workspace",
			ObjectId:   "test-ws",
		},
		Permission: "view",
		Subject: &v1.SubjectReference{
			Object: &v1.ObjectReference{
				ObjectType: "user",
				ObjectId:   "alice",
			},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, v1.CheckPermissionResponse_PERMISSIONSHIP_HAS_PERMISSION,
		checkResp.Permissionship,
		"alice should have view permission on workspace she owns")

	// Check: bob should NOT have "view" permission
	checkResp, err = client.CheckPermission(ctx, &v1.CheckPermissionRequest{
		Consistency: &v1.Consistency{
			Requirement: &v1.Consistency_FullyConsistent{FullyConsistent: true},
		},
		Resource: &v1.ObjectReference{
			ObjectType: "workspace",
			ObjectId:   "test-ws",
		},
		Permission: "view",
		Subject: &v1.SubjectReference{
			Object: &v1.ObjectReference{
				ObjectType: "user",
				ObjectId:   "bob",
			},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, v1.CheckPermissionResponse_PERMISSIONSHIP_NO_PERMISSION,
		checkResp.Permissionship,
		"bob should NOT have view permission on alice's workspace")

	// Clean up
	_, err = client.WriteRelationships(ctx, &v1.WriteRelationshipsRequest{
		Updates: []*v1.RelationshipUpdate{
			{
				Operation: v1.RelationshipUpdate_OPERATION_DELETE,
				Relationship: &v1.Relationship{
					Resource: &v1.ObjectReference{
						ObjectType: "workspace",
						ObjectId:   "test-ws",
					},
					Relation: "owner",
					Subject: &v1.SubjectReference{
						Object: &v1.ObjectReference{
							ObjectType: "user",
							ObjectId:   "alice",
						},
					},
				},
			},
		},
	})
	require.NoError(t, err)
}

func TestSpiceDBTeamPermissionChain(t *testing.T) {
	requireSpiceDB(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client := newSpiceDBClient(t)

	// Set up: alice is member of team "eng", team "eng" has viewer on workspace "shared-ws"
	_, err := client.WriteRelationships(ctx, &v1.WriteRelationshipsRequest{
		Updates: []*v1.RelationshipUpdate{
			{
				Operation: v1.RelationshipUpdate_OPERATION_TOUCH,
				Relationship: &v1.Relationship{
					Resource: &v1.ObjectReference{ObjectType: "team", ObjectId: "eng"},
					Relation: "member",
					Subject:  &v1.SubjectReference{Object: &v1.ObjectReference{ObjectType: "user", ObjectId: "alice"}},
				},
			},
			{
				Operation: v1.RelationshipUpdate_OPERATION_TOUCH,
				Relationship: &v1.Relationship{
					Resource: &v1.ObjectReference{ObjectType: "workspace", ObjectId: "shared-ws"},
					Relation: "viewer",
					Subject: &v1.SubjectReference{
						Object:           &v1.ObjectReference{ObjectType: "team", ObjectId: "eng"},
						OptionalRelation: "member",
					},
				},
			},
		},
	})
	require.NoError(t, err)

	// alice should have view permission via team membership
	checkResp, err := client.CheckPermission(ctx, &v1.CheckPermissionRequest{
		Consistency: &v1.Consistency{
			Requirement: &v1.Consistency_FullyConsistent{FullyConsistent: true},
		},
		Resource:   &v1.ObjectReference{ObjectType: "workspace", ObjectId: "shared-ws"},
		Permission: "view",
		Subject:    &v1.SubjectReference{Object: &v1.ObjectReference{ObjectType: "user", ObjectId: "alice"}},
	})
	require.NoError(t, err)
	assert.Equal(t, v1.CheckPermissionResponse_PERMISSIONSHIP_HAS_PERMISSION,
		checkResp.Permissionship,
		"alice should have view on shared-ws via team eng membership")

	// bob (not in team) should NOT have permission
	checkResp, err = client.CheckPermission(ctx, &v1.CheckPermissionRequest{
		Consistency: &v1.Consistency{
			Requirement: &v1.Consistency_FullyConsistent{FullyConsistent: true},
		},
		Resource:   &v1.ObjectReference{ObjectType: "workspace", ObjectId: "shared-ws"},
		Permission: "view",
		Subject:    &v1.SubjectReference{Object: &v1.ObjectReference{ObjectType: "user", ObjectId: "bob"}},
	})
	require.NoError(t, err)
	assert.Equal(t, v1.CheckPermissionResponse_PERMISSIONSHIP_NO_PERMISSION,
		checkResp.Permissionship,
		"bob should NOT have view on shared-ws (not in team eng)")

	// Clean up
	_, err = client.WriteRelationships(ctx, &v1.WriteRelationshipsRequest{
		Updates: []*v1.RelationshipUpdate{
			{
				Operation: v1.RelationshipUpdate_OPERATION_DELETE,
				Relationship: &v1.Relationship{
					Resource: &v1.ObjectReference{ObjectType: "team", ObjectId: "eng"},
					Relation: "member",
					Subject:  &v1.SubjectReference{Object: &v1.ObjectReference{ObjectType: "user", ObjectId: "alice"}},
				},
			},
			{
				Operation: v1.RelationshipUpdate_OPERATION_DELETE,
				Relationship: &v1.Relationship{
					Resource: &v1.ObjectReference{ObjectType: "workspace", ObjectId: "shared-ws"},
					Relation: "viewer",
					Subject: &v1.SubjectReference{
						Object:           &v1.ObjectReference{ObjectType: "team", ObjectId: "eng"},
						OptionalRelation: "member",
					},
				},
			},
		},
	})
	require.NoError(t, err)
}
