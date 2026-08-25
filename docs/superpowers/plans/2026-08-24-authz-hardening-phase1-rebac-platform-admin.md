# Authz Hardening Phase 1: ReBAC Platform-Admin Foundation — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make platform-admin authority a first-class ReBAC relation (`platform:system#administer`), seeded from the `platform-admins` team plus break-glass config, exposed via one shared `authz.RequirePlatformAdmin` primitive.

**Architecture:** Add a `platform` SpiceDB definition with `admin` (group/workflow) and `bootstrap_admin` (config-only) relations. A startup reconciler ensures the `platform-admins` team's `admin` tuple and reconciles break-glass `bootstrap_admin@user` tuples (write missing, delete removed). A new `authz.RequirePlatformAdmin(ctx, checker)` is the shared runtime primitive. This phase adds tested building blocks; wiring admin *routes* to the primitive happens in Phase 2 (the dispatcher/registry).

**Tech Stack:** Go 1.26, SpiceDB (Authzed), pgx/pgxpool, chi, testify, pgxmock.

**Spec:** `docs/superpowers/specs/2026-08-24-authz-hardening-tm004-tm027-design.md` (Component A + the `RequirePlatformAdmin` part of Component B).

## Global Constraints

- Go 1.26 toolchain; run `gofmt -w` on every changed file before committing (repo is gofmt-clean).
- Every task ends green: `go build ./...`, `go vet ./...`, `go test ./...` (0 failures).
- SpiceDB schema is applied **out-of-band** (ops in prod; the dev stack loads `deploy/dev/spicedb/schema.zed`). Code never calls `WriteSchema`.
- Fail-closed: a nil checker, a check error, or a denied check must all deny.
- Commit messages end with the trailer: `Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>`.
- Work on branch `security/threat-model-batch-1` (current); do not push.

---

## File Structure

- `deploy/dev/spicedb/schema.zed` — **modify**: add the `platform` definition.
- `internal/platform/config/config.go` — **modify**: add `BootstrapAdmins []string` field + load from `CHATPLATFORM_BOOTSTRAP_ADMINS`.
- `internal/platform/config/config_test.go` — **modify**: test the new env parsing.
- `internal/authz/platform_admin.go` — **create**: `RequirePlatformAdmin` + platform object constants.
- `internal/authz/platform_admin_test.go` — **create**: primitive unit tests.
- `internal/authz/platform_bootstrap.go` — **create**: `EnsurePlatformAdmins` reconciler + minimal pool interface.
- `internal/authz/platform_bootstrap_test.go` — **create**: reconciler unit tests (fake checker + pgxmock).
- `cmd/server/main.go` — **modify**: call `EnsurePlatformAdmins` at startup next to `EnsureGatewayTuples`.

---

## Task 1: Platform schema definition + `BootstrapAdmins` config

**Files:**
- Modify: `deploy/dev/spicedb/schema.zed`
- Modify: `internal/platform/config/config.go`
- Test: `internal/platform/config/config_test.go`

**Interfaces:**
- Consumes: existing `parseCommaSeparated` (config.go), existing `Config` struct.
- Produces: `Config.BootstrapAdmins []string`; SpiceDB `platform` definition with `admin`, `bootstrap_admin`, and `permission administer = admin + bootstrap_admin`.

- [ ] **Step 1: Add the `platform` definition to the schema**

Append to `deploy/dev/spicedb/schema.zed`:

```zed
definition platform {
    relation admin: user | service_account | team#member  // group/workflow-managed
    relation bootstrap_admin: user                          // config-managed only
    permission administer = admin + bootstrap_admin
}
```

- [ ] **Step 2: Write the failing config test**

Add to `internal/platform/config/config_test.go`:

