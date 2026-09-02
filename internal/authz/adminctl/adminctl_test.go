package adminctl

import (
	"context"
	"errors"
	"testing"

	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeChecker records writes and serves canned reads. The Check/CheckBulk/Lookup
// methods are unused by adminctl and panic if called so tests fail loudly on
// unexpected access.
type fakeChecker struct {
	existing  []rebac.Relationship
	writes    [][]rebac.RelationshipUpdate
	writeErr  error
	readErr   error
	readCalls int
	// order, when set, records the relative ordering of audit/mutation calls so
	// tests can assert the durable intent event precedes the ReBAC write.
	order *[]string
}

func (f *fakeChecker) Check(context.Context, rebac.CheckRequest) (bool, error) {
	panic("Check not expected")
}
func (f *fakeChecker) CheckBulk(context.Context, []rebac.CheckRequest) ([]bool, error) {
	panic("CheckBulk not expected")
}
func (f *fakeChecker) LookupResources(context.Context, rebac.LookupRequest) (*rebac.LookupResult, error) {
	panic("LookupResources not expected")
}
func (f *fakeChecker) LookupSubjects(context.Context, rebac.LookupRequest) ([]string, error) {
	panic("LookupSubjects not expected")
}
func (f *fakeChecker) WriteRelationships(_ context.Context, u []rebac.RelationshipUpdate) error {
	if f.order != nil {
		*f.order = append(*f.order, "write")
	}
	if f.writeErr != nil {
		return f.writeErr
	}
	f.writes = append(f.writes, u)
	return nil
}
func (f *fakeChecker) ReadRelationships(context.Context, rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	f.readCalls++
	if f.readErr != nil {
		return nil, f.readErr
	}
	return f.existing, nil
}

// recordingAudit captures AuditFunc invocations. failOn, when set, makes the
// returned AuditFunc return the mapped error for a given action (simulating a
// durable-audit write failure); order, when set, records call ordering shared
// with a fakeChecker.
type recordingAudit struct {
	calls  []auditCall
	failOn map[string]error
	order  *[]string
}

type auditCall struct {
	action     string
	resourceID string
	detail     map[string]any
}

func (r *recordingAudit) fn() AuditFunc {
	return func(action, resourceID string, detail map[string]any) error {
		r.calls = append(r.calls, auditCall{action, resourceID, detail})
		if r.order != nil {
			*r.order = append(*r.order, "audit:"+action)
		}
		if r.failOn != nil {
			if err, ok := r.failOn[action]; ok {
				return err
			}
		}
		return nil
	}
}

func TestGrant(t *testing.T) {
	// A non-canonical (uppercase) UUID must be canonicalized before it is written
	// and audited, so it targets the same SpiceDB subject as runtime user IDs.
	const upper = "5F9E4A2B-1C3D-4E5F-8A9B-0C1D2E3F4A5B"
	const canonical = "5f9e4a2b-1c3d-4e5f-8a9b-0c1d2e3f4a5b"

	order := []string{}
	checker := &fakeChecker{order: &order}
	audit := &recordingAudit{order: &order}

	require.NoError(t, Grant(context.Background(), checker, audit.fn(), upper))

	// Exactly one write batch with exactly one RelationshipCreate for admin@user.
	require.Len(t, checker.writes, 1)
	require.Len(t, checker.writes[0], 1)
	assert.Equal(t, rebac.RelationshipUpdate{
		Operation:    rebac.RelationshipCreate,
		ResourceType: "platform",
		ResourceID:   "system",
		Relation:     "admin",
		SubjectType:  "user",
		SubjectID:    canonical,
	}, checker.writes[0][0])

	// Two audit events: durable intent (attempt) then success (grant), both
	// targeting the canonical user.
	require.Len(t, audit.calls, 2)
	assert.Equal(t, ActionGrantAttempt, audit.calls[0].action)
	assert.Equal(t, ActionGrant, audit.calls[1].action)
	assert.Equal(t, "system", audit.calls[1].resourceID)
	assert.Equal(t, canonical, audit.calls[1].detail["subject_id"])

	// The durable intent MUST be written before the ReBAC mutation.
	assert.Equal(t, []string{"audit:" + ActionGrantAttempt, "write", "audit:" + ActionGrant}, order)
}

func TestRevoke(t *testing.T) {
	const id = "5f9e4a2b-1c3d-4e5f-8a9b-0c1d2e3f4a5b"
	order := []string{}
	checker := &fakeChecker{order: &order}
	audit := &recordingAudit{order: &order}

	require.NoError(t, Revoke(context.Background(), checker, audit.fn(), id))

	require.Len(t, checker.writes, 1)
	require.Len(t, checker.writes[0], 1)
	assert.Equal(t, rebac.RelationshipUpdate{
		Operation:    rebac.RelationshipDelete,
		ResourceType: "platform",
		ResourceID:   "system",
		Relation:     "admin",
		SubjectType:  "user",
		SubjectID:    id,
	}, checker.writes[0][0])

	require.Len(t, audit.calls, 2)
	assert.Equal(t, ActionRevokeAttempt, audit.calls[0].action)
	assert.Equal(t, ActionRevoke, audit.calls[1].action)
	assert.Equal(t, id, audit.calls[1].detail["subject_id"])
	assert.Equal(t, []string{"audit:" + ActionRevokeAttempt, "write", "audit:" + ActionRevoke}, order)
}

func TestGrantInvalidUUID(t *testing.T) {
	checker := &fakeChecker{}
	audit := &recordingAudit{}

	err := Grant(context.Background(), checker, audit.fn(), "not-a-uuid")
	require.Error(t, err)
	assert.Empty(t, checker.writes, "no ReBAC write on invalid UUID")
	assert.Empty(t, audit.calls, "no audit event on invalid UUID")
}

func TestRevokeInvalidUUID(t *testing.T) {
	checker := &fakeChecker{}
	audit := &recordingAudit{}

	err := Revoke(context.Background(), checker, audit.fn(), "")
	require.Error(t, err)
	assert.Empty(t, checker.writes, "no ReBAC write on invalid UUID")
	assert.Empty(t, audit.calls, "no audit event on invalid UUID")
}

func TestGrantPropagatesWriteError(t *testing.T) {
	checker := &fakeChecker{writeErr: errors.New("spicedb down")}
	audit := &recordingAudit{}

	err := Grant(context.Background(), checker, audit.fn(), "5f9e4a2b-1c3d-4e5f-8a9b-0c1d2e3f4a5b")
	require.Error(t, err)
	assert.Empty(t, checker.writes, "no successful ReBAC write recorded on failure")

	// The attempt intent is recorded before the mutation, and a best-effort
	// failed event is recorded after; no success event is emitted.
	require.Len(t, audit.calls, 2)
	assert.Equal(t, ActionGrantAttempt, audit.calls[0].action)
	assert.Equal(t, ActionGrantFailed, audit.calls[1].action)
	assert.Contains(t, audit.calls[1].detail["error"], "spicedb down")
	for _, c := range audit.calls {
		assert.NotEqual(t, ActionGrant, c.action, "no success event when the write fails")
	}
}

func TestList(t *testing.T) {
	adminUser := "11111111-1111-1111-1111-111111111111"
	bootstrapUser := "22222222-2222-2222-2222-222222222222"
	checker := &fakeChecker{existing: []rebac.Relationship{
		{ResourceType: "platform", ResourceID: "system", Relation: "admin", SubjectType: "user", SubjectID: adminUser},
		{ResourceType: "platform", ResourceID: "system", Relation: "admin", SubjectType: "team", SubjectID: "team-1"},
		{ResourceType: "platform", ResourceID: "system", Relation: "admin", SubjectType: "service_account", SubjectID: "svc-1"},
		{ResourceType: "platform", ResourceID: "system", Relation: "bootstrap_admin", SubjectType: "user", SubjectID: bootstrapUser},
		// An unrelated relation must be ignored.
		{ResourceType: "platform", ResourceID: "system", Relation: "something_else", SubjectType: "user", SubjectID: "ignore-me"},
	}}

	entries, err := List(context.Background(), checker)
	require.NoError(t, err)
	require.Len(t, entries, 4)

	assert.Contains(t, entries, AdminEntry{Relation: "admin", SubjectType: "user", SubjectID: adminUser})
	assert.Contains(t, entries, AdminEntry{Relation: "admin", SubjectType: "team", SubjectID: "team-1"})
	assert.Contains(t, entries, AdminEntry{Relation: "admin", SubjectType: "service_account", SubjectID: "svc-1"})
	assert.Contains(t, entries, AdminEntry{Relation: "bootstrap_admin", SubjectType: "user", SubjectID: bootstrapUser})

	// Formatting groups by relation and lists both admin subjects and the
	// break-glass bootstrap_admin.
	lines := FormatList(entries)
	joined := ""
	for _, l := range lines {
		joined += l + "\n"
	}
	assert.Contains(t, joined, "admin (ops-granted):")
	assert.Contains(t, joined, "user:"+adminUser)
	assert.Contains(t, joined, "team:team-1")
	assert.Contains(t, joined, "service_account:svc-1")
	assert.Contains(t, joined, "bootstrap_admin (break-glass):")
	assert.Contains(t, joined, "user:"+bootstrapUser)
}

func TestListReadError(t *testing.T) {
	checker := &fakeChecker{readErr: errors.New("spicedb down")}
	_, err := List(context.Background(), checker)
	require.Error(t, err)
}

// TestGrantAbortsOnIntentFailure verifies the durable-intent guarantee: if the
// pre-mutation intent audit write fails, Grant aborts BEFORE any ReBAC write, so
// authority is never changed without a durable record of the attempt.
func TestGrantAbortsOnIntentFailure(t *testing.T) {
	const userID = "5f9e4a2b-1c3d-4e5f-8a9b-0c1d2e3f4a5b"
	checker := &fakeChecker{}
	audit := &recordingAudit{failOn: map[string]error{
		ActionGrantAttempt: errors.New("audit db down"),
	}}

	err := Grant(context.Background(), checker, audit.fn(), userID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "audit intent")
	assert.Empty(t, checker.writes, "no ReBAC write when the intent audit fails")

	// Only the attempt was tried; no success or failed event.
	require.Len(t, audit.calls, 1)
	assert.Equal(t, ActionGrantAttempt, audit.calls[0].action)
}

// TestRevokeAbortsOnIntentFailure mirrors the intent-failure guarantee for Revoke.
func TestRevokeAbortsOnIntentFailure(t *testing.T) {
	const userID = "5f9e4a2b-1c3d-4e5f-8a9b-0c1d2e3f4a5b"
	checker := &fakeChecker{}
	audit := &recordingAudit{failOn: map[string]error{
		ActionRevokeAttempt: errors.New("audit db down"),
	}}

	err := Revoke(context.Background(), checker, audit.fn(), userID)
	require.Error(t, err)
	assert.Empty(t, checker.writes, "no ReBAC write when the intent audit fails")
	require.Len(t, audit.calls, 1)
	assert.Equal(t, ActionRevokeAttempt, audit.calls[0].action)
}

// TestGrantSuccessAuditFailureIsHardError verifies that when the ReBAC change is
// live but the post-mutation success audit fails, Grant returns a hard error so
// the CLI exits non-zero. The durable intent row already records the attempt, so
// the change is never silently unaudited.
func TestGrantSuccessAuditFailureIsHardError(t *testing.T) {
	const userID = "5f9e4a2b-1c3d-4e5f-8a9b-0c1d2e3f4a5b"
	checker := &fakeChecker{}
	audit := &recordingAudit{failOn: map[string]error{
		ActionGrant: errors.New("audit db down"),
	}}

	err := Grant(context.Background(), checker, audit.fn(), userID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "success audit")

	// The ReBAC write DID happen, and both intent and success were attempted.
	require.Len(t, checker.writes, 1)
	require.Len(t, audit.calls, 2)
	assert.Equal(t, ActionGrantAttempt, audit.calls[0].action)
	assert.Equal(t, ActionGrant, audit.calls[1].action)
}
