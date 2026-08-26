package rebac

import (
	"context"
	"errors"
	"io"
	"testing"

	v1 "github.com/authzed/authzed-go/proto/authzed/api/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	rpcstatus "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc"
)

// fakeStream is a fake grpc.ServerStreamingClient that replays a fixed set of
// responses and then returns endErr (defaulting to io.EOF). Embedding the
// interface satisfies the unused methods; only Recv is exercised.
type fakeStream[T any] struct {
	grpc.ServerStreamingClient[T]
	items  []*T
	idx    int
	endErr error
}

func (f *fakeStream[T]) Recv() (*T, error) {
	if f.idx < len(f.items) {
		it := f.items[f.idx]
		f.idx++
		return it, nil
	}
	if f.endErr != nil {
		return nil, f.endErr
	}
	return nil, io.EOF
}

// fakePerms is a fake permissionsClient. Each method returns the configured
// response/error and records the last request it received.
type fakePerms struct {
	checkResp *v1.CheckPermissionResponse
	checkErr  error

	bulkResp *v1.CheckBulkPermissionsResponse
	bulkErr  error

	lookupResStream grpc.ServerStreamingClient[v1.LookupResourcesResponse]
	lookupResErr    error

	lookupSubStream grpc.ServerStreamingClient[v1.LookupSubjectsResponse]
	lookupSubErr    error

	writeResp *v1.WriteRelationshipsResponse
	writeErr  error

	readStream grpc.ServerStreamingClient[v1.ReadRelationshipsResponse]
	readErr    error

	lastCheck     *v1.CheckPermissionRequest
	lastBulk      *v1.CheckBulkPermissionsRequest
	lastLookupRes *v1.LookupResourcesRequest
	lastLookupSub *v1.LookupSubjectsRequest
	lastWrite     *v1.WriteRelationshipsRequest
	lastRead      *v1.ReadRelationshipsRequest
}

func (f *fakePerms) CheckPermission(_ context.Context, in *v1.CheckPermissionRequest, _ ...grpc.CallOption) (*v1.CheckPermissionResponse, error) {
	f.lastCheck = in
	return f.checkResp, f.checkErr
}

func (f *fakePerms) CheckBulkPermissions(_ context.Context, in *v1.CheckBulkPermissionsRequest, _ ...grpc.CallOption) (*v1.CheckBulkPermissionsResponse, error) {
	f.lastBulk = in
	return f.bulkResp, f.bulkErr
}

func (f *fakePerms) LookupResources(_ context.Context, in *v1.LookupResourcesRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[v1.LookupResourcesResponse], error) {
	f.lastLookupRes = in
	if f.lookupResErr != nil {
		return nil, f.lookupResErr
	}
	return f.lookupResStream, nil
}

func (f *fakePerms) LookupSubjects(_ context.Context, in *v1.LookupSubjectsRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[v1.LookupSubjectsResponse], error) {
	f.lastLookupSub = in
	if f.lookupSubErr != nil {
		return nil, f.lookupSubErr
	}
	return f.lookupSubStream, nil
}

func (f *fakePerms) WriteRelationships(_ context.Context, in *v1.WriteRelationshipsRequest, _ ...grpc.CallOption) (*v1.WriteRelationshipsResponse, error) {
	f.lastWrite = in
	return f.writeResp, f.writeErr
}

func (f *fakePerms) ReadRelationships(_ context.Context, in *v1.ReadRelationshipsRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[v1.ReadRelationshipsResponse], error) {
	f.lastRead = in
	if f.readErr != nil {
		return nil, f.readErr
	}
	return f.readStream, nil
}

// fakePerms must satisfy the seam interface.
var _ permissionsClient = (*fakePerms)(nil)

func newFakeClient(f *fakePerms) *Client { return &Client{client: f} }

// --- Check ---