```go
func TestBootstrapAdmins(t *testing.T) {
	t.Run("parses comma-separated UUIDs", func(t *testing.T) {
		os.Clearenv()
		os.Setenv("CHATPLATFORM_BOOTSTRAP_ADMINS", "11111111-1111-1111-1111-111111111111, 22222222-2222-2222-2222-222222222222")
		defer os.Unsetenv("CHATPLATFORM_BOOTSTRAP_ADMINS")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, []string{
			"11111111-1111-1111-1111-111111111111",
			"22222222-2222-2222-2222-222222222222",
		}, cfg.BootstrapAdmins)
	})

	t.Run("defaults to empty", func(t *testing.T) {
		os.Clearenv()
		cfg, err := Load()
		require.NoError(t, err)
		assert.Empty(t, cfg.BootstrapAdmins)
	})
}
```

- [ ] **Step 3: Run the test to verify it fails**

Run: `go test ./internal/platform/config/ -run TestBootstrapAdmins -v`
Expected: FAIL — `cfg.BootstrapAdmins` undefined (build error).

- [ ] **Step 4: Add the field and loader**

In `internal/platform/config/config.go`, add to the `Config` struct (next to `ProviderAllowedHosts`):

```go
	BootstrapAdmins []string // user UUIDs granted platform:system#bootstrap_admin (CHATPLATFORM_BOOTSTRAP_ADMINS) — TM-004 break-glass
```

In `Load()`'s struct literal (next to `ProviderAllowedHosts`):

```go
		BootstrapAdmins: parseCommaSeparated(os.Getenv("CHATPLATFORM_BOOTSTRAP_ADMINS")),
```

- [ ] **Step 5: Run the test to verify it passes**

Run: `gofmt -w internal/platform/config/config.go internal/platform/config/config_test.go && go test ./internal/platform/config/ -run TestBootstrapAdmins -v`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add deploy/dev/spicedb/schema.zed internal/platform/config/config.go internal/platform/config/config_test.go
git commit -m "feat(authz): add platform ReBAC definition and BootstrapAdmins config (TM-004)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>"
```

---

## Task 2: `RequirePlatformAdmin` primitive

**Files:**
- Create: `internal/authz/platform_admin.go`
- Test: `internal/authz/platform_admin_test.go`

**Interfaces:**
- Consumes: `auth.PrincipalFromContext(ctx) *auth.PrincipalContext`, `authz.MapPrincipalToSubject(principal) (string, string)`, `rebac.Checker.Check(ctx, rebac.CheckRequest) (bool, error)`.
- Produces:
  - `authz.PlatformResourceType = "platform"`, `authz.PlatformSystemID = "system"`, `authz.PermAdminister = "administer"` (string consts).
  - `authz.RequirePlatformAdmin(ctx context.Context, checker rebac.Checker) error` — nil iff the context principal has `platform:system#administer`; fail-closed otherwise.

- [ ] **Step 1: Write the failing test**

Create `internal/authz/platform_admin_test.go`:

```go
package authz

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeChecker is a minimal rebac.Checker for authz unit tests.
type fakeChecker struct {
	allow   bool
	err     error
	gotReq  rebac.CheckRequest
	called  bool
}

func (f *fakeChecker) Check(_ context.Context, req rebac.CheckRequest) (bool, error) {
	f.called = true
	f.gotReq = req
	return f.allow, f.err
}
func (f *fakeChecker) CheckBulk(context.Context, []rebac.CheckRequest) ([]bool, error) {
	return nil, nil
}
func (f *fakeChecker) LookupResources(context.Context, rebac.LookupRequest) (*rebac.LookupResult, error) {
	return nil, nil
}
func (f *fakeChecker) LookupSubjects(context.Context, rebac.LookupRequest) ([]string, error) {
	return nil, nil
}
func (f *fakeChecker) WriteRelationships(context.Context, []rebac.RelationshipUpdate) error {
	return nil
}
func (f *fakeChecker) ReadRelationships(context.Context, rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return nil, nil
}

func adminCtx(t *testing.T) context.Context {
	t.Helper()
	id := uuid.New()
	return auth.ContextWithPrincipal(context.Background(), &auth.PrincipalContext{
		PrincipalType: auth.PrincipalUser,
		UserID:        &id,
		PrincipalID:   id.String(),
	})
}

func TestRequirePlatformAdmin(t *testing.T) {
	t.Run("allows when checker returns true", func(t *testing.T) {
		fc := &fakeChecker{allow: true}
		err := RequirePlatformAdmin(adminCtx(t), fc)
		require.NoError(t, err)
		assert.Equal(t, PlatformResourceType, fc.gotReq.ResourceType)
		assert.Equal(t, PlatformSystemID, fc.gotReq.ResourceID)
		assert.Equal(t, PermAdminister, fc.gotReq.Permission)
	})

	t.Run("denies when checker returns false", func(t *testing.T) {
		err := RequirePlatformAdmin(adminCtx(t), &fakeChecker{allow: false})
		require.Error(t, err)
	})

	t.Run("fails closed on checker error", func(t *testing.T) {
		err := RequirePlatformAdmin(adminCtx(t), &fakeChecker{err: errors.New("spicedb down")})
		require.Error(t, err)
	})

	t.Run("fails closed on nil checker", func(t *testing.T) {
		require.Error(t, RequirePlatformAdmin(adminCtx(t), nil))
	})

	t.Run("fails closed with no principal", func(t *testing.T) {
		require.Error(t, RequirePlatformAdmin(context.Background(), &fakeChecker{allow: true}))
	})
}
```

