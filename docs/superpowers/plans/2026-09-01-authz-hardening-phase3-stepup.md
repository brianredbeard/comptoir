# Authorization Hardening Phase 3: Step-Up Authentication (Component E) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Require a fresh, session-authenticated human re-authentication ("step-up") before sensitive platform-admin mutations, enforced by the pre-handler dispatcher via the `Policy.StepUp` flags already declared in the route policy table.

**Architecture:** OIDC `auth_time`/`acr` are captured at login into `SessionData`; the auth middleware exposes an immutable `StepUpSession` (no OAuth token) in request context. The dispatcher, for a `StepUp` policy, denies non-session-human principals (`403 STEP_UP_UNSUPPORTED`) and stale sessions (`401 STEP_UP_REQUIRED` + `step_up_url`). A new `GET /api/v1/auth/step-up` initiates an OIDC re-auth (`max_age=0`+`prompt=login`) bound to the session id and expected subject via a single-use `StepUpStore`; the OIDC callback distinguishes login vs step-up and, on step-up, atomically consumes the state and refreshes the session's freshness only when the fresh identity matches.

**Tech Stack:** Go, chi, pgx/pgxpool (+ pgxmock for tests), coreos/go-oidc, golang.org/x/oauth2, SpiceDB (unchanged here), testify.

**Spec:** `docs/superpowers/specs/2026-08-24-authz-hardening-tm004-tm027-design.md` (rev 7), Component E and the Route policy table.

## Global Constraints

- Go 1.26 modular monolith. Run `gofmt -w`, `go build ./...`, `go vet ./...`, `go test ./...` green before each commit.
- Fail closed: a zero/absent `AuthTime`, a nil `StepUpStore`, an unparseable state, or any store error is a denial, never an allow.
- The SpiceDB schema is applied out-of-band; this phase does not call `WriteSchema` and adds no ReBAC relations.
- `SessionData` (and its OAuth token) must never be placed in request context — only the immutable `StepUpSession{ID,UserSub,Acr,AuthTime}` value.
- The route policy table (`cmd/server/routepolicies.go`) is the single source of truth; `TestRoutePolicies_Manifest` must stay green (every mounted route classified).
- Commit trailer: `Co-Authored-By: Claude Opus 4.8 (1M context) <noreply@anthropic.com>`.
- Nothing is pushed. Branch: `security/authz-hardening-phase3-stepup` (already created off `security/authz-hardening-phase2b2`).
- Sensitive routes are defined EXACTLY by the `StepUp: true` entries already in the policy table (providers create/update/delete, provider test, model pricing update, user delete, system config write, gateway-key mint, mcp allowed-hosts write). Do not add/remove `StepUp` flags in this phase.

## File Structure

- `internal/auth/oidc.go` — add `AuthTime int64` + `Acr string` to `OIDCClaims`.
- `internal/auth/session.go` — add `AuthTime time.Time` + `Acr string` to `SessionData`.
- `internal/auth/stepup_context.go` (new) — `StepUpSession` value + context accessors.
- `internal/auth/middleware.go` — inject `StepUpSession` for session principals.
- `internal/auth/stepup_store.go` (new) — `StepUpStore` interface + `MemoryStepUpStore`.
- `internal/auth/stepup_store_postgres.go` (new) — `PostgresStepUpStore` (single-transaction `Complete`).
- `internal/auth/stepup_handler.go` (new) — `HandleStepUp` initiation + `return_to` validation; `RegisterStepUpRoutes`.
- `internal/auth/handler.go` — callback dispatch (login vs step-up); populate `SessionData.AuthTime/Acr` at login.
- `internal/platform/db/migrations/000055_step_up_states.{up,down}.sql` (new).
- `internal/platform/config/config.go` — `AdminStepUpMaxAge time.Duration` (`CHATPLATFORM_ADMIN_STEPUP_MAX_AGE`, default 5m).
- `internal/authz/routeauthz/policy.go` — `Denial.Detail map[string]string`.
- `internal/authz/routeauthz/stepup.go` (new) — `RequireStepUp`.
- `internal/authz/routeauthz/dispatcher.go` — enforce step-up for `Policy.StepUp`; `Config.StepUpMaxAge`; default renderer merges `Detail`.
- `cmd/server/routepolicies.go` — add `GET /api/v1/auth/step-up` (Authenticated).
- `cmd/server/main.go` — build `StepUpStore`, wire into auth Handler + dispatcher Config.

---

## Task 1: Capture OIDC auth freshness into the session

**Files:**
- Modify: `internal/auth/oidc.go` (OIDCClaims), `internal/auth/session.go` (SessionData)
- Modify: `internal/auth/handler.go:170-177` (populate at login)
- Test: `internal/auth/session_test.go` (or existing session test file)

**Interfaces:**
- Produces: `OIDCClaims.AuthTime int64`, `OIDCClaims.Acr string`; `SessionData.AuthTime time.Time`, `SessionData.Acr string`.

- [ ] **Step 1: Write the failing test** in `internal/auth/session_test.go`:

```go
func TestSessionData_AuthFreshnessRoundTrips(t *testing.T) {
	orig := &SessionData{
		UserSub:  "sub-1",
		AuthTime: time.Date(2026, 9, 1, 12, 0, 0, 123456789, time.UTC),
		Acr:      "1",
	}
	b, err := json.Marshal(orig)
	require.NoError(t, err)
	var back SessionData
	require.NoError(t, json.Unmarshal(b, &back))
	assert.True(t, orig.AuthTime.Equal(back.AuthTime), "AuthTime (RFC3339Nano/tz) must survive JSON round-trip")
	assert.Equal(t, "1", back.Acr)
}
```

- [ ] **Step 2: Run it — expect FAIL** (`AuthTime`/`Acr` undefined): `go test ./internal/auth/ -run TestSessionData_AuthFreshnessRoundTrips`

- [ ] **Step 3: Add the fields.** In `internal/auth/oidc.go` `OIDCClaims`:

```go
	AuthTime    int64    `json:"auth_time"` // OIDC auth_time (unix seconds) — step-up freshness
	Acr         string   `json:"acr"`       // authentication context class ref
```

In `internal/auth/session.go` `SessionData` (after `CreatedAt`):

```go
	AuthTime    time.Time // last fresh authentication (from OIDC auth_time) — step-up
	Acr         string    // authentication context class ref
```

- [ ] **Step 4: Populate at login.** In `internal/auth/handler.go` where `sessionData := &SessionData{...}` is built (around line 171), add:

```go
		AuthTime:    claimsAuthTime(claims.AuthTime),
		Acr:         claims.Acr,
```

Add a small helper in `handler.go` (fail-open to now only for the LOGIN path, where the user just authenticated interactively):

```go
// claimsAuthTime converts an OIDC auth_time (unix seconds) to time.Time. A
// missing/zero auth_time at interactive login falls back to now (the user just
// authenticated); step-up enforcement separately fails closed on a zero AuthTime.
func claimsAuthTime(unix int64) time.Time {
	if unix <= 0 {
		return time.Now()
	}
	return time.Unix(unix, 0)
}
```

- [ ] **Step 5: Run tests — expect PASS**: `go test ./internal/auth/ -run TestSessionData_AuthFreshnessRoundTrips`

- [ ] **Step 6: Commit** `feat(auth): capture OIDC auth_time/acr into the session (TM-004 step-up)`

---

## Task 2: Expose an immutable StepUpSession in request context

**Files:**
- Create: `internal/auth/stepup_context.go`
- Modify: `internal/auth/middleware.go` (session branch only)
- Test: `internal/auth/stepup_context_test.go`

**Interfaces:**
- Consumes: `SessionData.AuthTime/Acr` (Task 1), the session-branch `sessionID` local in `Middleware`.
- Produces: `type StepUpSession struct { ID, UserSub, Acr string; AuthTime time.Time }`; `WithStepUpSession(ctx, *StepUpSession) context.Context`; `StepUpSessionFromContext(ctx) *StepUpSession` (nil if none).

- [ ] **Step 1: Write the failing test** `internal/auth/stepup_context_test.go`:

```go
func TestStepUpSessionContext(t *testing.T) {
	assert.Nil(t, StepUpSessionFromContext(context.Background()))
	su := &StepUpSession{ID: "sid", UserSub: "sub", AuthTime: time.Unix(1000, 0), Acr: "1"}
	ctx := WithStepUpSession(context.Background(), su)
	got := StepUpSessionFromContext(ctx)
	require.NotNil(t, got)
	assert.Equal(t, "sid", got.ID)
	assert.Equal(t, "sub", got.UserSub)
	assert.Equal(t, int64(1000), got.AuthTime.Unix())
}
```

- [ ] **Step 2: Run it — expect FAIL** (undefined): `go test ./internal/auth/ -run TestStepUpSessionContext`

- [ ] **Step 3: Implement** `internal/auth/stepup_context.go`:

```go
package auth

import (
	"context"
	"time"
)

// StepUpSession is the immutable, token-free view of a session's authentication
// freshness placed in request context for session principals. It deliberately
// excludes the OAuth token and any mutable session object.
type StepUpSession struct {
	ID       string
	UserSub  string
	Acr      string
	AuthTime time.Time
}

type stepUpCtxKey struct{}

func WithStepUpSession(ctx context.Context, s *StepUpSession) context.Context {
	return context.WithValue(ctx, stepUpCtxKey{}, s)
}

func StepUpSessionFromContext(ctx context.Context) *StepUpSession {
	s, _ := ctx.Value(stepUpCtxKey{}).(*StepUpSession)
	return s
}
```

- [ ] **Step 4: Inject in middleware.** In `internal/auth/middleware.go`, inside the session branch (after `ctx = WithUser(ctx, user)`, before `next.ServeHTTP`), add:

```go
					ctx = WithStepUpSession(ctx, &StepUpSession{
						ID:       sessionID,
						UserSub:  session.UserSub,
						Acr:      session.Acr,
						AuthTime: session.AuthTime,
					})
```

(Only the session branch sets this; PAT/bearer/gateway-key branches must NOT — their absence of a StepUpSession is how the dispatcher denies step-up for non-human principals.)

