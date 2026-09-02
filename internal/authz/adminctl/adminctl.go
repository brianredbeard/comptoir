// Package adminctl holds the testable core of the platform-admin operator CLI
// (cmd/platform-admin). It manages the ops-granted platform:system#admin@user
// authority out-of-band (TM-004): a privileged operator can grant, revoke, and
// list platform admins directly against SpiceDB, and every mutation is recorded
// to the audit log.
//
// The functions here take a rebac.Checker and an AuditFunc so tests can inject
// fakes; main() wires the real SpiceDB client and an AuditFunc backed by the
// audit store. This authority is the ops-managed half of the platform-admin
// permission (administer = admin + bootstrap_admin); the break-glass
// bootstrap_admin half is reconciled from config at startup and is NOT managed
// here.
package adminctl

import (
	"context"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/authz"
	"github.com/redhat/chatplatform/internal/rebac"
)

// Audit actions recorded for platform-admin mutations. Each mutation records a
// durable INTENT (*.attempt) BEFORE the ReBAC change, then either a success
// (bare action) or a best-effort failure (*.failed) afterwards, so an authority
// change is never silently unaudited.
const (
	ActionGrant  = "platform.admin.grant"
	ActionRevoke = "platform.admin.revoke"

	ActionGrantAttempt  = "platform.admin.grant.attempt"
	ActionGrantFailed   = "platform.admin.grant.failed"
	ActionRevokeAttempt = "platform.admin.revoke.attempt"
	ActionRevokeFailed  = "platform.admin.revoke.failed"
)

// AuditFunc records an audit event for a platform-admin mutation and returns an
// error if the event could not be durably persisted. resourceID is the platform
// singleton ID (PlatformSystemID); detail carries structured context such as the
// target user and the operation. Implementations must persist the row
// synchronously (or flush before process exit) so the audit trail survives a
// short-lived CLI. Grant/Revoke rely on the returned error to keep authority
// changes from running unaudited.
type AuditFunc func(action, resourceID string, detail map[string]any) error

// AdminEntry is a single relationship tuple on platform:system, describing one
// element of the effective platform-admin authority.
type AdminEntry struct {
	Relation    string // "admin" or "bootstrap_admin"
	SubjectType string // "user", "team", or "service_account"
	SubjectID   string
}

// Grant creates the ops-managed platform:system#admin@user:<uuid> tuple. The
// UUID is parsed and canonicalized (uuid.Parse then .String()) so the SpiceDB
// subject matches the canonical form runtime user subjects are written in; an
// invalid UUID returns an error and performs no ReBAC write and no audit.
//
// Audit is atomic-ish so authority changes are never silently unaudited: a
// durable intent event (platform.admin.grant.attempt) is written BEFORE the
// mutation — if that write fails, Grant aborts with no ReBAC change. On mutation
// failure a best-effort platform.admin.grant.failed event is recorded. On
// success platform.admin.grant is written, and if THAT post-audit fails Grant
// returns a hard error (the durable intent already records the attempt).
func Grant(ctx context.Context, checker rebac.Checker, audit AuditFunc, userUUID string) error {
	return mutate(ctx, checker, audit, userUUID, rebac.RelationshipCreate,
		ActionGrantAttempt, ActionGrant, ActionGrantFailed, "grant")
}

// Revoke deletes the ops-managed platform:system#admin@user:<uuid> tuple. Like
// Grant it canonicalizes the UUID (no ReBAC write and no audit on an invalid
// UUID) and applies the same durable-intent-then-outcome audit ordering:
// platform.admin.revoke.attempt before the mutation, then platform.admin.revoke
// on success or platform.admin.revoke.failed (best-effort) on failure.
func Revoke(ctx context.Context, checker rebac.Checker, audit AuditFunc, userUUID string) error {
	return mutate(ctx, checker, audit, userUUID, rebac.RelationshipDelete,
		ActionRevokeAttempt, ActionRevoke, ActionRevokeFailed, "revoke")
}