- [ ] **Step 2: Verify the exact helper names before implementing**

Run: `grep -n "func ContextWithPrincipal\|func PrincipalFromContext" internal/auth/*.go`
Expected: both exist. If `ContextWithPrincipal` has a different name (e.g. `WithPrincipal`), use that name in the test's `adminCtx` helper and note it. Do not invent a name.

- [ ] **Step 3: Run the test to verify it fails**

Run: `go test ./internal/authz/ -run TestRequirePlatformAdmin -v`
Expected: FAIL — `RequirePlatformAdmin` / consts undefined.

- [ ] **Step 4: Write the implementation**

Create `internal/authz/platform_admin.go`:

```go
package authz

import (
	"context"
	"fmt"

	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
)

// Platform object coordinates for the singleton platform-admin resource (TM-004).
const (
	PlatformResourceType = "platform"
	PlatformSystemID     = "system"
	PermAdminister       = "administer"
)

// RequirePlatformAdmin returns nil iff the principal in context holds
// platform:system#administer. It is the single shared primitive for platform-admin
// authorization (used by the route dispatcher in Phase 2 and by non-HTTP callers).
// Fail-closed: nil principal, nil checker, check error, or a denied check all deny.
func RequirePlatformAdmin(ctx context.Context, checker rebac.Checker) error {
	principal := auth.PrincipalFromContext(ctx)
	if principal == nil {
		return fmt.Errorf("no principal in context")
	}
	if checker == nil {
		return fmt.Errorf("authorization unavailable")
	}
	subjectType, subjectID := MapPrincipalToSubject(principal)
	allowed, err := checker.Check(ctx, rebac.CheckRequest{
		ResourceType: PlatformResourceType,
		ResourceID:   PlatformSystemID,
		Permission:   PermAdminister,
		SubjectType:  subjectType,
		SubjectID:    subjectID,
	})
	if err != nil {
		return fmt.Errorf("platform admin check failed: %w", err)
	}
	if !allowed {
		return fmt.Errorf("platform admin required")
	}
	return nil
}
```

- [ ] **Step 5: Run the test to verify it passes**

Run: `gofmt -w internal/authz/ && go test ./internal/authz/ -run TestRequirePlatformAdmin -v`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/authz/platform_admin.go internal/authz/platform_admin_test.go
git commit -m "feat(authz): add RequirePlatformAdmin ReBAC primitive (TM-004)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>"
```

---

## Task 3: `EnsurePlatformAdmins` bootstrap reconciler

**Files:**
- Create: `internal/authz/platform_bootstrap.go`
- Test: `internal/authz/platform_bootstrap_test.go`

**Interfaces:**
- Consumes: `rebac.Checker` (`ReadRelationships`, `WriteRelationships`), a minimal DB row querier.
- Produces: `authz.EnsurePlatformAdmins(ctx context.Context, checker rebac.Checker, pool authz.RowQuerier, bootstrapAdmins []string) error`, and `type RowQuerier interface { QueryRow(ctx, sql, args...) pgx.Row }`.

Behavior:
1. Upsert the `platform-admins` team, get its id, and touch `platform:system#admin@team:<id>#member`.
2. Reconcile break-glass: read existing `platform:system` tuples, keep `relation=bootstrap_admin, subject_type=user`; create tuples for valid config UUIDs not present; delete present tuples not in config. Invalid (non-UUID) config entries are logged and skipped.

