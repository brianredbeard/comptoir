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
	keep := uuid.New().String()   // in config AND already present
	add := uuid.New().String()    // in config, not present
	remove := uuid.New().String() // present, not in config

	newPool := func(t *testing.T) pgxmock.PgxPoolIface {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		mock.ExpectQuery("INSERT INTO teams").
			WithArgs("platform-admins").
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(teamID))
		return mock
	}

	t.Run("touches team tuple and reconciles break-glass admins", func(t *testing.T) {
		mock := newPool(t)
		defer mock.Close()

		rc := &recordingChecker{existing: []rebac.Relationship{
			{Relation: "bootstrap_admin", SubjectType: "user", SubjectID: keep},
			{Relation: "bootstrap_admin", SubjectType: "user", SubjectID: remove},
			{Relation: "admin", SubjectType: "team", SubjectID: teamID.String()}, // untouched kind
		}}

		err := EnsurePlatformAdmins(context.Background(), rc, mock, []string{keep, add, "not-a-uuid"})
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())

		w := flatWrites(rc.writes)
		// team admin tuple touched (create/touch)
		assert.Contains(t, w, rebac.RelationshipUpdate{
			Operation: rebac.RelationshipCreate, ResourceType: "platform", ResourceID: "system",
			Relation: "admin", SubjectType: "team", SubjectID: teamID.String(), SubjectRelation: "member",
		})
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

		// lock the never-delete-admin invariant
		for _, u := range w {
			if u.Operation == rebac.RelationshipDelete && u.Relation != "bootstrap_admin" {
				t.Fatalf("reconciliation must never delete a %q tuple: %+v", u.Relation, u)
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

	t.Run("empty config no-op", func(t *testing.T) {
		mock := newPool(t)
		defer mock.Close()

		rc := &recordingChecker{existing: []rebac.Relationship{
			{Relation: "bootstrap_admin", SubjectType: "user", SubjectID: keep},
			{Relation: "admin", SubjectType: "team", SubjectID: teamID.String()},
		}}

		err := EnsurePlatformAdmins(context.Background(), rc, mock, nil)
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())

		w := flatWrites(rc.writes)
		// team admin tuple IS still touched (create/touch with member relation)
		assert.Contains(t, w, rebac.RelationshipUpdate{
			Operation: rebac.RelationshipCreate, ResourceType: "platform", ResourceID: "system",
			Relation: "admin", SubjectType: "team", SubjectID: teamID.String(), SubjectRelation: "member",
		})
		// present bootstrap_admin@user tuple IS deleted
		assert.Contains(t, w, rebac.RelationshipUpdate{
			Operation: rebac.RelationshipDelete, ResourceType: "platform", ResourceID: "system",
			Relation: "bootstrap_admin", SubjectType: "user", SubjectID: keep,
		})
		// assert NO delete targets the admin relation
		for _, u := range w {
			if u.Operation == rebac.RelationshipDelete && u.Relation != "bootstrap_admin" {
				t.Fatalf("reconciliation must never delete a %q tuple: %+v", u.Relation, u)
			}
		}
	})
}