- [ ] **Step 5: Add a middleware test** in `internal/auth/middleware_test.go` (follow existing patterns there): a request with a valid session cookie results in a non-nil `StepUpSessionFromContext` in the downstream handler with the session's `UserSub`; a PAT-authenticated request results in a nil `StepUpSessionFromContext`. If the existing middleware test harness is heavy, assert at least the session case.

- [ ] **Step 6: Run tests — expect PASS**: `go test ./internal/auth/ -run 'TestStepUpSessionContext|Middleware'`

- [ ] **Step 7: Commit** `feat(auth): expose immutable StepUpSession in request context (TM-004 step-up)`

---

## Task 3: step_up_states migration + StepUpStore interface + memory store

**Files:**
- Create: `internal/platform/db/migrations/000055_step_up_states.up.sql`, `...down.sql`
- Create: `internal/auth/stepup_store.go`
- Test: `internal/auth/stepup_store_test.go`

**Interfaces:**
- Produces:
```go
type StepUpStore interface {
	Begin(ctx context.Context, state, sessionID, expectedSub, returnTo string, ttl time.Duration) error
	Complete(ctx context.Context, state, freshSub string, authTime time.Time, acr string) (returnTo string, err error)
}
```
- `NewMemoryStepUpStore(sessions SessionStoreInterface) *MemoryStepUpStore` (Complete refreshes the session via the store).

- [ ] **Step 1: Write the migration.** `000055_step_up_states.up.sql`:

```sql
CREATE TABLE IF NOT EXISTS step_up_states (
    state        TEXT PRIMARY KEY,
    session_id   TEXT NOT NULL,
    expected_sub TEXT NOT NULL,
    return_to    TEXT NOT NULL DEFAULT '/',
    expires_at   TIMESTAMPTZ NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_step_up_states_expires_at ON step_up_states (expires_at);
```

`000055_step_up_states.down.sql`:

```sql
DROP TABLE IF EXISTS step_up_states;
```

- [ ] **Step 2: Write failing tests** `internal/auth/stepup_store_test.go` (memory store). Use `MemorySessionStore` seeded with a session whose `UserSub` matches `expectedSub`:

```go
func newMemStepUp(t *testing.T) (*MemoryStepUpStore, *MemorySessionStore, string) {
	sessions := NewMemorySessionStore()
	sid, err := sessions.Create(context.Background(), &SessionData{UserSub: "sub-1", AuthTime: time.Unix(1, 0)})
	require.NoError(t, err)
	return NewMemoryStepUpStore(sessions), sessions, sid
}

func TestMemoryStepUp_HappyPath(t *testing.T) {
	store, sessions, sid := newMemStepUp(t)
	require.NoError(t, store.Begin(context.Background(), "st-1", sid, "sub-1", "/admin", time.Minute))
	fresh := time.Now()
	rt, err := store.Complete(context.Background(), "st-1", "sub-1", fresh, "1")
	require.NoError(t, err)
	assert.Equal(t, "/admin", rt)
	s, ok := sessions.Get(context.Background(), sid)
	require.True(t, ok)
	assert.True(t, s.AuthTime.Equal(fresh))
	assert.Equal(t, "1", s.Acr)
}

func TestMemoryStepUp_SingleUse(t *testing.T) {
	store, _, sid := newMemStepUp(t)
	require.NoError(t, store.Begin(context.Background(), "st-1", sid, "sub-1", "/", time.Minute))
	_, err := store.Complete(context.Background(), "st-1", "sub-1", time.Now(), "1")
	require.NoError(t, err)
	_, err = store.Complete(context.Background(), "st-1", "sub-1", time.Now(), "1") // replay
	assert.Error(t, err)
}

func TestMemoryStepUp_DifferentUserDenied(t *testing.T) {
	store, sessions, sid := newMemStepUp(t)
	require.NoError(t, store.Begin(context.Background(), "st-1", sid, "sub-1", "/", time.Minute))
	before, _ := sessions.Get(context.Background(), sid)
	_, err := store.Complete(context.Background(), "st-1", "attacker-sub", time.Now(), "1")
	require.Error(t, err, "fresh sub != expected sub must be denied")
	after, _ := sessions.Get(context.Background(), sid)
	assert.True(t, before.AuthTime.Equal(after.AuthTime), "session freshness must be unchanged")
}

func TestMemoryStepUp_Expired(t *testing.T) {
	store, _, sid := newMemStepUp(t)
	require.NoError(t, store.Begin(context.Background(), "st-x", sid, "sub-1", "/", -time.Second)) // already expired
	_, err := store.Complete(context.Background(), "st-x", "sub-1", time.Now(), "1")
	assert.Error(t, err)
}
```

- [ ] **Step 3: Run — expect FAIL** (undefined): `go test ./internal/auth/ -run TestMemoryStepUp`

- [ ] **Step 4: Implement** `internal/auth/stepup_store.go`:

```go
package auth

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrStepUpInvalid is returned when a state is unknown, expired, already
// consumed, or the fresh identity does not match. Fails closed.
var ErrStepUpInvalid = errors.New("invalid or expired step-up state")

type StepUpStore interface {
	// Begin persists a single-use state bound to sessionID + expectedSub with a TTL.
	Begin(ctx context.Context, state, sessionID, expectedSub, returnTo string, ttl time.Duration) error
	// Complete atomically consumes the state and refreshes the session's freshness
	// iff freshSub == expectedSub == session.UserSub. Returns the validated return_to.
	Complete(ctx context.Context, state, freshSub string, authTime time.Time, acr string) (string, error)
}

type memStepUpRecord struct {
	sessionID, expectedSub, returnTo string
	expiresAt                        time.Time
}

// MemoryStepUpStore backs step-up in dev/memory mode.
type MemoryStepUpStore struct {
	mu       sync.Mutex
	records  map[string]memStepUpRecord
	sessions SessionStoreInterface
}

func NewMemoryStepUpStore(sessions SessionStoreInterface) *MemoryStepUpStore {
	return &MemoryStepUpStore{records: map[string]memStepUpRecord{}, sessions: sessions}
}

func (m *MemoryStepUpStore) Begin(_ context.Context, state, sessionID, expectedSub, returnTo string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Opportunistic reap of expired records (sole cleanup mechanism).
	now := time.Now()
	for k, v := range m.records {
		if v.expiresAt.Before(now) {
			delete(m.records, k)
		}
	}
	m.records[state] = memStepUpRecord{sessionID: sessionID, expectedSub: expectedSub, returnTo: returnTo, expiresAt: now.Add(ttl)}
	return nil
}

func (m *MemoryStepUpStore) Complete(ctx context.Context, state, freshSub string, authTime time.Time, acr string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.records[state]
	if !ok || rec.expiresAt.Before(time.Now()) {
		delete(m.records, state)
		return "", ErrStepUpInvalid
	}
	delete(m.records, state) // single-use consume
	if rec.expectedSub != freshSub {
		return "", ErrStepUpInvalid
	}
	sess, ok := m.sessions.Get(ctx, rec.sessionID)
	if !ok || sess.UserSub != freshSub {
		return "", ErrStepUpInvalid
	}
	sess.AuthTime = authTime
	sess.Acr = acr
	// MemorySessionStore.Get returns the live pointer; persist explicitly for
	// stores that copy. Re-create is not available, so update in place + Set-like
	// behavior: MemorySessionStore mutation via pointer is sufficient; Postgres
	// path (Task 4) does the durable write.
	return rec.returnTo, nil
}
```

Note: verify `MemorySessionStore.Get` returns the stored pointer (so the in-place mutation persists). If it returns a copy, add an internal `update(id, *SessionData)` method to `MemorySessionStore` and call it here. Confirm by reading `internal/auth/session.go` during implementation and adjust; the test `TestMemoryStepUp_HappyPath` will catch a non-persisting mutation.

- [ ] **Step 5: Run — expect PASS**: `go test ./internal/auth/ -run TestMemoryStepUp`

- [ ] **Step 6: Commit** `feat(auth): step_up_states migration + StepUpStore interface + memory store (TM-004 step-up)`

---

## Task 4: Postgres StepUpStore (single-transaction Complete)

**Files:**
- Create: `internal/auth/stepup_store_postgres.go`
- Test: `internal/auth/stepup_store_postgres_test.go` (pgxmock)

**Interfaces:**
- Consumes: `StepUpStore` (Task 3). Produces `NewPostgresStepUpStore(pool *pgxpool.Pool) *PostgresStepUpStore` + `NewPostgresStepUpStoreWithPool(TxBeginner)` for tests.
- Define a minimal pool interface it needs: `type stepUpPool interface { Begin(ctx) (pgx.Tx, error); Exec(...); }` — but since `Complete` needs a transaction, require `Begin(ctx) (pgx.Tx, error)`.

- [ ] **Step 1: Write failing tests** `internal/auth/stepup_store_postgres_test.go` using `pgxmock` (see `internal/admin/user_store_test.go` for the pgxmock pattern). Cover: `Begin` inserts + reaps; `Complete` transaction — DELETE...RETURNING yields a row, sub matches, session SELECT...FOR UPDATE returns data with matching UserSub, UPDATE runs, commit, returns return_to; and a rollback path when `expected_sub != freshSub` (assert `ExpectRollback`). Use `pgxmock.NewPool()`; for `Begin`/tx use `mock.ExpectBegin()`, `mock.ExpectQuery(...)`, `mock.ExpectExec(...)`, `mock.ExpectCommit()`/`ExpectRollback()`.

```go
func TestPostgresStepUp_Complete_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := NewPostgresStepUpStoreWithPool(mock)

	sessionJSON, _ := json.Marshal(&SessionData{UserSub: "sub-1"})
	authTime := time.Now()

	mock.ExpectBegin()
	mock.ExpectQuery("DELETE FROM step_up_states").
		WithArgs("st-1").
		WillReturnRows(pgxmock.NewRows([]string{"session_id", "expected_sub", "return_to"}).AddRow("sid", "sub-1", "/admin"))
	mock.ExpectQuery("SELECT data FROM sessions").
		WithArgs("sid").
		WillReturnRows(pgxmock.NewRows([]string{"data"}).AddRow(sessionJSON))
	mock.ExpectExec("UPDATE sessions SET data").
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	mock.ExpectCommit()

	rt, err := store.Complete(context.Background(), "st-1", "sub-1", authTime, "1")
	require.NoError(t, err)
	assert.Equal(t, "/admin", rt)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStepUp_Complete_SubMismatchRollsBack(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := NewPostgresStepUpStoreWithPool(mock)

	mock.ExpectBegin()
	mock.ExpectQuery("DELETE FROM step_up_states").
		WithArgs("st-1").
		WillReturnRows(pgxmock.NewRows([]string{"session_id", "expected_sub", "return_to"}).AddRow("sid", "sub-1", "/"))
	mock.ExpectRollback()

	_, err = store.Complete(context.Background(), "st-1", "attacker", time.Now(), "1")
	require.ErrorIs(t, err, ErrStepUpInvalid)
	require.NoError(t, mock.ExpectationsWereMet())
}
```