- [ ] **Step 1: Write the failing test**

Create `internal/authz/platform_bootstrap_test.go`:

```go
package authz

import (
	"context"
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
			Relation: "admin", SubjectType: "team", SubjectID: teamID.String() + "#member",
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
	})
}
```

- [ ] **Step 2: Confirm the team-member subject encoding before implementing**

Run: `grep -rn "#member\|SubjectID:.*member\|team.*member" internal/auth/groupsync.go internal/rebac/*.go`
Expected: confirm how a `team#member` subject is written. In `groupsync.go` the team membership tuple is `team:<id>#member@user` (resource=team). Here we need the **subject** side `@team:<id>#member`, i.e. `SubjectType="team"`, `SubjectID="<id>#member"`. If the rebac client expects the subject relation encoded differently (e.g. a separate `SubjectRelation` field), adapt the write and the test's expected tuple accordingly. Verify against `internal/rebac/types.go` and the client's write path; do not guess.

- [ ] **Step 3: Run the test to verify it fails**

Run: `go test ./internal/authz/ -run TestEnsurePlatformAdmins -v`
Expected: FAIL — `EnsurePlatformAdmins` / `RowQuerier` undefined.

- [ ] **Step 4: Write the implementation**

Create `internal/authz/platform_bootstrap.go`:

```go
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

const platformAdminsGroup = "platform-admins"

// EnsurePlatformAdmins reconciles platform-admin ReBAC tuples at startup (TM-004):
//   - ensures the platform-admins team exists and touches
//     platform:system#admin@team:<id>#member (group-derived admin);
//   - reconciles break-glass platform:system#bootstrap_admin@user:<uuid> tuples to
//     exactly the CHATPLATFORM_BOOTSTRAP_ADMINS set (create missing, delete removed).
//
// Invalid (non-UUID) config entries are logged and skipped. Reconciliation touches
// ONLY the bootstrap_admin relation; admin grants from other workflows are left
// alone.
func EnsurePlatformAdmins(ctx context.Context, checker rebac.Checker, pool RowQuerier, bootstrapAdmins []string) error {
	if checker == nil || pool == nil {
		return fmt.Errorf("platform-admin bootstrap requires checker and pool")
	}

	// 1. Group-derived admin via the platform-admins team.
	var teamID uuid.UUID
	err := pool.QueryRow(ctx, `
		INSERT INTO teams (name, keycloak_group)
		VALUES ($1, $1)
		ON CONFLICT (keycloak_group) DO UPDATE SET name = EXCLUDED.name
		RETURNING id
	`, platformAdminsGroup).Scan(&teamID)
	if err != nil {
		return fmt.Errorf("ensure platform-admins team: %w", err)
	}
	if err := checker.WriteRelationships(ctx, []rebac.RelationshipUpdate{{
		Operation:    rebac.RelationshipCreate,
		ResourceType: PlatformResourceType,
		ResourceID:   PlatformSystemID,
		Relation:     "admin",
		SubjectType:  "team",
		SubjectID:    teamID.String() + "#member",
	}}); err != nil {
		return fmt.Errorf("touch platform admin team tuple: %w", err)
	}

	// 2. Reconcile break-glass bootstrap_admin@user tuples.
	desired := make(map[string]bool)
	for _, raw := range bootstrapAdmins {
		if _, perr := uuid.Parse(raw); perr != nil {
			slog.Warn("ignoring invalid CHATPLATFORM_BOOTSTRAP_ADMINS entry (not a UUID)", "value", raw)
			continue
		}
		desired[raw] = true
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
```

- [ ] **Step 5: Run the test to verify it passes**

Run: `gofmt -w internal/authz/ && go test ./internal/authz/ -run TestEnsurePlatformAdmins -v`
Expected: PASS. If Step 2 revealed a different `team#member` subject encoding, the implementation's `SubjectID` and the test's expected tuple must both use it.

