package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockRebacChecker records WriteRelationships calls; other methods are no-ops
// unless configured. checkResult/checkErr control Check's return (used by the
// HandleMe platform_admin tests).
type mockRebacChecker struct {
	updates     [][]rebac.RelationshipUpdate
	writeErr    error
	checkResult bool
	checkErr    error
	lastCheck   *rebac.CheckRequest
}

func (m *mockRebacChecker) Check(ctx context.Context, req rebac.CheckRequest) (bool, error) {
	r := req
	m.lastCheck = &r
	return m.checkResult, m.checkErr
}
func (m *mockRebacChecker) CheckBulk(ctx context.Context, reqs []rebac.CheckRequest) ([]bool, error) {
	return nil, nil
}
func (m *mockRebacChecker) LookupResources(ctx context.Context, req rebac.LookupRequest) (*rebac.LookupResult, error) {
	return nil, nil
}
func (m *mockRebacChecker) LookupSubjects(ctx context.Context, req rebac.LookupRequest) ([]string, error) {
	return nil, nil
}
func (m *mockRebacChecker) WriteRelationships(ctx context.Context, updates []rebac.RelationshipUpdate) error {
	m.updates = append(m.updates, updates)
	return m.writeErr
}
func (m *mockRebacChecker) ReadRelationships(ctx context.Context, req rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

func TestNewGroupSyncer(t *testing.T) {
	assert.NotNil(t, NewGroupSyncer(nil, &mockRebacChecker{}))
}

func TestGroupSyncer_SyncUserGroups_NoOp(t *testing.T) {
	t.Run("nil rebac is a no-op", func(t *testing.T) {
		s := &GroupSyncer{pool: nil, rebac: nil}
		err := s.SyncUserGroups(context.Background(), uuid.New(), []string{"g1"})
		assert.NoError(t, err)
	})
}

// TM-029: an empty groups claim is authoritative — reconciliation must still run
// and remove stale memberships rather than short-circuiting.
func TestGroupSyncer_SyncUserGroups_EmptyGroupsRemovesStale(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	rebacMock := &mockRebacChecker{}
	s := &GroupSyncer{pool: mock, rebac: rebacMock}

	userID := uuid.New()
	staleTeamID := uuid.New()

	mock.ExpectQuery("SELECT t.id, t.keycloak_group").
		WithArgs(userID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "keycloak_group"}).
			AddRow(staleTeamID, "old-group"))
	mock.ExpectExec("DELETE FROM team_members").
		WithArgs(staleTeamID, userID).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	err = s.SyncUserGroups(context.Background(), userID, nil)
	require.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
	require.Len(t, rebacMock.updates, 1)
	assert.Equal(t, rebac.RelationshipDelete, rebacMock.updates[0][0].Operation)
	assert.Equal(t, staleTeamID.String(), rebacMock.updates[0][0].ResourceID)
}

// TM-029: a failed stale-membership removal must surface as an error, not be
// silently swallowed.
func TestGroupSyncer_SyncUserGroups_RemovalErrorSurfaces(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	rebacMock := &mockRebacChecker{}
	s := &GroupSyncer{pool: mock, rebac: rebacMock}

	userID := uuid.New()
	staleTeamID := uuid.New()

	mock.ExpectQuery("SELECT t.id, t.keycloak_group").
		WithArgs(userID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "keycloak_group"}).
			AddRow(staleTeamID, "old-group"))
	mock.ExpectExec("DELETE FROM team_members").
		WithArgs(staleTeamID, userID).
		WillReturnError(errors.New("db down"))

	err = s.SyncUserGroups(context.Background(), userID, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "stale membership")
}

