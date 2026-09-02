package authz

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redhat/chatplatform/internal/rebac"
)

// RowQuerier is the minimal DB surface EnsurePlatformAdmins needs (satisfied by
// *pgxpool.Pool and pgxmock).
type RowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// EnsurePlatformAdmins reconciles platform-admin ReBAC tuples at startup (TM-004).
//
// Platform admin is granted out-of-band, never via a Keycloak group claim:
//   - break-glass platform:system#bootstrap_admin@user:<uuid> from
//     CHATPLATFORM_BOOTSTRAP_ADMINS (reconciled here to exactly that set), and
//   - ops-granted platform:system#admin@user:<uuid> tuples (managed elsewhere).
//
// A Keycloak group no longer confers platform admin. Earlier builds wrote a
// group-derived platform:system#admin@team:<id>#member tuple; this function
// reconciles those away on every startup (idempotent). That admin@team form was
// the ONLY place such tuples were created, so deleting them deterministically
// strips group-derived platform admin from upgraded deployments.
//
// Invalid (non-UUID) config entries are logged and skipped. Reconciliation touches
// ONLY the bootstrap_admin relation and the group-derived admin@team tuples;
// ops-granted admin@user tuples are left alone.
func EnsurePlatformAdmins(ctx context.Context, checker rebac.Checker, pool RowQuerier, bootstrapAdmins []string) error {
	if checker == nil || pool == nil {
		return fmt.Errorf("platform-admin bootstrap requires checker and pool")
	}

	// Reconcile break-glass bootstrap_admin@user tuples and strip any legacy
	// group-derived admin@team tuples.
	desired := make(map[string]bool)
	for _, raw := range bootstrapAdmins {
		parsed, perr := uuid.Parse(raw)
		if perr != nil {
			slog.Warn("ignoring invalid CHATPLATFORM_BOOTSTRAP_ADMINS entry (not a UUID)", "value", raw)
			continue
		}
		// Store the canonical form: uuid.Parse accepts non-canonical inputs
		// (uppercase, braced, URN, compact), but runtime user subjects are
		// canonicalized via UserID.String(), so a non-canonical grant would target
		// a different SpiceDB subject and never authorize the intended admin.
		desired[parsed.String()] = true
	}

	existing, err := checker.ReadRelationships(ctx, rebac.ReadRelationshipsRequest{
		ResourceType: PlatformResourceType,
		ResourceID:   PlatformSystemID,
	})
	if err != nil {
		return fmt.Errorf("read platform relationships: %w", err)
	}

	present := make(map[string]bool)
	var updates []rebac.RelationshipUpdate
	for _, rel := range existing {
		// Strip legacy group-derived platform admin: admin@team tuples were only
		// ever created with the "member" subject relation, so delete them by that
		// exact form. Never touch ops-granted admin@user tuples.
		if rel.Relation == "admin" && rel.SubjectType == "team" {
			updates = append(updates, rebac.RelationshipUpdate{
				Operation: rebac.RelationshipDelete, ResourceType: PlatformResourceType,
				ResourceID: PlatformSystemID, Relation: "admin",
				SubjectType: "team", SubjectID: rel.SubjectID, SubjectRelation: "member",
			})
			continue
		}
		if rel.Relation != "bootstrap_admin" || rel.SubjectType != "user" {
			continue
		}
		present[rel.SubjectID] = true
		if !desired[rel.SubjectID] {
			updates = append(updates, rebac.RelationshipUpdate{
				Operation: rebac.RelationshipDelete, ResourceType: PlatformResourceType,
				ResourceID: PlatformSystemID, Relation: "bootstrap_admin",
				SubjectType: "user", SubjectID: rel.SubjectID,
			})
		}
	}
	for id := range desired {
		if !present[id] {
			updates = append(updates, rebac.RelationshipUpdate{
				Operation: rebac.RelationshipCreate, ResourceType: PlatformResourceType,
				ResourceID: PlatformSystemID, Relation: "bootstrap_admin",
				SubjectType: "user", SubjectID: id,
			})
		}
	}
	if len(updates) > 0 {
		if err := checker.WriteRelationships(ctx, updates); err != nil {
			return fmt.Errorf("reconcile bootstrap admins: %w", err)
		}
	}
	return nil
}