- [ ] **Step 2: Run — expect FAIL** (undefined): `go test ./internal/auth/ -run TestPostgresStepUp`

- [ ] **Step 3: Implement** `internal/auth/stepup_store_postgres.go`. `Begin`: opportunistic reap `DELETE FROM step_up_states WHERE expires_at < now()` then `INSERT`. `Complete`: `pool.Begin(ctx)`; `defer tx.Rollback(ctx)`; `DELETE ... RETURNING session_id, expected_sub, return_to`; if no row → `ErrStepUpInvalid`; if `expectedSub != freshSub` → return `ErrStepUpInvalid` (deferred rollback undoes the DELETE); `SELECT data FROM sessions WHERE id=$1 AND expires_at > now() FOR UPDATE`; `json.Unmarshal`; if `data.UserSub != freshSub` → `ErrStepUpInvalid`; set `AuthTime`/`Acr`; `json.Marshal`; `UPDATE sessions SET data=$1 WHERE id=$2`; `tx.Commit(ctx)`; return `return_to`. Define the pool interface:

```go
type StepUpTxPool interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}
```

- [ ] **Step 4: Run — expect PASS**: `go test ./internal/auth/ -run TestPostgresStepUp`

- [ ] **Step 5: Commit** `feat(auth): postgres StepUpStore with atomic consume+session refresh (TM-004 step-up)`

---

## Task 5: Config knob + dispatcher step-up enforcement (RequireStepUp)

**Files:**
- Modify: `internal/platform/config/config.go` (+ `config_test.go`)
- Modify: `internal/authz/routeauthz/policy.go` (`Denial.Detail`)
- Create: `internal/authz/routeauthz/stepup.go` (`RequireStepUp`)
- Modify: `internal/authz/routeauthz/dispatcher.go` (enforce for `Policy.StepUp`; `Config.StepUpMaxAge`; renderer merges Detail)
- Test: `internal/authz/routeauthz/stepup_test.go`, extend `dispatcher_test.go`

**Interfaces:**
- Consumes: `auth.StepUpSessionFromContext` (Task 2), `auth.PrincipalContext.AuthMethod`.
- Produces: `config.Config.AdminStepUpMaxAge time.Duration`; `routeauthz.RequireStepUp(ctx, *auth.PrincipalContext, maxAge, stepUpURL string) *Denial`; `Config.StepUpMaxAge time.Duration`; `Denial.Detail map[string]string`.

- [ ] **Step 1: Config test** in `internal/platform/config/config_test.go`:

```go
func TestAdminStepUpMaxAge(t *testing.T) {
	t.Run("default 5m", func(t *testing.T) {
		os.Unsetenv("CHATPLATFORM_ADMIN_STEPUP_MAX_AGE")
		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, 5*time.Minute, cfg.AdminStepUpMaxAge)
	})
	t.Run("override", func(t *testing.T) {
		os.Setenv("CHATPLATFORM_ADMIN_STEPUP_MAX_AGE", "90s")
		defer os.Unsetenv("CHATPLATFORM_ADMIN_STEPUP_MAX_AGE")
		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, 90*time.Second, cfg.AdminStepUpMaxAge)
	})
}
```

- [ ] **Step 2: Implement config.** Add field `AdminStepUpMaxAge time.Duration` and in `Load()`: `AdminStepUpMaxAge: parseDurationDefault(os.Getenv("CHATPLATFORM_ADMIN_STEPUP_MAX_AGE"), 5*time.Minute)`. Add a `parseDurationDefault` helper if none exists (use `time.ParseDuration`, fall back to default on empty/error). Run the config test → PASS.

- [ ] **Step 3: Add `Detail` to `Denial`** in `policy.go`:

```go
type Denial struct {
	Status int
	Code   string
	Msg    string
	Detail map[string]string // optional structured fields (e.g. step_up_url)
}
```

- [ ] **Step 4: Write failing test** `internal/authz/routeauthz/stepup_test.go`:

```go
func sessionPrincipal() *auth.PrincipalContext {
	return &auth.PrincipalContext{PrincipalType: auth.PrincipalUser, AuthMethod: auth.AuthMethodSession}
}

func TestRequireStepUp(t *testing.T) {
	maxAge := 5 * time.Minute
	url := "/api/v1/auth/step-up?return_to=%2Fx"

	t.Run("fresh session allowed", func(t *testing.T) {
		ctx := auth.WithStepUpSession(context.Background(), &auth.StepUpSession{AuthTime: time.Now()})
		assert.Nil(t, RequireStepUp(ctx, sessionPrincipal(), maxAge, url))
	})
	t.Run("stale session -> 401 STEP_UP_REQUIRED with url", func(t *testing.T) {
		ctx := auth.WithStepUpSession(context.Background(), &auth.StepUpSession{AuthTime: time.Now().Add(-10 * time.Minute)})
		d := RequireStepUp(ctx, sessionPrincipal(), maxAge, url)
		require.NotNil(t, d)
		assert.Equal(t, 401, d.Status)
		assert.Equal(t, "STEP_UP_REQUIRED", d.Code)
		assert.Equal(t, url, d.Detail["step_up_url"])
	})
	t.Run("zero AuthTime fails closed", func(t *testing.T) {
		ctx := auth.WithStepUpSession(context.Background(), &auth.StepUpSession{})
		d := RequireStepUp(ctx, sessionPrincipal(), maxAge, url)
		require.NotNil(t, d)
		assert.Equal(t, 401, d.Status)
	})
	t.Run("PAT principal -> 403 STEP_UP_UNSUPPORTED", func(t *testing.T) {
		p := &auth.PrincipalContext{PrincipalType: auth.PrincipalUser, AuthMethod: auth.AuthMethodPAT}
		d := RequireStepUp(context.Background(), p, maxAge, url)
		require.NotNil(t, d)
		assert.Equal(t, 403, d.Status)
		assert.Equal(t, "STEP_UP_UNSUPPORTED", d.Code)
	})
	t.Run("session method but no StepUpSession -> 403 (fail closed)", func(t *testing.T) {
		d := RequireStepUp(context.Background(), sessionPrincipal(), maxAge, url)
		require.NotNil(t, d)
		assert.Equal(t, 403, d.Status)
	})
}
```

- [ ] **Step 5: Implement** `internal/authz/routeauthz/stepup.go`:

```go
package routeauthz

import (
	"context"
	"time"

	"github.com/redhat/chatplatform/internal/auth"
)

// RequireStepUp enforces that a StepUp-flagged route is invoked by a
// session-authenticated human whose last authentication is within maxAge.
// Non-session principals are refused outright (they cannot step up); a stale or
// absent freshness yields STEP_UP_REQUIRED with a step_up_url. Fails closed.
func RequireStepUp(ctx context.Context, p *auth.PrincipalContext, maxAge time.Duration, stepUpURL string) *Denial {
	if p == nil || p.AuthMethod != auth.AuthMethodSession {
		return &Denial{Status: 403, Code: "STEP_UP_UNSUPPORTED", Msg: "this operation requires a session-authenticated human"}
	}
	su := auth.StepUpSessionFromContext(ctx)
	if su == nil {
		return &Denial{Status: 403, Code: "STEP_UP_UNSUPPORTED", Msg: "this operation requires a session-authenticated human"}
	}
	if su.AuthTime.IsZero() || time.Since(su.AuthTime) > maxAge {
		return &Denial{
			Status: 401, Code: "STEP_UP_REQUIRED", Msg: "recent re-authentication required",
			Detail: map[string]string{"step_up_url": stepUpURL},
		}
	}
	return nil
}
```

- [ ] **Step 6: Run — expect PASS**: `go test ./internal/authz/routeauthz/ -run TestRequireStepUp`

- [ ] **Step 7: Wire into the dispatcher.** In `dispatcher.go`:
  - Add `StepUpMaxAge time.Duration` to `Config`.
  - In the continuation, after `Evaluate(...)` returns nil, add:

```go
		if policy.StepUp {
			// Build a same-origin step-up URL that returns to the attempted path.
			su := "/api/v1/auth/step-up?return_to=" + url.QueryEscape(r2.URL.Path)
			if den := RequireStepUp(r2.Context(), principal, d.cfg.StepUpMaxAge, su); den != nil {
				d.render(w2, policy.ErrorStyle, den)
				return
			}
		}
```
  (add `"net/url"` import).
  - Make the default renderer include `Detail`. Since the current default renderer is provided by `main.go` (`api.WriteError(w, status, code, msg)`), extend the dispatcher's `render` to fall back to a Detail-aware JSON write when `den.Detail != nil` and no custom handling is needed — OR simplest and self-contained: when `den.Detail` is non-empty and `style == ""`, write the JSON directly here:

```go
func (d *dispatcher) render(w http.ResponseWriter, style string, den *Denial) {
	if len(den.Detail) > 0 && style == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(den.Status)
		payload := map[string]any{"error": map[string]any{"code": den.Code, "message": den.Msg}}
		for k, v := range den.Detail {
			payload["error"].(map[string]any)[k] = v
		}
		_ = json.NewEncoder(w).Encode(payload)
		return
	}
	// ... existing renderer lookup ...
}
```
  (add `encoding/json` import). This keeps `step_up_url` in the response without changing the `ErrorRenderer` signature.

- [ ] **Step 8: Wire config in main.go.** In the `routeauthz.New(routeauthz.Config{...})` call, add `StepUpMaxAge: cfg.AdminStepUpMaxAge,`.

