package authz

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordingChecker captures writes and serves canned reads.
type recordingChecker struct {
	fakeChecker
	existing []rebac.Relationship
	writes   [][]rebac.RelationshipUpdate
}

func (r *recordingChecker) ReadRelationships(_ context.Context, _ rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return r.existing, nil
}
func (r *recordingChecker) WriteRelationships(_ context.Context, u []rebac.RelationshipUpdate) error {
	r.writes = append(r.writes, u)
	return nil
}

func flatWrites(w [][]rebac.RelationshipUpdate) []rebac.RelationshipUpdate {
	var out []rebac.RelationshipUpdate
	for _, batch := range w {
		out = append(out, batch...)
	}
	return out
}

func TestEnsurePlatformAdmins(t *testing.T) {
	teamID := uuid.New()
	opsAdmin := uuid.New().String() // ops-granted admin@user — must be preserved
	keep := uuid.New().String()     // in config AND already present
	add := uuid.New().String()      // in config, not present
	remove := uuid.New().String()   // present, not in config

	// The pool is no longer queried (no platform-admins team is ensured here); a
	// bare mock with no expectations verifies we issue no SQL.
	newPool := func(t *testing.T) pgxmock.PgxPoolIface {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		return mock
	}

	t.Run("strips group admin, preserves ops admin, reconciles break-glass", func(t *testing.T) {
		mock := newPool(t)
		defer mock.Close()

		rc := &recordingChecker{existing: []rebac.Relationship{
			{Relation: "bootstrap_admin", SubjectType: "user", SubjectID: keep},
			{Relation: "bootstrap_admin", SubjectType: "user", SubjectID: remove},
			{Relation: "admin", SubjectType: "team", SubjectID: teamID.String()}, // legacy group path
			{Relation: "admin", SubjectType: "user", SubjectID: opsAdmin},        // ops grant
		}}

		err := EnsurePlatformAdmins(context.Background(), rc, mock, []string{keep, add, "not-a-uuid"})
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())

		w := flatWrites(rc.writes)

		// Legacy group-derived admin@team tuple is deleted (with the member relation
		// so SpiceDB matches the exact tuple that was written).
		assert.Contains(t, w, rebac.RelationshipUpdate{
			Operation: rebac.RelationshipDelete, ResourceType: "platform", ResourceID: "system",
			Relation: "admin", SubjectType: "team", SubjectID: teamID.String(), SubjectRelation: "member",
		})
		// No admin@team tuple is ever (re)created.
		for _, u := range w {
			if u.Operation == rebac.RelationshipCreate && u.Relation == "admin" && u.SubjectType == "team" {
				t.Fatalf("must not create admin@team tuple: %+v", u)
			}
		}
		// missing config admin created
		assert.Contains(t, w, rebac.RelationshipUpdate{
			Operation: rebac.RelationshipCreate, ResourceType: "platform", ResourceID: "system",
			Relation: "bootstrap_admin", SubjectType: "user", SubjectID: add,
		})
		// removed config admin deleted
		assert.Contains(t, w, rebac.RelationshipUpdate{
			Operation: rebac.RelationshipDelete, ResourceType: "platform", ResourceID: "system",
			Relation: "bootstrap_admin", SubjectType: "user", SubjectID: remove,
		})
		// the kept one is neither created nor deleted
		for _, u := range w {
			if u.Relation == "bootstrap_admin" && u.SubjectID == keep {
				t.Fatalf("kept admin should not be rewritten: %+v", u)
			}
		}

		// Ops-granted admin@user is NEVER touched by reconciliation.
		for _, u := range w {
			if u.Relation == "admin" && u.SubjectType == "user" {
				t.Fatalf("reconciliation must never touch an ops admin@user tuple: %+v", u)
			}
		}
	})

	t.Run("canonicalizes non-canonical config UUIDs", func(t *testing.T) {
		mock := newPool(t)
		defer mock.Close()

		canonical := uuid.New().String()           // lowercase hyphenated — the runtime subject form
		nonCanonical := strings.ToUpper(canonical) // valid per uuid.Parse, but not the subject form

		rc := &recordingChecker{} // nothing present yet

		err := EnsurePlatformAdmins(context.Background(), rc, mock, []string{nonCanonical})
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())

		w := flatWrites(rc.writes)
		// The grant must target the CANONICAL subject so it matches UserID.String() at check time.
		assert.Contains(t, w, rebac.RelationshipUpdate{
			Operation: rebac.RelationshipCreate, ResourceType: "platform", ResourceID: "system",
			Relation: "bootstrap_admin", SubjectType: "user", SubjectID: canonical,
		})
		// And must NOT store the raw uppercase form (which would never authorize the admin).
		for _, u := range w {
			if u.Relation == "bootstrap_admin" && u.SubjectID == nonCanonical {
				t.Fatalf("stored non-canonical subject %q — would never match the runtime subject", u.SubjectID)
			}
		}
	})

	t.Run("empty config still strips group admin and clears break-glass", func(t *testing.T) {
		mock := newPool(t)
		defer mock.Close()

		rc := &recordingChecker{existing: []rebac.Relationship{
			{Relation: "bootstrap_admin", SubjectType: "user", SubjectID: keep},
			{Relation: "admin", SubjectType: "team", SubjectID: teamID.String()},
			{Relation: "admin", SubjectType: "user", SubjectID: opsAdmin},
		}}

		err := EnsurePlatformAdmins(context.Background(), rc, mock, nil)
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())

		w := flatWrites(rc.writes)
		// legacy group-derived admin@team tuple is deleted
		assert.Contains(t, w, rebac.RelationshipUpdate{
			Operation: rebac.RelationshipDelete, ResourceType: "platform", ResourceID: "system",
			Relation: "admin", SubjectType: "team", SubjectID: teamID.String(), SubjectRelation: "member",
		})
		// present bootstrap_admin@user tuple IS deleted
		assert.Contains(t, w, rebac.RelationshipUpdate{
			Operation: rebac.RelationshipDelete, ResourceType: "platform", ResourceID: "system",
			Relation: "bootstrap_admin", SubjectType: "user", SubjectID: keep,
		})
		// ops admin@user preserved
		for _, u := range w {
			if u.Relation == "admin" && u.SubjectType == "user" {
				t.Fatalf("reconciliation must never touch an ops admin@user tuple: %+v", u)
			}
		}
	})
}