func TestGroupSyncer_SyncUserGroups_AddsAndRemoves(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	rebacMock := &mockRebacChecker{}
	s := &GroupSyncer{pool: mock, rebac: rebacMock}

	userID := uuid.New()
	staleTeamID := uuid.New()
	newTeamID := uuid.New()

	// Current teams: user is in "old-group" (which will be removed).
	mock.ExpectQuery("SELECT t.id, t.keycloak_group").
		WithArgs(userID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "keycloak_group"}).
			AddRow(staleTeamID, "old-group"))

	// Desired group "new-group" is added: upsert team, add membership.
	mock.ExpectQuery("INSERT INTO teams").
		WithArgs("new-group").
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(newTeamID))
	mock.ExpectExec("INSERT INTO team_members").
		WithArgs(newTeamID, userID).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	// Stale "old-group" membership is removed.
	mock.ExpectExec("DELETE FROM team_members").
		WithArgs(staleTeamID, userID).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	err = s.SyncUserGroups(context.Background(), userID, []string{"new-group"})
	require.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())

	// One create relationship, one delete relationship.
	require.Len(t, rebacMock.updates, 2)
	assert.Equal(t, rebac.RelationshipCreate, rebacMock.updates[0][0].Operation)
	assert.Equal(t, newTeamID.String(), rebacMock.updates[0][0].ResourceID)
	assert.Equal(t, rebac.RelationshipDelete, rebacMock.updates[1][0].Operation)
	assert.Equal(t, staleTeamID.String(), rebacMock.updates[1][0].ResourceID)
}

func TestGroupSyncer_SyncUserGroups_AlreadyMember(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	rebacMock := &mockRebacChecker{}
	s := &GroupSyncer{pool: mock, rebac: rebacMock}

	userID := uuid.New()
	teamID := uuid.New()

	// User already belongs to the only desired group: nothing to add or remove.
	mock.ExpectQuery("SELECT t.id, t.keycloak_group").
		WithArgs(userID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "keycloak_group"}).
			AddRow(teamID, "eng"))

	err = s.SyncUserGroups(context.Background(), userID, []string{"eng"})
	require.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
	assert.Empty(t, rebacMock.updates, "no relationship writes when membership is unchanged")
}

func TestGroupSyncer_SyncUserGroups_GetTeamsError(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	s := &GroupSyncer{pool: mock, rebac: &mockRebacChecker{}}
	userID := uuid.New()

	mock.ExpectQuery("SELECT t.id, t.keycloak_group").
		WithArgs(userID).
		WillReturnError(errors.New("db down"))

	err = s.SyncUserGroups(context.Background(), userID, []string{"g1"})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "get user teams")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestGroupSyncer_getUserTeams(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	s := &GroupSyncer{pool: mock}
	userID := uuid.New()
	t1, t2 := uuid.New(), uuid.New()

	mock.ExpectQuery("SELECT t.id, t.keycloak_group").
		WithArgs(userID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "keycloak_group"}).
			AddRow(t1, "a").AddRow(t2, "b"))

	teams, err := s.getUserTeams(context.Background(), userID)
	require.NoError(t, err)
	require.Len(t, teams, 2)
	assert.Equal(t, "a", teams[0].keycloakGroup)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestGroupSyncer_upsertTeam(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	s := &GroupSyncer{pool: mock}
	teamID := uuid.New()

	mock.ExpectQuery("INSERT INTO teams").
		WithArgs("platform").
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(teamID))

	got, err := s.upsertTeam(context.Background(), "platform")
	require.NoError(t, err)
	assert.Equal(t, teamID, got)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestGroupSyncer_addAndRemoveMembership(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	s := &GroupSyncer{pool: mock}
	teamID, userID := uuid.New(), uuid.New()

	mock.ExpectExec("INSERT INTO team_members").
		WithArgs(teamID, userID).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	require.NoError(t, s.addMembership(context.Background(), teamID, userID))

	mock.ExpectExec("DELETE FROM team_members").
		WithArgs(teamID, userID).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	require.NoError(t, s.removeMembership(context.Background(), teamID, userID))

	assert.NoError(t, mock.ExpectationsWereMet())
}