- [ ] **Step 6: Commit**

```bash
git add internal/authz/platform_bootstrap.go internal/authz/platform_bootstrap_test.go
git commit -m "feat(authz): reconcile platform-admin ReBAC tuples at startup (TM-004)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>"
```

---

## Task 4: Wire `EnsurePlatformAdmins` into startup

**Files:**
- Modify: `cmd/server/main.go` (near the `EnsureGatewayTuples` call, ~`cmd/server/main.go:535`)

**Interfaces:**
- Consumes: `authz.EnsurePlatformAdmins`, `rt.AuthzChecker` (a `rebac.Checker`), `rt.DB.Pool.Pool` (`*pgxpool.Pool`, satisfies `authz.RowQuerier`), `cfg.BootstrapAdmins`.
- Produces: platform-admin tuples reconciled on every boot (STANDARD/SCALED with a DB pool + checker).

- [ ] **Step 1: Read the existing bootstrap call site**

Run: `sed -n '530,540p' cmd/server/main.go`
Expected: shows the `if rt.AuthzChecker != nil && rt.DB.Pool != nil { EnsureGatewayTuples(...) }` block. Confirm `authz` is imported (add `"github.com/redhat/chatplatform/internal/authz"` to the import block if not already present).

- [ ] **Step 2: Add the reconciler call**

Immediately after the existing `EnsureGatewayTuples` block in `run()`:

```go
		// Reconcile platform-admin ReBAC tuples (group-derived + break-glass) so
		// admin authority has an authoritative ReBAC source (TM-004).
		if rt.AuthzChecker != nil && rt.DB.Pool != nil {
			if err := authz.EnsurePlatformAdmins(ctx, rt.AuthzChecker, rt.DB.Pool.Pool, cfg.BootstrapAdmins); err != nil {
				slog.Error("failed to reconcile platform admins — platform-admin authz may be incomplete", "error", err)
			}
		}
```

(Non-fatal like the neighboring gateway-tuple bootstrap: a reconcile error logs but does not abort startup; missing tuples fail closed at check time.)

- [ ] **Step 3: Build and vet**

Run: `gofmt -w cmd/server/main.go && go build ./... && go vet ./...`
Expected: clean. If `authz` was unimported, the build error names it — add the import and re-run.

- [ ] **Step 4: Full test suite**

Run: `go test ./... 2>&1 | grep -E '^(FAIL|ok)' | grep -c '^FAIL'`
Expected: `0`.

- [ ] **Step 5: Commit**

```bash
git add cmd/server/main.go
git commit -m "feat(authz): reconcile platform admins at startup wiring (TM-004)

Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>"
```

---

## Self-Review (completed by plan author)

- **Spec coverage:** Component A (schema `platform` w/ `admin`+`bootstrap_admin`, `administer` permission, team-derived + break-glass seeding, reconciliation that deletes removed break-glass, invalid-UUID handling, IdP-independence-is-authorization-only) → Tasks 1, 3, 4. The `RequirePlatformAdmin` primitive from Component B → Task 2. Route migration / `AdminOnly` removal is **explicitly Phase 2** (needs the dispatcher/registry) and is out of scope here.
- **Deferred to later phases (noted so they aren't lost):** dispatcher + registry + manifest + route migration (Phase 2 = Components C, D, and the rest of B); step-up (Phase 3 = Component E).
- **Placeholder scan:** none — every step has concrete schema/Go/commands. Two steps (2.2, 3.2) are *verification* steps that pin exact upstream names (`ContextWithPrincipal`, `team#member` subject encoding) before coding, because those are the two places the surrounding code could differ from assumption; they instruct the implementer to use the real name, not invent one.
- **Type consistency:** `RequirePlatformAdmin(ctx, rebac.Checker) error`, `EnsurePlatformAdmins(ctx, rebac.Checker, RowQuerier, []string) error`, consts `PlatformResourceType`/`PlatformSystemID`/`PermAdminister`, and `Config.BootstrapAdmins []string` are used identically across tasks and the wiring.
