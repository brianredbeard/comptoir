# Authorization Hardening: Platform-Admin ReBAC + Step-Up + Pre-Handler Authz Enforcement (TM-004, TM-027)

Created: 2026-08-24
Status: Draft (revision 2 — addresses review of rev 1)
Author: Claude (Opus 4.8) with Brian 'redbeard' Harrington
Scope: Threat-model remediation bucket 1 — authorization hardening

## Summary

- **TM-004** — platform-admin authority derives solely from the `platform-admins`
  group claim, checked inline in ≥4 places (with `mcpctrl` also honoring a stray
  `"admins"`). No ReBAC relation, no second gate, drift between call sites.
- **TM-027** — `auth.Middleware` only authenticates; authorization is per-handler,
  so a handler that omits its check is unauthorized-by-omission.

Locked decisions: full ReBAC `platform` resource; step-up included; runtime
default-deny **plus** a route-manifest test. `CHATPLATFORM_BOOTSTRAP_ADMINS`
accepted; step-up window 5 min accepted.

**Revision 2** redesigns the enforcement model in response to review: the security
boundary is **pre-handler, route-level policy** (not a response-writer gate), the
manifest and enforcement share one source of truth, `RequireScope`'s no-op
semantics are separated from authorization, step-up gets a full state/session
lifecycle, and sensitive admin mutations are restricted to session-authenticated
humans. A "Review resolutions" table at the end maps each finding to its fix.

## Component A — SpiceDB `platform` resource (authoritative admin)

Add to the schema (`deploy/dev/spicedb/schema.zed` + ops-managed prod schema;
applied out-of-band):

```zed
definition platform {
    relation admin: user | service_account | team#member
    permission administer = admin
}
```

Singleton object `platform:system`. Admin is granted by ReBAC tuples:

- **Group-derived (steady state):** `platform:system#admin@team:<platform-admins-team>#member`.
  `groupsync` already maintains `team#member` for the `platform-admins` group.
- **Break-glass:** `platform:system#admin@user:<uid>` for UUIDs in
  `CHATPLATFORM_BOOTSTRAP_ADMINS`.