// mutate is the shared Grant/Revoke core. It enforces the audit ordering that
// keeps a platform-admin authority change from ever being silently unaudited:
//
//  1. Write the durable INTENT (attemptAction) BEFORE mutating. If it fails,
//     abort — no ReBAC write happens.
//  2. Perform the ReBAC WriteRelationships. If it fails, record failedAction
//     (best-effort) and return the ReBAC error.
//  3. On success, write successAction. If THIS post-audit fails, return a hard
//     error — the intent row already durably records that a change was attempted.
func mutate(ctx context.Context, checker rebac.Checker, audit AuditFunc, userUUID string,
	op rebac.RelationshipOp, attemptAction, successAction, failedAction, verb string) error {
	canonical, err := canonicalUUID(userUUID)
	if err != nil {
		return err
	}
	if checker == nil {
		return fmt.Errorf("%s: nil checker", verb)
	}

	detail := func() map[string]any {
		return map[string]any{
			"relation":     "admin",
			"subject_type": "user",
			"subject_id":   canonical,
		}
	}

	// (1) Durable intent BEFORE the mutation. Abort on failure — no ReBAC change.
	if audit != nil {
		if err := audit(attemptAction, authz.PlatformSystemID, detail()); err != nil {
			return fmt.Errorf("%s: write audit intent (aborted before mutation): %w", verb, err)
		}
	}

	// (2) ReBAC mutation.
	if err := checker.WriteRelationships(ctx, []rebac.RelationshipUpdate{{
		Operation:    op,
		ResourceType: authz.PlatformResourceType,
		ResourceID:   authz.PlatformSystemID,
		Relation:     "admin",
		SubjectType:  "user",
		SubjectID:    canonical,
	}}); err != nil {
		if audit != nil {
			d := detail()
			d["error"] = err.Error()
			// Best-effort: the intent row already records the attempt.
			_ = audit(failedAction, authz.PlatformSystemID, d)
		}
		return fmt.Errorf("%s: write relationship: %w", verb, err)
	}

	// (3) Success post-audit. Hard error on failure (intent already durable).
	if audit != nil {
		if err := audit(successAction, authz.PlatformSystemID, detail()); err != nil {
			return fmt.Errorf("%s: write success audit (authority change IS live; intent recorded): %w", verb, err)
		}
	}
	return nil
}

// List reads every relationship tuple on platform:system and returns the
// effective platform-admin authority: ops-granted admin subjects (user, team,
// or service_account) and break-glass bootstrap_admin users. It is read-only
// and records no audit event.
func List(ctx context.Context, checker rebac.Checker) ([]AdminEntry, error) {
	if checker == nil {
		return nil, fmt.Errorf("list: nil checker")
	}
	rels, err := checker.ReadRelationships(ctx, rebac.ReadRelationshipsRequest{
		ResourceType: authz.PlatformResourceType,
		ResourceID:   authz.PlatformSystemID,
	})
	if err != nil {
		return nil, fmt.Errorf("list: read relationships: %w", err)
	}
	entries := make([]AdminEntry, 0, len(rels))
	for _, r := range rels {
		if r.Relation != "admin" && r.Relation != "bootstrap_admin" {
			continue
		}
		entries = append(entries, AdminEntry{
			Relation:    r.Relation,
			SubjectType: r.SubjectType,
			SubjectID:   r.SubjectID,
		})
	}
	return entries, nil
}

// FormatList renders admin entries as human-readable lines grouped by relation:
// ops-granted "admin" (user, team, and service_account subjects) first, then
// break-glass "bootstrap_admin" (user). Entries within a group are sorted for
// stable output.
func FormatList(entries []AdminEntry) []string {
	admins := make([]AdminEntry, 0, len(entries))
	bootstrap := make([]AdminEntry, 0, len(entries))
	for _, e := range entries {
		switch e.Relation {
		case "admin":
			admins = append(admins, e)
		case "bootstrap_admin":
			bootstrap = append(bootstrap, e)
		}
	}
	sortEntries(admins)
	sortEntries(bootstrap)

	lines := []string{fmt.Sprintf("Platform admins for %s:%s", authz.PlatformResourceType, authz.PlatformSystemID)}
	lines = append(lines, "", "  admin (ops-granted):")
	if len(admins) == 0 {
		lines = append(lines, "    (none)")
	}
	for _, e := range admins {
		lines = append(lines, fmt.Sprintf("    %s:%s", e.SubjectType, e.SubjectID))
	}
	lines = append(lines, "", "  bootstrap_admin (break-glass):")
	if len(bootstrap) == 0 {
		lines = append(lines, "    (none)")
	}
	for _, e := range bootstrap {
		lines = append(lines, fmt.Sprintf("    %s:%s", e.SubjectType, e.SubjectID))
	}
	return lines
}

func sortEntries(e []AdminEntry) {
	sort.Slice(e, func(i, j int) bool {
		if e[i].SubjectType != e[j].SubjectType {
			return e[i].SubjectType < e[j].SubjectType
		}
		return e[i].SubjectID < e[j].SubjectID
	})
}

// canonicalUUID parses and canonicalizes a user UUID. uuid.Parse accepts
// non-canonical inputs (uppercase, braced, URN, compact); .String() normalizes
// to the lowercase hyphenated form so the SpiceDB subject matches runtime user
// subjects.
func canonicalUUID(raw string) (string, error) {
	parsed, err := uuid.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid user UUID %q: %w", raw, err)
	}
	return parsed.String(), nil
}
