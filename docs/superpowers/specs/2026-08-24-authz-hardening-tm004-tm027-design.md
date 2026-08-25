# Authorization Hardening: Platform-Admin ReBAC + Step-Up + Pre-Handler Authz Enforcement (TM-004, TM-027)

Created: 2026-08-24
Status: Draft (revision 3 — addresses review rounds 1 and 2)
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

Add a `platform` definition to the schema (`deploy/dev/spicedb/schema.zed` +
ops-managed prod schema; applied out-of-band).

Definition (note the **distinct `bootstrap_admin` relation** — resolves round-2 #3;
ReBAC tuples carry no provenance/metadata, so ownership must be expressed as its
own relation rather than by tagging `admin@user` tuples):

```zed
definition platform {
    relation admin: user | service_account | team#member  // group/workflow-managed
    relation bootstrap_admin: user                          // config-managed only
    permission administer = admin + bootstrap_admin
}
```

Singleton object `platform:system`. Admin is granted by ReBAC tuples:

- **Group-derived (steady state):** `platform:system#admin@team:<platform-admins-team>#member`.
  `groupsync` already maintains `team#member` for the `platform-admins` group.
- **Break-glass:** `platform:system#bootstrap_admin@user:<uid>` for UUIDs in
  `CHATPLATFORM_BOOTSTRAP_ADMINS`.