**Bootstrap reconciliation (not just touch — resolves #6):** the bootstrap owns a
provenance-tagged set of platform-admin tuples. On startup it computes the desired
break-glass set from config, reads the currently-present break-glass tuples
(`platform:system#admin@user:*`), writes missing ones, and **deletes** tuples no
longer in config. The group-derived team tuple is likewise reconciled to exactly
one. This makes removal from `CHATPLATFORM_BOOTSTRAP_ADMINS` effective.

**Scope of break-glass (narrows the rev-1 claim, #6):** a break-glass tuple grants
*authorization* independent of Keycloak group state, but the principal still needs
a valid session or OIDC token to authenticate. It covers "IdP dropped the group
claim / group mapper broke," **not** "IdP is entirely down." A fully
IdP-independent local break-glass login is explicitly out of scope.

The group claim is only an input that seeds ReBAC; it is never the runtime gate.

## Component B — `RequirePlatformAdmin` + `RequireAdmin(checker)` (resolves #5)

- `authz.RequirePlatformAdmin(ctx, checker) error` — resolves the principal and
  calls `checker.Check(platform:system, administer, <subjectType>:<id>)`,
  fail-closed on nil checker / error / deny.
- `admin.RequireAdmin(checker rebac.Checker) func(http.Handler) http.Handler` — a
  middleware **factory** (the current `AdminOnly` has no checker dependency and
  cannot get one without a package global, which we reject). Migration enumerates
  and updates every call site and its constructor:
  - `internal/admin` (`AdminOnly` → `RequireAdmin`; handler already has a checker
    or gains one via constructor),
  - `internal/mcpctrl/handler.go` (3 inline checks, incl. removing `"admins"`),
  - `internal/feedback/handler.go` (2 inline checks),
  - any `usage`/`profile` admin routes that reference `AdminOnly`.
  Each affected handler constructor gains a `rebac.Checker` parameter, wired from
  `rt.AuthzChecker` in `cmd/server/main.go`. No package-global checker.

## Component C — Pre-handler route authorization policy (the security boundary; resolves #1, #2, #7, #8)

Authorization becomes **declarative and enforced before the handler runs**.

### Policy model

```go
package routeauthz

type Authz int
const ( Public Authz = iota; Authenticated; PlatformAdmin; Permission; HandlerEnforced )

type Policy struct {
    Authz        Authz
    Scopes       []string   // credential-constraint layer (PAT/gateway-key), ANDed
    ResourceType string     // for Permission
    Perm         string     // for Permission
    IDParam      string     // chi URL param carrying the resource ID
    StepUp       bool       // sensitive admin mutation (see Component E)
}
```

`Scopes` is a **separate axis** from `Authz` (resolves #2): a scope check is a
credential constraint applied *in addition to* the authorization requirement, not
a substitute. `RequireScope`'s existing "session/OIDC pass through" behavior is
correct *as a credential constraint* and is reused only for the `Scopes` axis;
it never satisfies the `Authz` axis.

### Registry + enforcement

- Routes register through a thin wrapper that records `(method, pattern) → Policy`
  in a per-router **registry** and mounts the enforcement middleware. One source
  of truth drives both enforcement and the manifest test (resolves #7: labels
  cannot drift from enforcement because they *are* the enforcement).
- The enforcement middleware runs **after routing, before the handler**
  (`chi.RouteContext(r).RoutePattern()` + `chi.URLParam` are available there) and:
  - `Public` → allow.
  - `Authenticated` → require a non-nil principal (authn already done).
  - `PlatformAdmin` → `RequirePlatformAdmin`, and enforce the session-principal
    restriction of Component E.
  - `Permission` → `checker.Check(ResourceType, IDParam value, Perm, principal)`;
    404/403 on deny (matching existing 404-on-deny convention where used).
  - `Scopes` (if set) → enforce for scope-limited credentials.
  - `HandlerEnforced` → allow past the gate **but** the handler MUST perform the
    check itself (used only where the decision needs the request body or multiple
    resources and cannot be expressed declaratively). Every `HandlerEnforced`
    route is listed explicitly and covered by a handler-level authorization test.
  - **No registry entry for a matched route → 403, logged with the pattern
    (default-deny).** This is the omission backstop, enforced *before* the handler,
    so no state mutation can precede it (resolves #1).
- Rollout toggle `CHATPLATFORM_AUTHZ_GATE=enforce|log` (default `log` for one
  release): in `log` mode a missing/failed policy is logged but allowed, so
  staging surfaces gaps before enforcement.

### Response-writer wrapper → diagnostic only (resolves #8)

The writer wrapper is demoted from security boundary to an **optional dev/log
assertion** that a policy was evaluated. If retained it must forward optional
interfaces via `http.NewResponseController` and explicit `Flusher`/`Hijacker`/
`Pusher`/`ReaderFrom` pass-through so streaming/SSE (`w.(http.Flusher)`) and
websockets keep working. It never mutates status/headers of a legitimately
authorized response.

## Component D — Route-manifest test from the registry + extracted router builder (resolves #7)

- Extract router assembly from `run()` into a testable
  `buildRouter(deps) (*chi.Mux, *routeauthz.Registry)` so CI can construct the
  fully-mounted router deterministically.
- Test walks the router (`chi.Walk`) and asserts **every** mounted route
  (minus a tiny static-asset/SPA allowlist) has a registry `Policy`. Because the
  registry is what the middleware enforces, a passing test means the check is
  actually mounted — not merely documented.
- Run the builder across the capability/config combinations that change route
  mounting (dev vs standard/scaled; DB present/absent) so no combination leaves a
  route unclassified.

## Component E — Step-up authentication (resolves #3, #4)

### Principal restriction (#4)

Sensitive admin mutations (`StepUp: true`) are permitted **only for
session-authenticated human users**. A principal that holds `platform#administer`
but authenticated via OIDC bearer, PAT, or is a service account is **denied**
(`403 STEP_UP_UNSUPPORTED`), not told to step up indefinitely. "Sensitive" =
provider create/update/delete (credential-bearing), user status changes, platform
config changes, gateway-key minting, guardrail/budget admin. Read-only admin lists
are `PlatformAdmin` without `StepUp`.

### Session/context plumbing (#3)

- `OIDCClaims` gains `AuthTime int64` (`auth_time`) and `Acr string`; the callback
  already verifies the ID token, so both are extracted and stored on `SessionData`
  (new `AuthTime time.Time`, `Acr string`).
- `auth.Middleware` additionally puts the **session id** and a read-only
  `*SessionData` view into context for session principals, so `RequireStepUp` can
  read `AuthTime` and update the session. (Today only user/principal are in
  context.)

### Flow (#3)

- **Initiation endpoint** `GET /api/v1/auth/step-up` (session-authenticated):
  generates OAuth `state`, stores it server-side bound to the session id with a
  short TTL and a **validated same-origin `return_to`** (path-only; reject
  absolute/off-origin to prevent open redirect), and returns the Keycloak
  authorization URL built with `oidc.MaxAge(0)` + `prompt=login`. Middleware never
  fabricates an AuthCodeURL itself.
- **Enforcement**: `RequireStepUp(maxAge)` (driven by `Policy.StepUp`) returns
  `401 STEP_UP_REQUIRED` with `{ "step_up_url": "/api/v1/auth/step-up?return_to=..." }`
  when `now - session.AuthTime > maxAge` (default 5 min,
  `CHATPLATFORM_ADMIN_STEPUP_MAX_AGE`) or `AuthTime` is zero (fail-closed).
- **Callback** distinguishes step-up from login by the stored state record
  (`kind=stepup|login`). For step-up it verifies the fresh ID token, checks
  `auth_time` recency, **updates the existing session** in place (new `AuthTime`)
  rather than minting a new one, consumes the state (single-use — replay
  protection), and redirects to the validated `return_to`. State is single-use and
  TTL-bound (expiry protection).

## Testing

- `RequirePlatformAdmin`: allow/deny/nil-checker/error.
- Bootstrap reconciliation: adds configured tuples, deletes removed ones, idempotent.
- Pre-handler gate: (a) unregistered route → 403 before handler (assert handler
  side-effect never ran); (b) `Permission` deny → 403/404 pre-handler; (c)
  `Scopes` enforced only for PAT/gk; (d) `log` mode allows + logs.
- Manifest: every route across capability combos has a Policy; self-test with an
  unregistered route fails.
- Writer wrapper: `Flusher` preserved (streaming test).
- Step-up: stale/zero `AuthTime` → 401 `STEP_UP_REQUIRED`; fresh → pass;
  non-session admin principal → 403 `STEP_UP_UNSUPPORTED`; state single-use;
  off-origin `return_to` rejected.

## Rollout, risks, migration

- **Schema first**, then binary; configure `CHATPLATFORM_BOOTSTRAP_ADMINS` before
  cutover to avoid lockout.
- **Pre-handler gate is the riskiest change** — it now governs whether handlers
  run at all. Mitigations: `HandlerEnforced` escape hatch, `log` mode default for
  one release, the manifest test enumerating every route/capability combo before
  merge, and staged enable.
- Step-up changes admin UX (occasional re-auth); the 5-min window + explicit
  `STEP_UP_REQUIRED`/`STEP_UP_UNSUPPORTED` contracts keep it predictable.

## Out of scope

- Hardening the Keycloak group→claim mapper (IdP/ops config).
- A fully IdP-independent local break-glass *login* mechanism (only break-glass
  *authorization* is in scope).
- MFA/`acr` enforcement policy beyond capturing the claim.
- Re-architecting per-resource workspace authorization semantics.

## Review resolutions

| # | Finding | Resolution |
|---|---|---|
| 1 | Writer gate acts after mutation | Enforcement moved **pre-handler** via route-policy middleware; writer wrapper is diagnostic-only (Component C). |
| 2 | `RequireScope` is a no-op for session/OIDC | `Scopes` is a separate credential-constraint axis; it never satisfies the `Authz` axis (Component C). |
| 3 | Step-up flow incomplete | Full flow: initiation endpoint with correlated single-use TTL state, validated same-origin `return_to`, callback distinguishes login/step-up and updates the session; session data plumbed to context (Component E). |
| 4 | Admin principals vs step-up | Sensitive mutations restricted to session-authenticated humans; other principals get `403 STEP_UP_UNSUPPORTED` (Component E). |
| 5 | `AdminOnly` can't get a checker | `RequireAdmin(checker)` factory; all call sites/constructors enumerated; no package global (Component B). |
| 6 | Break-glass not reversible / IdP claim | Bootstrap reconciles (writes + deletes) provenance-tagged tuples; IdP-independence claim narrowed to authorization-not-authentication (Component A). |
| 7 | Manifest ≠ enforcement; router not testable | Single registry drives enforcement AND the manifest; router assembly extracted to `buildRouter` for CI across capability combos (Components C, D). |
| 8 | Writer wrapper interface contract | Wrapper demoted to diagnostic; if retained, forwards `Flusher`/`Hijacker`/`Pusher`/`ReaderFrom` via `ResponseController` (Component C). |
