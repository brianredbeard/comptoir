package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/internal/rebac"
)

// GroupSyncPoolInterface abstracts pgxpool for testing.
type GroupSyncPoolInterface interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// GroupSyncer synchronizes Keycloak groups to teams table and SpiceDB relationships
type GroupSyncer struct {
	pool  GroupSyncPoolInterface
	rebac rebac.Checker
}

// NewGroupSyncer creates a new group syncer
func NewGroupSyncer(pool *pgxpool.Pool, rebac rebac.Checker) *GroupSyncer {
	return &GroupSyncer{pool: pool, rebac: rebac}
}

// SyncUserGroups synchronizes a user's Keycloak groups to teams and SpiceDB.
// An empty groups slice is authoritative: it means the user is in no groups, so
// reconciliation still runs and removes any stale memberships. Previously an
// empty claim short-circuited, silently retaining every prior team membership
// and SpiceDB tuple (TM-029).
func (s *GroupSyncer) SyncUserGroups(ctx context.Context, userID uuid.UUID, groups []string) error {
	if s.rebac == nil {
		return nil
	}

	// Get current team memberships from DB
	currentTeams, err := s.getUserTeams(ctx, userID)
	if err != nil {
		return fmt.Errorf("get user teams: %w", err)
	}

	currentSet := make(map[string]uuid.UUID)
	for _, t := range currentTeams {
		currentSet[t.keycloakGroup] = t.teamID
	}

	desiredSet := make(map[string]bool)
	for _, g := range groups {
		desiredSet[g] = true
	}

	// Add new memberships
	for _, group := range groups {
		if _, exists := currentSet[group]; exists {
			continue // already a member
		}

		teamID, err := s.upsertTeam(ctx, group)
		if err != nil {
			slog.Error("upsert team failed", "group", group, "error", err)
			continue
		}

		if err := s.addMembership(ctx, teamID, userID); err != nil {
			slog.Error("add membership failed", "group", group, "error", err)
			continue
		}

		// Write SpiceDB relationship
		if err := s.rebac.WriteRelationships(ctx, []rebac.RelationshipUpdate{
			{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "team",
				ResourceID:   teamID.String(),
				Relation:     "member",
				SubjectType:  "user",
				SubjectID:    userID.String(),
			},
		}); err != nil {
			slog.Error("write SpiceDB team relationship failed", "group", group, "error", err)
		}

		slog.Info("user added to team", "user_id", userID, "team", group)
	}

	// Remove stale memberships. Removal failures are the security-critical case
	// (they leave over-privilege), so track them and return an error to the
	// caller instead of silently succeeding (TM-029).
	var removalErrs []error
	for group, teamID := range currentSet {
		if desiredSet[group] {
			continue // still in group
		}

		if err := s.removeMembership(ctx, teamID, userID); err != nil {
			slog.Error("remove membership failed", "group", group, "error", err)
			removalErrs = append(removalErrs, fmt.Errorf("remove team %q: %w", group, err))
			continue
		}

		// Delete SpiceDB relationship
		if err := s.rebac.WriteRelationships(ctx, []rebac.RelationshipUpdate{
			{
				Operation:    rebac.RelationshipDelete,
				ResourceType: "team",
				ResourceID:   teamID.String(),
				Relation:     "member",
				SubjectType:  "user",
				SubjectID:    userID.String(),
			},
		}); err != nil {
			slog.Error("delete SpiceDB team relationship failed", "group", group, "error", err)
			removalErrs = append(removalErrs, fmt.Errorf("delete SpiceDB tuple for team %q: %w", group, err))
		}

		slog.Info("user removed from team", "user_id", userID, "team", group)
	}

	if len(removalErrs) > 0 {
		// Stale team membership may persist — surface so the caller can log/alert.
		return fmt.Errorf("group sync left %d stale membership(s): %w", len(removalErrs), errors.Join(removalErrs...))
	}

	return nil
}

type teamMembership struct {
	teamID        uuid.UUID
	keycloakGroup string
}

func (s *GroupSyncer) getUserTeams(ctx context.Context, userID uuid.UUID) ([]teamMembership, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.keycloak_group
		FROM teams t
		JOIN team_members tm ON t.id = tm.team_id
		WHERE tm.user_id = $1
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var teams []teamMembership
	for rows.Next() {
		var t teamMembership
		if err := rows.Scan(&t.teamID, &t.keycloakGroup); err != nil {
			return nil, err
		}
		teams = append(teams, t)
	}
	return teams, rows.Err()
}

func (s *GroupSyncer) upsertTeam(ctx context.Context, groupName string) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO teams (name, keycloak_group)
		VALUES ($1, $1)
		ON CONFLICT (keycloak_group) DO UPDATE SET name = EXCLUDED.name
		RETURNING id
	`, groupName).Scan(&id)
	return id, err
}

func (s *GroupSyncer) addMembership(ctx context.Context, teamID, userID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO team_members (team_id, user_id) VALUES ($1, $2)
		ON CONFLICT DO NOTHING
	`, teamID, userID)
	return err
}

func (s *GroupSyncer) removeMembership(ctx context.Context, teamID, userID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		DELETE FROM team_members WHERE team_id = $1 AND user_id = $2
	`, teamID, userID)
	return err
}
