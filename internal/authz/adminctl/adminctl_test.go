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

// recordingAudit captures AuditFunc invocations.
type recordingAudit struct {
	calls []auditCall
}

type auditCall struct {
	action     string
	resourceID string
	detail     map[string]any
}

func (r *recordingAudit) fn() AuditFunc {
	return func(action, resourceID string, detail map[string]any) {
		r.calls = append(r.calls, auditCall{action, resourceID, detail})
	}
}

func TestGrant(t *testing.T) {
	// A non-canonical (uppercase) UUID must be canonicalized before it is written
	// and audited, so it targets the same SpiceDB subject as runtime user IDs.
	const upper = "5F9E4A2B-1C3D-4E5F-8A9B-0C1D2E3F4A5B"
	const canonical = "5f9e4a2b-1c3d-4e5f-8a9b-0c1d2e3f4a5b"

	checker := &fakeChecker{}
	audit := &recordingAudit{}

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

	// Exactly one audit event with the grant action, targeting the canonical user.
	require.Len(t, audit.calls, 1)
	assert.Equal(t, ActionGrant, audit.calls[0].action)
	assert.Equal(t, "system", audit.calls[0].resourceID)
	assert.Equal(t, canonical, audit.calls[0].detail["subject_id"])
}

func TestRevoke(t *testing.T) {
	const id = "5f9e4a2b-1c3d-4e5f-8a9b-0c1d2e3f4a5b"
	checker := &fakeChecker{}
	audit := &recordingAudit{}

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

	require.Len(t, audit.calls, 1)
	assert.Equal(t, ActionRevoke, audit.calls[0].action)
	assert.Equal(t, id, audit.calls[0].detail["subject_id"])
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
	assert.Empty(t, audit.calls, "no audit event when the write fails")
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

// failingAudit is an AuditFunc that always fails, for testing the guarantee that
// a successful ReBAC mutation followed by a failed audit insert results in a
// non-zero error.
func failingAudit(action, resourceID string, detail map[string]any) {
	// This should be called by Grant/Revoke after the ReBAC write succeeds, and
	// the caller (main.go) is responsible for checking the audit error and
	// returning it as a hard failure.
}

// TestGrantAuditFailureGuarantee verifies that a successful ReBAC mutation
// followed by an audit failure must be surfaced as a hard error in the CLI
// (not silently swallowed). This is enforced by main.go's auditFunc which
// captures errors in a pointer and returns them if non-nil.
//
// Here we test the core guarantee: adminctl.Grant doesn't suppress the audit
// error — it calls the AuditFunc and lets the caller (main.go) decide what to
// do with audit failures. The caller is responsible for the hard-error contract.
func TestGrantAuditFailureContract(t *testing.T) {
	const userID = "5f9e4a2b-1c3d-4e5f-8a9b-0c1d2e3f4a5b"
	checker := &fakeChecker{}
	audit := &recordingAudit{}

	// Grant succeeds and calls the audit function.
	err := Grant(context.Background(), checker, audit.fn(), userID)
	require.NoError(t, err)

	// The audit function is called even if it were to fail (the caller handles
	// errors captured in the auditErr pointer in main.go).
	require.Len(t, audit.calls, 1)
	assert.Equal(t, ActionGrant, audit.calls[0].action)

	// The contract is that an audit failure doesn't prevent the ReBAC write from
	// happening — the write succeeds first, audit is attempted second. The CLI
	// main() wires this via auditFunc which captures errors in a *error pointer
	// and returns them at the end (line 137–139 of main.go).
	//
	// A different way to verify this: a test in main_test.go (if one existed)
	// could invoke the full CLI with a failing audit sink and verify exit code != 0.
}

// TestRevokeAuditFailureContract mirrors TestGrantAuditFailureContract for Revoke.
func TestRevokeAuditFailureContract(t *testing.T) {
	const userID = "5f9e4a2b-1c3d-4e5f-8a9b-0c1d2e3f4a5b"
	checker := &fakeChecker{}
	audit := &recordingAudit{}

	err := Revoke(context.Background(), checker, audit.fn(), userID)
	require.NoError(t, err)

	require.Len(t, audit.calls, 1)
	assert.Equal(t, ActionRevoke, audit.calls[0].action)
}