- [ ] **Step 9: Extend the dispatcher integration test** (`cmd/server/dispatch_integration_test.go`): a `StepUp` admin route (e.g. `POST /api/v1/admin/providers`) with a platform-admin principal + allowing checker but (a) a fresh `StepUpSession` in context → not 401/403 (reaches handler); (b) a stale `StepUpSession` → 401 `STEP_UP_REQUIRED`; (c) a session principal with NO StepUpSession → 403; (d) a PAT principal (even if checker allows) → 403 `STEP_UP_UNSUPPORTED`. Extend `injectActor` to also set a `StepUpSession` when provided, or add a variant.

- [ ] **Step 10: Build/vet/test** `go build ./... && go vet ./... && go test ./internal/authz/... ./internal/platform/config/ ./cmd/server/` → green.

- [ ] **Step 11: Commit** `feat(authz): enforce step-up for StepUp routes in the dispatcher (TM-004 Component E)`

---

## Task 6: Step-up initiation endpoint + callback dispatch

**Files:**
- Create: `internal/auth/stepup_handler.go` (`HandleStepUp`, `validateReturnTo`, `RegisterStepUpRoutes`)
- Modify: `internal/auth/handler.go` (callback: login-vs-step-up dispatch; store wiring `WithStepUpStore`)
- Modify: `cmd/server/main.go` (construct StepUpStore; `authHandler.WithStepUpStore(...)`; mount `/auth/step-up`)
- Modify: `cmd/server/routepolicies.go` (add `GET /api/v1/auth/step-up` → Authenticated) + `cmd/server/routepolicies_test.go` (manifest stays green)
- Test: `internal/auth/stepup_handler_test.go`

**Interfaces:**
- Consumes: `StepUpStore` (Tasks 3/4), OIDC `OAuth2Config`/`Verifier` on `h.oidc`, `SessionData` (Task 1).
- Produces: `Handler.WithStepUpStore(StepUpStore) *Handler`; `Handler.HandleStepUp`; route `GET /api/v1/auth/step-up`.

- [ ] **Step 1: Write failing tests** `internal/auth/stepup_handler_test.go`:
  - `TestValidateReturnTo`: accepts `/admin`, `/api/v1/x?y=1`; rejects `http://evil.com`, `//evil.com`, `https://x`, and `` (empty → default `/`).
  - `TestHandleStepUp_Unauthenticated`: no principal → 401.
  - `TestHandleStepUp_Redirects`: with a session principal + a fake StepUpStore, returns a redirect (302) to an authorize URL containing `max_age=0` and `prompt=login`; asserts `Begin` was called with the session id + expected sub + validated return_to.

```go
func TestValidateReturnTo(t *testing.T) {
	ok := []string{"/admin", "/api/v1/x?y=1", "/"}
	for _, p := range ok {
		got, err := validateReturnTo(p)
		require.NoError(t, err, p)
		assert.Equal(t, p, got)
	}
	bad := []string{"http://evil.com", "//evil.com", "https://x/y", "javascript:alert(1)"}
	for _, p := range bad {
		_, err := validateReturnTo(p)
		assert.Error(t, err, p)
	}
	got, err := validateReturnTo("")
	require.NoError(t, err)
	assert.Equal(t, "/", got)
}
```

- [ ] **Step 2: Run — expect FAIL**: `go test ./internal/auth/ -run 'TestValidateReturnTo|TestHandleStepUp'`

- [ ] **Step 3: Implement `stepup_handler.go`.** `validateReturnTo(raw string) (string, error)`: empty → `/`; parse with `url.Parse`; reject if `u.IsAbs()` or `u.Host != ""` or not `strings.HasPrefix(path, "/")` or `strings.HasPrefix(raw, "//")`; return path+`?`+rawquery. `HandleStepUp`: require `PrincipalFromContext` session principal + `StepUpSessionFromContext` (401 if absent); `state := generateState()`; `returnTo := validateReturnTo(r.URL.Query().Get("return_to"))`; `store.Begin(ctx, state, su.ID, su.UserSub, returnTo, ttl)` (ttl = 10m or `AdminStepUpMaxAge`); build URL: `h.oidc.OAuth2Config.AuthCodeURL(state, oauth2.SetAuthURLParam("max_age","0"), oauth2.SetAuthURLParam("prompt","login"))`; `http.Redirect(w, r, url, 302)`. `RegisterStepUpRoutes(r)`: `r.Get("/auth/step-up", h.HandleStepUp)`.

- [ ] **Step 4: Implement callback dispatch** in `handler.go` `HandleCallback`. At the top, BEFORE the existing `oauth_state` cookie check, branch:

```go
	incomingState := r.URL.Query().Get("state")
	stateCookie, cookieErr := r.Cookie("oauth_state")
	isLogin := cookieErr == nil && stateCookie.Value != "" && stateCookie.Value == incomingState
	if !isLogin && h.stepUpStore != nil {
		h.handleStepUpCallback(w, r, incomingState)
		return
	}
	// ... existing login flow (unchanged) ...
```

Add `handleStepUpCallback`: exchange the code; verify the fresh ID token; extract claims; require `claims.AuthTime > 0`, `now - authTime` within a small window and `authTime` not unreasonably in the future (e.g. `authTime <= now + 60s`); `returnTo, err := h.stepUpStore.Complete(ctx, incomingState, claims.Sub, time.Unix(claims.AuthTime,0), claims.Acr)`; on error → `api.WriteError(... 400 INVALID_STATE ...)`; on success → `http.Redirect(w, r, returnTo, 302)`. Add `stepUpStore StepUpStore` field + `WithStepUpStore` to `Handler`.