**Bootstrap reconciliation (resolves round-2 #3, round-1 #6):** reconciliation
operates **only** on the `bootstrap_admin` relation, which by contract is written
by nothing but this bootstrap. On startup it reads the present
`platform:system#bootstrap_admin@user:*` tuples, writes those in config that are
missing, and **deletes** those no longer in config. Direct `admin@user` grants
created by any future admin workflow live under the separate `admin` relation and
are never touched by reconciliation. The group-derived `admin@team#member` tuple
is reconciled to exactly one.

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

`Authenticated` semantics are **narrow** (resolves round-2 #4): it is permitted
**only** for routes that operate solely on the authenticated principal's own data
or on non-sensitive global reads (e.g. `/api/v1/me`, capability listing). It must
never carry a resource ID that implies a per-resource decision — such routes use
`Permission` or `HandlerEnforced`. Every `Authenticated` route appears in the
policy table (below) with a one-line justification and a test asserting it
neither reads nor mutates another principal's data. Misusing `Authenticated` for a
resource route is exactly the TM-027 failure, so the table + tests gate it.

### Registry + enforcement (resolves round-2 #2)

The security boundary is an **outer dispatcher**, not a route-mounted middleware —
because a route registered through raw `r.Get`/`r.Post` (bypassing the registrar)
would also bypass any registrar-mounted middleware. The dispatcher cannot be
bypassed by how a route is registered:

- Route registration goes through a wrapper that records `(method, pattern) →
  Policy` in a per-router **registry**. This is the *only* place policy is
  declared; it does **not** rely on mounting per-route middleware for enforcement.
- The fully-built `*chi.Mux` is wrapped by an `authzDispatcher(mux, registry,
  checker)` `http.Handler` that, per request: builds a fresh `chi.Context`, calls
  `mux.Match(rctx, method, path)` to resolve the matched **route pattern without
  executing the handler**, looks up the pattern in the registry, evaluates the
  policy, and only on success delegates to `mux.ServeHTTP`. A matched route with
  **no registry entry → 403, logged (default-deny)** — including routes added via
  raw `r.Get`. An unmatched path passes through to the mux (which 404s).
- Policy evaluation:
  - `Public` → allow.
  - `Authenticated` → require a non-nil principal (authn already done).
  - `PlatformAdmin` → `RequirePlatformAdmin` + the Component E session-principal
    restriction.
  - `Permission` → `checker.Check(ResourceType, URLParam(IDParam), Perm,
    principal)`; deny convention matches the handler's existing 404/403.
  - `Scopes` (if set) → enforced for scope-limited credentials (PAT/gk).
  - `HandlerEnforced` → allowed past the dispatcher **but** the handler MUST
    perform the check (only where the decision needs the request body or multiple
    resources). Every `HandlerEnforced` route is listed in the table and covered
    by a handler-level authorization test.
- Rollout toggle `CHATPLATFORM_AUTHZ_GATE=enforce|log` (default `log` for one
  release): `log` mode logs a missing/failed policy but allows it, surfacing gaps
  in staging before enforcement.
- **Bypass test (resolves round-2 #2):** a runtime test registers a route via raw
  `r.Get` with no policy and asserts the dispatcher returns 403 in `enforce` mode
  and that the handler body never ran (side-effect flag unset).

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
  registry is what the dispatcher enforces, a passing test means the check is
  actually enforced — not merely documented.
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

### Session/context plumbing (#3, #6)

- `OIDCClaims` gains `AuthTime int64` (`auth_time`) and `Acr string`; the callback
  already verifies the ID token, so both are extracted and stored on `SessionData`
  (new `AuthTime time.Time`, `Acr string`).
- `auth.Middleware` puts a **small immutable value** in context for session
  principals — **not** the full `*SessionData` (which contains the OAuth token and,
  in the memory store, the live object) — resolving round-2 #6:

  ```go
  type StepUpSession struct { ID, UserSub, Acr string; AuthTime time.Time }
  ```

- `SessionStoreInterface` gains an explicit **atomic** update (today it exposes
  only Create/Get/Delete): `RefreshAuth(ctx, id string, authTime time.Time, acr
  string, expectedSub string) error`. It updates `AuthTime`/`Acr` **only if** the
  stored session still exists and its `UserSub == expectedSub`, and it does so
  under the store lock (memory) / a single `UPDATE ... WHERE id=$ AND user_sub=$`
  (postgres). This is what makes the callback's consume-and-update atomic.

### Flow (#3) with identity binding (resolves round-2 #1)

- **Initiation endpoint** `GET /api/v1/auth/step-up` (session-authenticated):
  generates OAuth `state`, stores a server-side state record **bound to both the
  session id and the expected subject** (`UserSub`) with a short TTL and a
  **validated same-origin `return_to`** (path-only; reject absolute/off-origin —
  open-redirect protection), and returns the Keycloak authorization URL built with
  `oidc.MaxAge(0)` + `prompt=login`. Middleware never fabricates an AuthCodeURL.
- **Enforcement**: `RequireStepUp(maxAge)` (driven by `Policy.StepUp`) returns
  `401 STEP_UP_REQUIRED` with `{ "step_up_url": ".../auth/step-up?return_to=..." }`
  when `now - AuthTime > maxAge` (default 5 min, `CHATPLATFORM_ADMIN_STEPUP_MAX_AGE`)
  or `AuthTime` is zero (fail-closed).
- **Callback** distinguishes step-up from login via the state record
  (`kind=stepup|login`). For step-up it enforces **all** of (round-2 #1):
  1. the state record exists, is unexpired, and is consumed **single-use**;
  2. the session named by the record still exists and is session-authenticated;
  3. the **fresh ID token's `sub` equals the record's bound subject and the
     session's `UserSub`** — a mismatch → reject, session unchanged (prevents
     re-authenticating as a different, non-admin identity to refresh an admin
     session's `AuthTime`);
  4. `auth_time` is recent and **not unreasonably in the future** (small skew
     allowance);
  5. the update is applied via `RefreshAuth(id, authTime, acr, expectedSub)` so
     the identity check and the write are **atomic** (no new session is minted);
  then redirects to the validated `return_to`.
- Test: "a different user completes step-up → denied, original session unchanged."

## Route policy table (resolves round-2 #5)

All platform-admin and platform-global routes, with explicit step-up decisions.
Auth = allowed authentication methods (`session` = session-authenticated human
only). Step-up criterion: credential/secret handling, irreversible action,
SSRF/endpoint boundary, or credential minting. All are `PlatformAdmin`.

| Method | Path | Step-up | Auth |
|---|---|---|---|
| GET | /api/v1/admin/providers | no | any admin |
| POST | /api/v1/admin/providers | yes | session |
| PUT | /api/v1/admin/providers/{id} | yes | session |
| DELETE | /api/v1/admin/providers/{id} | yes | session |
| POST | /api/v1/admin/providers/test | yes | session |
| POST | /api/v1/admin/providers/{id}/refresh | no | any admin |
| PUT | /api/v1/admin/providers/{id}/enabled | no | any admin |
| GET | /api/v1/admin/providers/{id}/models | no | any admin |
| PUT | /api/v1/admin/providers/{id}/models/{modelId} | yes (pricing) | session |
| GET | /api/v1/admin/users | no | any admin |
| POST | /api/v1/admin/users/{id}/suspend | no | any admin |
| POST | /api/v1/admin/users/{id}/activate | no | any admin |
| DELETE | /api/v1/admin/users/{id} | yes (irreversible) | session |
| GET | /api/v1/admin/audit | no | any admin |
| GET | /api/v1/admin/system/{key} | no | any admin |
| PUT | /api/v1/admin/system/{key} | yes | session |
| GET | /api/v1/admin/usage/* , /admin/budgets* (reads) | no | any admin |
| PUT/POST/DELETE | /api/v1/admin/budgets* (writes) | no (audited; see TM-028) | any admin |
| POST | /api/v1/admin/gateway-keys | yes (mints credential) | session |
| GET | /api/v1/admin/gateway-keys | no | any admin |
| DELETE | /api/v1/admin/gateway-keys/{keyId} | no (revoke = safety-increasing) | any admin |
| POST/PUT/DELETE | /api/v1/admin/guardrails* | no | any admin |
| GET | /api/v1/admin/moderation | no | any admin |
| PATCH | /api/v1/admin/moderation/{id} | no | any admin |
| GET | /api/v1/mcp/config/allowed-hosts | no | any admin |
| PUT | /api/v1/mcp/config/allowed-hosts | yes (SSRF boundary) | session |

Non-admin, resource-scoped routes are **not** in the step-up scope and use
`Permission`/`HandlerEnforced`, not `PlatformAdmin`: `/mcp/servers*` (workspace/
`mcp_server` authz) and feedback vote/flag routes (`conversation` authz). They are
enumerated in the manifest with their `Permission` policy or listed as
`HandlerEnforced` with a handler test.

## Testing

- `RequirePlatformAdmin`: allow/deny/nil-checker/error.
- Bootstrap reconciliation: adds/deletes only `bootstrap_admin@user` tuples;
  leaves `admin@user`/`admin@team` untouched; idempotent.
- Dispatcher: (a) unregistered matched route → 403 before handler (assert handler
  side-effect never ran); (b) **route registered via raw `r.Get` with no policy →
  403** (bypass test, round-2 #2); (c) `Permission` deny → 403/404; (d) `Scopes`
  enforced only for PAT/gk; (e) `log` mode allows + logs.
- Manifest: every route across capability combos has a Policy; self-test with an
  unregistered route fails.
- `Authenticated` routes: each asserts it neither reads nor mutates another
  principal's data (round-2 #4).
- Writer wrapper: `Flusher` preserved (streaming test).
- Step-up: stale/zero `AuthTime` → 401 `STEP_UP_REQUIRED`; fresh → pass;
  non-session admin principal → 403 `STEP_UP_UNSUPPORTED`; state single-use +
  TTL-expiry; off-origin `return_to` rejected; **different-user completes
  step-up → denied, original session's `AuthTime`/identity unchanged** (round-2
  #1); future `auth_time` rejected.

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

### Round 1

| # | Finding | Resolution |
|---|---|---|
| 1 | Writer gate acts after mutation | Enforcement moved **pre-handler** via the outer dispatcher; writer wrapper is diagnostic-only (Component C). |
| 2 | `RequireScope` is a no-op for session/OIDC | `Scopes` is a separate credential-constraint axis; it never satisfies the `Authz` axis (Component C). |
| 3 | Step-up flow incomplete | Full flow: initiation endpoint with correlated single-use TTL state, validated same-origin `return_to`, callback distinguishes login/step-up and updates the session; session data plumbed to context (Component E). |
| 4 | Admin principals vs step-up | Sensitive mutations restricted to session-authenticated humans; other principals get `403 STEP_UP_UNSUPPORTED` (Component E). |
| 5 | `AdminOnly` can't get a checker | `RequireAdmin(checker)` factory; all call sites/constructors enumerated; no package global (Component B). |
| 6 | Break-glass not reversible / IdP claim | Bootstrap reconciles the dedicated `bootstrap_admin` relation; IdP-independence claim narrowed to authorization-not-authentication (Component A). |
| 7 | Manifest ≠ enforcement; router not testable | Single registry drives enforcement AND the manifest; router assembly extracted to `buildRouter` for CI across capability combos (Components C, D). |
| 8 | Writer wrapper interface contract | Wrapper demoted to diagnostic; if retained, forwards `Flusher`/`Hijacker`/`Pusher`/`ReaderFrom` via `ResponseController` (Component C). |

### Round 2

| # | Finding | Resolution |
|---|---|---|
| 1 | Step-up doesn't bind new identity to session | Callback requires fresh `sub` == state-bound subject == session `UserSub`, session still exists + session-auth, `auth_time` recent & not-future, and consumes state atomically with the `RefreshAuth` update; different-user test added (Component E). |
| 2 | Omission backstop bypassable via raw `r.Get` | Enforcement is an **outer dispatcher** wrapping the mux (matches route → policy lookup → authorize → delegate), so registration style can't bypass it; runtime bypass test added (Component C). |
| 3 | "Provenance-tagged" tuples unsupported | Dedicated `bootstrap_admin` relation reconciled in isolation; `admin` grants untouched (Component A). |
| 4 | `Authenticated` escape hatch | Narrow semantics (own-principal / non-sensitive-global only); every such route in the table + a test proving no cross-principal access (Component C). |
| 5 | Sensitive-admin coverage ambiguous | Explicit route-by-route policy table (method/path/step-up/auth) for all admin + platform-global MCP routes. |
| 6 | Full mutable `SessionData` in context | Immutable `StepUpSession{ID,UserSub,AuthTime,Acr}` value in context; new atomic `SessionStoreInterface.RefreshAuth(...)` (Component E). |