func TestCheck_Allowed(t *testing.T) {
	f := &fakePerms{checkResp: &v1.CheckPermissionResponse{
		Permissionship: v1.CheckPermissionResponse_PERMISSIONSHIP_HAS_PERMISSION,
	}}
	c := newFakeClient(f)

	allowed, err := c.Check(context.Background(), CheckRequest{
		ResourceType: "conversation", ResourceID: "conv-1", Permission: "view",
		SubjectType: "user", SubjectID: "user-1",
	})
	require.NoError(t, err)
	assert.True(t, allowed)

	// Verify the request was mapped correctly onto the SpiceDB proto.
	require.NotNil(t, f.lastCheck)
	assert.Equal(t, "conversation", f.lastCheck.Resource.ObjectType)
	assert.Equal(t, "conv-1", f.lastCheck.Resource.ObjectId)
	assert.Equal(t, "view", f.lastCheck.Permission)
	assert.Equal(t, "user", f.lastCheck.Subject.Object.ObjectType)
	assert.Equal(t, "user-1", f.lastCheck.Subject.Object.ObjectId)
	assert.True(t, f.lastCheck.Consistency.GetFullyConsistent())
}

func TestCheck_Denied(t *testing.T) {
	f := &fakePerms{checkResp: &v1.CheckPermissionResponse{
		Permissionship: v1.CheckPermissionResponse_PERMISSIONSHIP_NO_PERMISSION,
	}}
	c := newFakeClient(f)

	allowed, err := c.Check(context.Background(), CheckRequest{
		ResourceType: "conversation", ResourceID: "conv-1", Permission: "view",
		SubjectType: "user", SubjectID: "user-2",
	})
	require.NoError(t, err)
	assert.False(t, allowed)
}

func TestCheck_Error(t *testing.T) {
	f := &fakePerms{checkErr: errors.New("boom")}
	c := newFakeClient(f)

	allowed, err := c.Check(context.Background(), CheckRequest{ResourceType: "conversation"})
	require.Error(t, err)
	assert.False(t, allowed)
	assert.Contains(t, err.Error(), "check permission")
}

// --- CheckBulk ---

func bulkItem(p v1.CheckPermissionResponse_Permissionship) *v1.CheckBulkPermissionsPair {
	return &v1.CheckBulkPermissionsPair{
		Response: &v1.CheckBulkPermissionsPair_Item{
			Item: &v1.CheckBulkPermissionsResponseItem{Permissionship: p},
		},
	}
}

func TestCheckBulk_MixedResults(t *testing.T) {
	f := &fakePerms{bulkResp: &v1.CheckBulkPermissionsResponse{
		Pairs: []*v1.CheckBulkPermissionsPair{
			bulkItem(v1.CheckPermissionResponse_PERMISSIONSHIP_HAS_PERMISSION),
			bulkItem(v1.CheckPermissionResponse_PERMISSIONSHIP_NO_PERMISSION),
		},
	}}
	c := newFakeClient(f)

	results, err := c.CheckBulk(context.Background(), []CheckRequest{
		{ResourceType: "model", ResourceID: "gpt-4", Permission: "use", SubjectType: "user", SubjectID: "u1"},
		{ResourceType: "model", ResourceID: "claude", Permission: "use", SubjectType: "user", SubjectID: "u1"},
	})
	require.NoError(t, err)
	assert.Equal(t, []bool{true, false}, results)

	// Verify request items were built and consistency set.
	require.NotNil(t, f.lastBulk)
	require.Len(t, f.lastBulk.Items, 2)
	assert.Equal(t, "gpt-4", f.lastBulk.Items[0].Resource.ObjectId)
	assert.True(t, f.lastBulk.Consistency.GetFullyConsistent())
}

func TestCheckBulk_PairError(t *testing.T) {
	f := &fakePerms{bulkResp: &v1.CheckBulkPermissionsResponse{
		Pairs: []*v1.CheckBulkPermissionsPair{
			{Response: &v1.CheckBulkPermissionsPair_Error{Error: &rpcstatus.Status{Message: "caveat missing"}}},
		},
	}}
	c := newFakeClient(f)

	results, err := c.CheckBulk(context.Background(), []CheckRequest{{ResourceType: "model"}})
	require.Error(t, err)
	assert.Nil(t, results)
	assert.Contains(t, err.Error(), "check 0 failed")
	assert.Contains(t, err.Error(), "caveat missing")
}

func TestCheckBulk_NilItem(t *testing.T) {
	f := &fakePerms{bulkResp: &v1.CheckBulkPermissionsResponse{
		Pairs: []*v1.CheckBulkPermissionsPair{{}}, // neither item nor error
	}}
	c := newFakeClient(f)

	results, err := c.CheckBulk(context.Background(), []CheckRequest{{ResourceType: "model"}})
	require.Error(t, err)
	assert.Nil(t, results)
	assert.Contains(t, err.Error(), "no result item")
}