- [ ] **Step 5: Tests for the callback dispatch** in `stepup_handler_test.go` or `handler_test.go`: with a fake `StepUpStore` whose `Complete` returns `("/admin", nil)`, a callback whose state does NOT match the login cookie is treated as step-up and redirects to `/admin`; when `Complete` returns `ErrStepUpInvalid`, the response is `400 INVALID_STATE`. (Stub the OIDC exchange/verify via the existing test seams used by the login callback tests; if those seams don't exist, assert `validateReturnTo` + `HandleStepUp` behavior and cover `Complete` dispatch via the store-level "different user" test from Task 3, and note the OIDC-exchange path is covered by integration.)

- [ ] **Step 6: Add the route to the policy table.** In `cmd/server/routepolicies.go` Authenticated section:

```go
	{Method: "GET", Pattern: "/api/v1/auth/step-up", Policy: routeauthz.Policy{Authz: routeauthz.Authenticated},
		Justify: "step-up initiation: session principal starts an OIDC re-auth; own-session only"},
```

- [ ] **Step 7: Wire in main.go.** After the session store is built, construct the StepUp store:

```go
	var stepUpStore auth.StepUpStore
	if rt.DB.Pool != nil {
		stepUpStore = auth.NewPostgresStepUpStore(rt.DB.Pool.Pool)
	} else {
		stepUpStore = auth.NewMemoryStepUpStore(sessions)
	}
```
Then `authHandler = auth.NewHandler(...).WithProvider(...).WithStepUpStore(stepUpStore)` and, where auth routes are registered in `buildRouter`, call `authHandler.RegisterStepUpRoutes(r)` inside the public `/api/v1` group (the route is dispatcher-gated Authenticated, so it needs no in-mux auth). Add `RegisterStepUpRoutes` to the `Auth` handler registration path in `router.go` (guarded by `authHandler != nil`).

- [ ] **Step 8: Manifest + build + full suite.** `gofmt -w . && go build ./... && go vet ./... && go test ./...` → green (the manifest test now includes `/api/v1/auth/step-up`).

- [ ] **Step 9: Commit** `feat(auth): step-up initiation endpoint + callback dispatch (TM-004 Component E)`

---

## Task 7: Live verification against the dev stack

**Files:** none (manual verification; the dev stack is already running: `chatplatform-postgres`, `-spicedb`, `-keycloak`).

- [ ] **Step 1:** Rebuild `/tmp/cpserver`, apply the new migration (`go run ./cmd/migrate`), boot with `.env.dev` + a bootstrap admin.
- [ ] **Step 2:** Unauthenticated `GET /api/v1/auth/step-up` → 401 (dispatcher Authenticated). `POST /api/v1/admin/providers` unauthenticated → 401.
- [ ] **Step 3:** (If a session cookie can be obtained via the Keycloak login flow) confirm a `StepUp` admin mutation with a stale session returns `401 STEP_UP_REQUIRED` with a `step_up_url`, and a non-step-up admin read still succeeds. If the interactive login flow is impractical headless, record that the dispatcher-level enforcement is covered by the integration test (Task 5, Step 9) and the store atomicity by Tasks 3/4, and note step-up as verified at the unit/dispatcher level.
- [ ] **Step 4:** Stop the test server (leave containers running). No commit.

---

## Self-Review (completed by plan author)

- **Spec coverage:** auth_time/acr capture + session plumbing (Task 1); immutable StepUpSession in context, token never exposed (Task 2, resolves round-2 #6); step_up_states table + single-use, opportunistic-reap store with memory + atomic-postgres Complete (Tasks 3/4, resolves round-3 #3/#4, round-5 #4); principal restriction to session-humans + STEP_UP_UNSUPPORTED, RequireStepUp driven by Policy.StepUp with fail-closed zero-AuthTime (Task 5, resolves #4); initiation endpoint with validated same-origin return_to + max_age=0/prompt=login, deterministic login-vs-step-up callback with identity binding (Task 6, resolves #3, round-2 #1, round-5 #3); different-user-denied test (Task 3). Route table StepUp flags are pre-existing from Phase 2b-2 and unchanged.
- **Placeholder scan:** all code steps contain real code; the two seams that depend on reading current code at implementation time (MemorySessionStore pointer semantics in Task 3 Step 4; OIDC exchange test seam in Task 6 Step 5) are called out explicitly with the adjustment to make and the test that catches a wrong choice.
- **Type consistency:** `StepUpStore.Begin/Complete`, `StepUpSession{ID,UserSub,Acr,AuthTime}`, `RequireStepUp(ctx,*auth.PrincipalContext,maxAge,url)`, `Denial.Detail`, `Config.StepUpMaxAge`/`config.AdminStepUpMaxAge` are used consistently across tasks.
- **Known nuance:** the dispatcher renders `STEP_UP_REQUIRED` detail directly for the default style (admin routes are default style); no `StepUp` route uses ErrorStyle "openai", so the openai renderer path is unaffected.