func TestCheckBulk_RPCError(t *testing.T) {
	f := &fakePerms{bulkErr: errors.New("unavailable")}
	c := newFakeClient(f)

	results, err := c.CheckBulk(context.Background(), []CheckRequest{{ResourceType: "model"}})
	require.Error(t, err)
	assert.Nil(t, results)
	assert.Contains(t, err.Error(), "bulk check permission")
}

// --- LookupResources ---

func TestLookupResources_Success(t *testing.T) {
	f := &fakePerms{lookupResStream: &fakeStream[v1.LookupResourcesResponse]{
		items: []*v1.LookupResourcesResponse{
			{ResourceObjectId: "conv-1"},
			{ResourceObjectId: "conv-2", AfterResultCursor: &v1.Cursor{Token: "cursor-xyz"}},
		},
	}}
	c := newFakeClient(f)

	res, err := c.LookupResources(context.Background(), LookupRequest{
		ResourceType: "conversation", Permission: "view",
		SubjectType: "user", SubjectID: "u1", Limit: 50, Cursor: "start-token",
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"conv-1", "conv-2"}, res.ResourceIDs)
	assert.Equal(t, "cursor-xyz", res.Cursor)

	// Optional limit and cursor should be threaded into the request.
	require.NotNil(t, f.lastLookupRes)
	assert.Equal(t, uint32(50), f.lastLookupRes.OptionalLimit)
	require.NotNil(t, f.lastLookupRes.OptionalCursor)
	assert.Equal(t, "start-token", f.lastLookupRes.OptionalCursor.Token)
	assert.Equal(t, "conversation", f.lastLookupRes.ResourceObjectType)
}

func TestLookupResources_NoLimitOrCursor(t *testing.T) {
	f := &fakePerms{lookupResStream: &fakeStream[v1.LookupResourcesResponse]{}}
	c := newFakeClient(f)

	res, err := c.LookupResources(context.Background(), LookupRequest{
		ResourceType: "conversation", Permission: "view", SubjectType: "user", SubjectID: "u1",
	})
	require.NoError(t, err)
	assert.Empty(t, res.ResourceIDs)
	assert.Empty(t, res.Cursor)

	require.NotNil(t, f.lastLookupRes)
	assert.Zero(t, f.lastLookupRes.OptionalLimit)
	assert.Nil(t, f.lastLookupRes.OptionalCursor)
}

func TestLookupResources_StreamOpenError(t *testing.T) {
	f := &fakePerms{lookupResErr: errors.New("denied")}
	c := newFakeClient(f)

	res, err := c.LookupResources(context.Background(), LookupRequest{ResourceType: "conversation"})
	require.Error(t, err)
	assert.Nil(t, res)
	assert.Contains(t, err.Error(), "lookup resources")
}

// --- LookupSubjects ---

func TestLookupSubjects_Success(t *testing.T) {
	f := &fakePerms{lookupSubStream: &fakeStream[v1.LookupSubjectsResponse]{
		items: []*v1.LookupSubjectsResponse{
			{Subject: &v1.ResolvedSubject{SubjectObjectId: "user-1"}},
			{Subject: &v1.ResolvedSubject{SubjectObjectId: "user-2"}},
		},
	}}
	c := newFakeClient(f)

	subs, err := c.LookupSubjects(context.Background(), LookupRequest{
		ResourceType: "conversation", SubjectID: "conv-1", Permission: "view", SubjectType: "user",
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"user-1", "user-2"}, subs)

	// Note: LookupSubjects reuses SubjectID as the resource id (see client.go).
	require.NotNil(t, f.lastLookupSub)
	assert.Equal(t, "conv-1", f.lastLookupSub.Resource.ObjectId)
	assert.Equal(t, "user", f.lastLookupSub.SubjectObjectType)
}

func TestLookupSubjects_StreamOpenError(t *testing.T) {
	f := &fakePerms{lookupSubErr: errors.New("denied")}
	c := newFakeClient(f)

	subs, err := c.LookupSubjects(context.Background(), LookupRequest{ResourceType: "conversation"})
	require.Error(t, err)
	assert.Nil(t, subs)
	assert.Contains(t, err.Error(), "lookup subjects")
}

// --- WriteRelationships ---

func TestWriteRelationships_TouchAndDelete(t *testing.T) {
	f := &fakePerms{writeResp: &v1.WriteRelationshipsResponse{}}
	c := newFakeClient(f)

	err := c.WriteRelationships(context.Background(), []RelationshipUpdate{
		{Operation: RelationshipCreate, ResourceType: "conversation", ResourceID: "c1", Relation: "owner", SubjectType: "user", SubjectID: "u1"},
		{Operation: RelationshipDelete, ResourceType: "conversation", ResourceID: "c1", Relation: "viewer", SubjectType: "user", SubjectID: "u2"},
	})
	require.NoError(t, err)

	require.NotNil(t, f.lastWrite)
	require.Len(t, f.lastWrite.Updates, 2)
	assert.Equal(t, v1.RelationshipUpdate_OPERATION_TOUCH, f.lastWrite.Updates[0].Operation)
	assert.Equal(t, v1.RelationshipUpdate_OPERATION_DELETE, f.lastWrite.Updates[1].Operation)
	assert.Equal(t, "owner", f.lastWrite.Updates[0].Relationship.Relation)
	assert.Equal(t, "u2", f.lastWrite.Updates[1].Relationship.Subject.Object.ObjectId)
}

func TestWriteRelationships_Empty(t *testing.T) {
	f := &fakePerms{writeResp: &v1.WriteRelationshipsResponse{}}
	c := newFakeClient(f)

	err := c.WriteRelationships(context.Background(), nil)
	require.NoError(t, err)
	require.NotNil(t, f.lastWrite)
	assert.Empty(t, f.lastWrite.Updates)
}

func TestWriteRelationships_Error(t *testing.T) {
	f := &fakePerms{writeErr: errors.New("conflict")}
	c := newFakeClient(f)

	err := c.WriteRelationships(context.Background(), []RelationshipUpdate{
		{Operation: RelationshipCreate, ResourceType: "conversation", ResourceID: "c1", Relation: "owner", SubjectType: "user", SubjectID: "u1"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "write relationships")
}

// --- ReadRelationships ---

func readResp(resType, resID, rel, subType, subID string) *v1.ReadRelationshipsResponse {
	return &v1.ReadRelationshipsResponse{
		Relationship: &v1.Relationship{
			Resource: &v1.ObjectReference{ObjectType: resType, ObjectId: resID},
			Relation: rel,
			Subject:  &v1.SubjectReference{Object: &v1.ObjectReference{ObjectType: subType, ObjectId: subID}},
		},
	}
}

func TestReadRelationships_Success(t *testing.T) {
	f := &fakePerms{readStream: &fakeStream[v1.ReadRelationshipsResponse]{
		items: []*v1.ReadRelationshipsResponse{
			readResp("workspace", "ws-1", "owner", "user", "u1"),
			readResp("workspace", "ws-1", "member", "user", "u2"),
		},
		endErr: io.EOF,
	}}
	c := newFakeClient(f)

	rels, err := c.ReadRelationships(context.Background(), ReadRelationshipsRequest{
		ResourceType: "workspace", ResourceID: "ws-1",
	})
	require.NoError(t, err)
	require.Len(t, rels, 2)
	assert.Equal(t, Relationship{ResourceType: "workspace", ResourceID: "ws-1", Relation: "owner", SubjectType: "user", SubjectID: "u1"}, rels[0])
	assert.Equal(t, "member", rels[1].Relation)

	require.NotNil(t, f.lastRead)
	assert.Equal(t, "workspace", f.lastRead.RelationshipFilter.ResourceType)
	assert.Equal(t, "ws-1", f.lastRead.RelationshipFilter.OptionalResourceId)
	assert.Empty(t, f.lastRead.RelationshipFilter.OptionalRelation)
}

func TestReadRelationships_WithRelationFilter(t *testing.T) {
	f := &fakePerms{readStream: &fakeStream[v1.ReadRelationshipsResponse]{endErr: io.EOF}}
	c := newFakeClient(f)

	rels, err := c.ReadRelationships(context.Background(), ReadRelationshipsRequest{
		ResourceType: "workspace", ResourceID: "ws-1", Relation: "owner",
	})
	require.NoError(t, err)
	assert.Empty(t, rels)
	require.NotNil(t, f.lastRead)
	assert.Equal(t, "owner", f.lastRead.RelationshipFilter.OptionalRelation)
}

func TestReadRelationships_StreamOpenError(t *testing.T) {
	f := &fakePerms{readErr: errors.New("denied")}
	c := newFakeClient(f)

	rels, err := c.ReadRelationships(context.Background(), ReadRelationshipsRequest{ResourceType: "workspace"})
	require.Error(t, err)
	assert.Nil(t, rels)
	assert.Contains(t, err.Error(), "read relationships")
}

func TestReadRelationships_MidStreamError(t *testing.T) {
	// Non-EOF error mid-stream: client discards partial results and returns error.
	f := &fakePerms{readStream: &fakeStream[v1.ReadRelationshipsResponse]{
		items:  []*v1.ReadRelationshipsResponse{readResp("workspace", "ws-1", "owner", "user", "u1")},
		endErr: errors.New("connection reset"),
	}}
	c := newFakeClient(f)

	rels, err := c.ReadRelationships(context.Background(), ReadRelationshipsRequest{ResourceType: "workspace", ResourceID: "ws-1"})
	require.Error(t, err)
	assert.Nil(t, rels)
	assert.Contains(t, err.Error(), "stream error")
}

// --- SubjectRelation support ---

func TestCheck_SetsSubjectRelation(t *testing.T) {
	f := &fakePerms{checkResp: &v1.CheckPermissionResponse{
		Permissionship: v1.CheckPermissionResponse_PERMISSIONSHIP_HAS_PERMISSION,
	}}
	c := newFakeClient(f)

	_, err := c.Check(context.Background(), CheckRequest{
		ResourceType: "platform", ResourceID: "system", Permission: "administer",
		SubjectType: "team", SubjectID: "team-1", SubjectRelation: "member",
	})
	require.NoError(t, err)
	require.NotNil(t, f.lastCheck)
	assert.Equal(t, "member", f.lastCheck.Subject.OptionalRelation)
	assert.Equal(t, "team", f.lastCheck.Subject.Object.ObjectType)
	assert.Equal(t, "team-1", f.lastCheck.Subject.Object.ObjectId)
}

func TestCheck_EmptySubjectRelationByDefault(t *testing.T) {
	f := &fakePerms{checkResp: &v1.CheckPermissionResponse{
		Permissionship: v1.CheckPermissionResponse_PERMISSIONSHIP_NO_PERMISSION,
	}}
	c := newFakeClient(f)

	_, err := c.Check(context.Background(), CheckRequest{
		ResourceType: "workspace", ResourceID: "w1", Permission: "view",
		SubjectType: "user", SubjectID: "u1",
	})
	require.NoError(t, err)
	assert.Equal(t, "", f.lastCheck.Subject.OptionalRelation)
}

func TestWriteRelationships_SetsSubjectRelation(t *testing.T) {
	f := &fakePerms{writeResp: &v1.WriteRelationshipsResponse{}}
	c := newFakeClient(f)

	err := c.WriteRelationships(context.Background(), []RelationshipUpdate{{
		Operation: RelationshipCreate, ResourceType: "platform", ResourceID: "system",
		Relation: "admin", SubjectType: "team", SubjectID: "team-1", SubjectRelation: "member",
	}})
	require.NoError(t, err)
	require.NotNil(t, f.lastWrite)
	require.Len(t, f.lastWrite.Updates, 1)
	subj := f.lastWrite.Updates[0].Relationship.Subject
	assert.Equal(t, "member", subj.OptionalRelation)
	assert.Equal(t, "team", subj.Object.ObjectType)
	assert.Equal(t, "team-1", subj.Object.ObjectId)
}

func TestWriteRelationships_EmptySubjectRelationByDefault(t *testing.T) {
	f := &fakePerms{writeResp: &v1.WriteRelationshipsResponse{}}
	c := newFakeClient(f)

	err := c.WriteRelationships(context.Background(), []RelationshipUpdate{{
		Operation: RelationshipCreate, ResourceType: "workspace", ResourceID: "w1",
		Relation: "admin", SubjectType: "user", SubjectID: "u1",
	}})
	require.NoError(t, err)
	assert.Equal(t, "", f.lastWrite.Updates[0].Relationship.Subject.OptionalRelation)
}
