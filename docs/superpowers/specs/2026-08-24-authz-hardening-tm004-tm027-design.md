# Authorization Hardening: Platform-Admin ReBAC + Step-Up + Pre-Handler Authz Enforcement (TM-004, TM-027)

Created: 2026-08-24
Status: Draft (revision 7 — addresses review rounds 1–6)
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

## Component B — `RequirePlatformAdmin` as the single admin primitive (resolves #5; round-4 #3)

The **registry `PlatformAdmin` policy is the sole route-level admin gate.** There
is no `RequireAdmin` middleware factory — introducing one alongside the registry
would create two sources of truth and two SpiceDB checks, and a stray legacy
group-claim check could still deny a legitimately (directly) granted ReBAC admin
whom the dispatcher allows (round-4 #3).

- `authz.RequirePlatformAdmin(ctx, checker) error` — resolves the principal and
  calls `checker.Check(platform:system, administer, <subjectType>:<id>)`,
  fail-closed on nil checker / error / deny. It is the **shared primitive** used by
  the dispatcher for `PlatformAdmin` policies and by any genuinely non-HTTP callers.
- **Remove** the per-route/inline admin gates now superseded by the registry:
  - `admin.AdminOnly` middleware and all `r.With(AdminOnly)` usages
    (`internal/admin`, `internal/usage` ~30 routes, `internal/admin/profile_handler.go`);
  - the `r.With(adminOnly)` wiring for the (unmounted) chat admin route;
  - the inline `platform-admins`/`"admins"` group checks in
    `internal/mcpctrl/handler.go` (×3) and `internal/feedback/handler.go` (×2).
  Those routes are declared `PlatformAdmin` in the registry instead; the checker is
  wired once into the dispatcher from `rt.AuthzChecker` in `cmd/server/main.go`, so
  handler constructors do **not** each need a checker. No package-global checker.

## Component C — Pre-handler route authorization policy (the security boundary; resolves #1, #2, #7, #8)

Authorization becomes **declarative and enforced before the handler runs**.

### Policy model

```go
package routeauthz

type Authz int
const ( Public Authz = iota; Authenticated; PlatformAdmin; Permission; HandlerEnforced )

type Policy struct {
    Authz           Authz
    Scopes          []string // credential-constraint layer (PAT/gateway-key), ANDed
    ResourceType    string   // for Permission
    Perm            string   // for Permission
    IDParam         string   // chi URL param carrying the resource ID
    StepUp          bool     // sensitive admin mutation (see Component E)
    AllowGatewayKey bool     // gk_ principals allowed (only /openai/v1); default false
    ErrorStyle      string   // "default" | "openai" — how denials are rendered
}
```

`Scopes` is a **separate axis** from `Authz` (resolves #2): a scope check is a
credential constraint applied *in addition to* the authorization requirement, not
a substitute. `RequireScope`'s existing "session/OIDC pass through" behavior is
correct *as a credential constraint* and is reused only for the `Scopes` axis;
it never satisfies the `Authz` axis.

`Authenticated` semantics are **narrow** (resolves round-2 #4): it is permitted
**only** for routes that operate solely on the authenticated principal's own data
or on non-sensitive global reads (e.g. `/api/v1/me`). It must never carry a
resource ID that implies a per-resource decision — such routes use `Permission`
or `HandlerEnforced`. Misusing `Authenticated` for a resource route is exactly the
TM-027 failure.

Because the full set of `Authenticated` routes is large and lives in code, this is
enforced by a **code-owned registry assertion**, not a hand-maintained spec table
(resolves round-5 #2; the only table in this doc is the platform-admin table):
each `Authenticated` route is an entry in a **table-driven test registry** in the
`routeauthz` package: a slice of `{Method, Pattern, Justification string; Test
func(t *testing.T)}` where the `Test` field is an **executable isolation test
func** (a real function value, not a string name) proving the handler neither
reads nor mutates another principal's data. A test iterates the slice and runs
each `Test` as a subtest, so a missing or renamed test is a compile error, not a
dangling string (resolves round-6 #2). The manifest test (Component D) fails if a
route is declared `Authenticated` without a matching registry entry, so new
`Authenticated` routes force a conscious, tested decision.

### Production middleware topology (resolves round-3 #1, #2, #6; round-2 #2)

The whole-server handler is a single explicit chain. Authorization is **not** a
route-mounted middleware (raw `r.Get` would bypass it) and **not** a naked outer
wrapper (that would skip infra middleware and run before authentication). It is a
dispatcher sandwiched so that infrastructure wraps every outcome, matching precedes
policy, and authentication precedes policy evaluation:

```
serverHandler =
  infraChain(                       // RequestID, trustedRealIP, Logger, Recoverer,
                                    // securityHeaders, CORS, rate-limit, otel
    enforcingDispatcher(            // match → policy → conditional auth → authorize
      mux))                         // the routed handlers (no auth/authz middleware
                                    //   inside the groups anymore)
```

- **Infra first (resolves round-3 #2):** the infra middleware is applied *around*
  the dispatcher, so an authorization denial the dispatcher emits still gets a
  request ID, security headers, CORS handling, logging, telemetry, and panic
  recovery. Infra middleware is removed from the mux itself and lives only here.
- **enforcingDispatcher** per request:
  1. **Match into a private context** `matchCtx := chi.NewRouteContext();
     if !mux.Match(matchCtx, method, path)` → `mux.ServeHTTP(w, r)` so chi returns
     the correct 404 / 405; CORS preflight is handled by infra CORS before this.
     `matchCtx` is used **only** for policy lookup and reading URL params
     (`matchCtx.URLParam(IDParam)`); it is **never** attached to the dispatched
     request — chi reuses a pre-existing `RouteCtxKey` and would otherwise
     double-populate/duplicate params (`mux.go` ServeHTTP checks for it). This
     resolves round-4 #2.
  2. `policy := registry.Lookup(method, matchCtx.RoutePattern())`.
     **No registry entry → unregistered-route handling (toggle below).**
  3. `Public` → dispatch (step 6). Otherwise:
  4. **Authenticate then authorize (resolves round-3 #1):** invoke the *existing*
     `auth.Middleware` around an authorization continuation, so the principal is
     populated *before* policy evaluation. The duplicate `r.Use(authMiddleware)` on
     the protected groups is **removed** (auth happens here, once).
     `auth.Middleware` writes its own authentication failures directly
     (`api.WriteError`, `internal/auth/middleware.go:272`) and returns without
     re-entering the dispatcher, so for `Policy.ErrorStyle == "openai"` the
     dispatcher wraps the `auth.Middleware` invocation with
     `openaicompat.OpenAIErrorRewriterMiddleware` (the existing tested pattern) so
     **authentication** denials — missing credentials, invalid token, unknown
     user, invalid gateway key — are OpenAI-formatted too, not only post-auth
     authorization denials (resolves round-5 #1).
  5. The continuation evaluates the policy using the principal (from the auth'd
     request) and the **matched param map from `matchCtx`** (not `chi.URLParam` on
     the request). **Every registered policy always fails closed** on deny /
     authz-error, in both toggle modes (round-4 #1):
     - `Authenticated` → non-nil principal.
     - `PlatformAdmin` → `RequirePlatformAdmin` + Component E session-principal rule.
     - `Permission` → `checker.Check(ResourceType, matchCtx.URLParam(IDParam), Perm, principal)`.
     - `Scopes` (if set) → enforced for scope-limited creds (PAT/gk).
     - `Policy.AllowGatewayKey` **false by default**; a gateway-key principal on a
       route without it is rejected — replaces `RejectGatewayKey`. Only `/openai/v1`
       sets it true.
     - `HandlerEnforced` → pass; handler performs the check (body/multi-resource
       cases only); listed in the table + tested.
     On deny → render in the route's **`Policy.ErrorStyle`** (`default` JSON via
     `api.WriteError`, or `openai` for `/openai/v1`) so the OpenAI error contract
     holds even for auth/authz denials (resolves round-3 #1); `/openai/v1` keeps
     its response-rewriter for handler output.
  6. On allow → `mux.ServeHTTP(w, rAuthed)` where `rAuthed` carries the principal
     but **no** `RouteCtxKey`, so chi allocates and populates its own routing
     context exactly as a normal request would (round-4 #2). Policy evaluation
     never depends on the dispatch context. Nested mounts, wildcards, `HEAD`, and
     405 are handled by chi's own matcher and covered by tests (round-3 #6).
- **Unregistered-route toggle** `CHATPLATFORM_AUTHZ_UNREGISTERED_ROUTE=deny|log`
  (default `log` for one release) applies **only to the missing-registry-entry
  case**, never to real policy denials (resolves round-4 #1): `log` → log the
  omission and delegate; `deny` → 403. Registered-policy authentication, ReBAC,
  scope, gateway-key, and step-up denials **always** fail closed regardless of this
  setting.
- **Tests:** (a) a real session through the *complete* production stack reaches an
  allowed handler; (b) a dispatcher-generated 403 still carries request ID +
  security headers (round-3 #2); (c) a raw-`r.Get` route with no policy → 403 in
  `deny` mode, handler never ran (round-2 #2); (d) an `/openai/v1` denial is
  OpenAI-formatted; (e) nested-mount / wildcard / `HEAD` / 405 resolve correctly;
  (f) **a non-admin on a `PlatformAdmin` route is denied even in `log` mode**
  (round-4 #1); (g) handler-observed route pattern + repeated/nested URL params
  equal normal chi dispatch (round-4 #2); (h) on `/openai/v1`, **authentication**
  failures (missing credentials, invalid token, unknown user, invalid gateway key)
  are OpenAI-formatted, not just post-auth authorization denials (round-5 #1).
- `Authenticated` allowlist (round-5 #2): the manifest test fails a route declared
  `Authenticated` with no allowlist entry; each entry names an isolation test.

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
(`403 STEP_UP_UNSUPPORTED`), not told to step up indefinitely.

"Sensitive" is defined **exactly by the route policy table below** (which is the
authoritative, mechanically-checked source — resolves round-3 #5). The criterion
the table applies: step-up is required for **credential/secret handling,
irreversible actions, SSRF/endpoint-boundary changes, credential minting, or
pricing changes**. Deliberately *not* sensitive (reversible operational actions,
`PlatformAdmin` without step-up): user suspend/activate, provider enable/disable
and model refresh, guardrail and budget administration, gateway-key revocation,
moderation resolution, and admin profile edits. Read-only admin endpoints are
`PlatformAdmin` without step-up. Where the earlier prose and the table disagreed,
**the table wins**.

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

- Step-up completion (consume state **and** refresh session) is a **single atomic
  store operation**, resolving the storage/atomicity gaps (round-3 #3, #4):

  ```go
  // StepUpStore backs the pending step-up state; Postgres in scaled mode, memory in dev.
  type StepUpStore interface {
      // Begin persists a single-use state record bound to sessionID + expectedSub.
      Begin(ctx, state, sessionID, expectedSub, returnTo string, ttl time.Duration) error
      // Complete atomically consumes the state and refreshes the session's auth
      // freshness iff the fresh identity matches. Returns returnTo on success.
      Complete(ctx, state, freshSub string, authTime time.Time, acr string) (returnTo string, err error)
  }
  ```

  **Postgres** `Complete` runs in **one transaction**:
  1. `DELETE FROM step_up_states WHERE state=$1 AND expires_at > now()
     RETURNING session_id, expected_sub, return_to` — atomic single-use consume
     (concurrent callbacks can't both get a row); no row → error (invalid/expired/
     replayed).
  2. reject if `expected_sub != freshSub` (rolls back → state not consumed).
  3. **Read-modify-write** the session so JSON stays byte-compatible with the
     app's own serializer (resolves round-4 #5 — avoids hand-built JSON via
     `jsonb_set`): `SELECT data FROM sessions WHERE id=$sessionID AND expires_at >
     now() FOR UPDATE`; `json.Unmarshal` into `SessionData`; reject if
     `data.UserSub != freshSub`; set `AuthTime`/`Acr`; `json.Marshal`; `UPDATE
     sessions SET data=$json WHERE id=$sessionID`. Zero rows selected → error.
     (`UserSub` lives inside the `data` JSONB — the table is
     `id/data/created_at/expires_at`, no `user_sub` column, round-3 #3.)
  4. commit → return `return_to`.

  Because consume + refresh share one transaction, either both apply or neither
  does (resolves round-3 #4); on any failure the state is **not** consumed and no
  freshness change occurs. **Memory** store does the same steps under its mutex.
  A new migration adds `step_up_states(state PK, session_id, expected_sub,
  return_to, expires_at, created_at)` with an `expires_at` index. Expired rows are
  reaped **opportunistically** on each `Begin` (`DELETE FROM step_up_states WHERE
  expires_at < now()` — cheap via the index), which is the **sole** cleanup
  mechanism (resolves round-5 #4 and round-6 #1: there is no existing periodic
  session-cleanup worker — the postgres session store only deletes on logout —
  so this doc does not rely on one; step-up initiation happens often enough that
  opportunistic cleanup keeps the table bounded). A test round-trips a refreshed session back through `json.Unmarshal`
  to confirm `AuthTime` (RFC3339Nano / timezone) survives (round-4 #5).

  `SessionStoreInterface` is unchanged for the general path; `StepUpStore` is a
  separate, small interface so `SessionData`/the OAuth token are never exposed.

### Flow (#3) with identity binding (resolves round-2 #1)

- **Initiation endpoint** `GET /api/v1/auth/step-up` (session-authenticated):
  generates OAuth `state`, calls `StepUpStore.Begin(state, sessionID, UserSub,
  return_to, ttl)` — record **bound to session id + expected subject**, with a
  **validated same-origin `return_to`** (path-only; reject absolute/off-origin —
  open-redirect protection), and returns the Keycloak authorization URL built with
  `oidc.MaxAge(0)` + `prompt=login`. Middleware never fabricates an AuthCodeURL.
- **Enforcement**: `RequireStepUp(maxAge)` (driven by `Policy.StepUp`) returns
  `401 STEP_UP_REQUIRED` with `{ "step_up_url": ".../auth/step-up?return_to=..." }`
  when `now - AuthTime > maxAge` (default 5 min, `CHATPLATFORM_ADMIN_STEPUP_MAX_AGE`)
  or `AuthTime` is zero (fail-closed).
- **Callback dispatch** is deterministic and needs **no non-consuming lookup**
  operation on `StepUpStore` (resolves round-5 #3):
  1. If the incoming `state` equals the login `oauth_state` cookie → the existing
     **login** flow (unchanged).
  2. Otherwise treat it as **step-up**: exchange the code, verify the fresh ID
     token, require `auth_time` recent and **not unreasonably in the future**
     (small skew), then call `StepUpStore.Complete(state, freshSub, authTime,
     acr)`, which (per the store section) **atomically** consumes the single-use
     state, rejects unless `expected_sub == freshSub == session.UserSub`, and
     refreshes the session's `AuthTime`/`Acr` in one transaction — so a different
     or non-admin identity cannot refresh an admin session (round-2 #1). On success
     redirect to the validated `return_to`.
  3. An unknown/expired state → `Complete` returns an error → `INVALID_STATE`; the
     state is not consumed and the session is unchanged.
  `StepUpStore` therefore exposes only `Begin` and `Complete` (no public lookup).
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
| PUT | /api/v1/admin/users/{userId}/profile | no | any admin |
| GET | /api/v1/admin/audit | no | any admin |
| GET | /api/v1/admin/system/{key} | no | any admin |
| PUT | /api/v1/admin/system/{key} | yes | session |
| GET | /api/v1/admin/usage/by-user\|by-workspace\|by-cost-center\|by-model\|by-time | no | any admin |
| GET | /api/v1/admin/usage/export | no | any admin |
| GET | /api/v1/admin/budgets | no | any admin |
| PUT | /api/v1/admin/budgets/{userId} | no (audited; see TM-028) | any admin |
| POST | /api/v1/admin/budgets/{userId}/override | no | any admin |
| GET | /api/v1/admin/budgets/{userId}/overrides | no | any admin |
| GET | /api/v1/admin/budgets/scoped | no | any admin |
| PUT | /api/v1/admin/budgets/scoped | no (audited; see TM-028) | any admin |
| DELETE | /api/v1/admin/budgets/scoped/{budgetId} | no | any admin |
| GET | /api/v1/admin/budgets/scoped/{scopeType}/{scopeId}/spend | no | any admin |
| POST | /api/v1/admin/gateway-keys | yes (mints credential) | session |
| GET | /api/v1/admin/gateway-keys | no | any admin |
| DELETE | /api/v1/admin/gateway-keys/{keyId} | no (revoke = safety-increasing) | any admin |
| POST | /api/v1/admin/guardrails | no | any admin |
| GET | /api/v1/admin/guardrails | no | any admin |
| PUT | /api/v1/admin/guardrails/{guardrailId} | no | any admin |
| DELETE | /api/v1/admin/guardrails/{guardrailId} | no | any admin |
| GET | /api/v1/admin/moderation | no | any admin |
| PATCH | /api/v1/admin/moderation/{id} | no | any admin |
| GET | /api/v1/mcp/config/allowed-hosts | no | any admin |
| PUT | /api/v1/mcp/config/allowed-hosts | yes (SSRF boundary) | session |

The table is **authoritative and mechanically verified** (resolves round-3 #5):
Component D's manifest test asserts that the set of `PlatformAdmin` routes found by
walking the real router equals the set of rows here (method+path), so a new admin
route or a drifted step-up flag fails CI. Note `/admin/moderation*` is currently
protected by inline group-claim checks (no `AdminOnly` middleware) — migrating it
into the registry is part of Component B's consolidation.

`GET /api/v1/admin/messages/deleted` has a registration method
(`RegisterAdminMessageRoutes`) but is **not mounted** in `cmd/server/main.go`, so
it is deliberately **excluded** from this table (round-4 #4). Mounting it is a
product decision out of scope here; if it is later mounted it must be added as
`PlatformAdmin`, no step-up.

Non-admin, resource-scoped routes are **not** in the step-up scope and use
`Permission`/`HandlerEnforced`, not `PlatformAdmin`: `/mcp/servers*` (workspace/
`mcp_server` authz) and feedback vote/flag routes (`conversation` authz). They are
enumerated in the manifest with their `Permission` policy or listed as
`HandlerEnforced` with a handler test.

## TM-004 Phase B addendum (2026-09-01)

**Platform-admin provisioning is fully decoupled from Keycloak:**

- Platform admins are provisioned **out-of-band** via `cmd/platform-admin` (grant/revoke/list subcommands), with every mutation audited to the audit log. Operator credentials (SpiceDB write token + database access) are required; no HTTP endpoint.
- Break-glass platform:system#bootstrap_admin@user tuples are seeded from `CHATPLATFORM_BOOTSTRAP_ADMINS` and reconciled at startup (`EnsurePlatformAdmins` in `internal/authz`), ensuring the config value is the authoritative break-glass inventory.
- The Keycloak `platform-admins` group **no longer confers platform admin**. Group-derived `platform:system#admin@team:<id>#member` tuples are reconciled away at every startup, stripping stale group authority from upgraded deployments.
- MFA step-up (`CHATPLATFORM_ADMIN_STEPUP_MIN_ACR`) is **mandatory-by-policy** for sensitive admin actions (provider secrets, user delete, system config changes, credential minting, pricing changes, SSRF boundary changes). It is a **control** protecting against stolen sessions and operator error, not an independent source of admin authority — authorization is always via ReBAC tuples (admin or bootstrap_admin relations).
- **Note:** UI visibility of effective admin authority should derive from the ReBAC tuples (not the stale `platform-admins` group claim). This requires a follow-up that surfaces the platform:system#administer permission check in the UI context.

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
- Middleware topology (round-3 #1, #2): a real session through the **complete
  production stack** reaches an allowed handler; a dispatcher 403 still carries a
  request ID + security headers; an `/openai/v1` auth/authz denial is
  OpenAI-formatted; a gateway-key principal is rejected on a non-`/openai/v1`
  route.
- Step-up store (round-3 #3/#4, round-4 #5): `Complete` on the postgres store
  refreshes the session via `SELECT ... FOR UPDATE` → `json.Unmarshal` →
  set `AuthTime`/`Acr` → `json.Marshal` → `UPDATE`, all in the state-consuming
  transaction; concurrent `Complete` on the same state → exactly one succeeds;
  refresh-failure leaves state unconsumed; a refreshed session round-trips through
  `json.Unmarshal` with `AuthTime` intact.
- Routing edge cases (round-3 #6): nested mount, wildcard, `HEAD`, and
  method-not-allowed resolve to the correct policy / 404 / 405.
- Manifest completeness (round-3 #5): the walked `PlatformAdmin` route set equals
  the policy table; adding an unlisted admin route fails.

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
| 1 | Writer gate acts after mutation | Enforcement moved **pre-handler** via the dispatcher; writer wrapper is diagnostic-only (Component C). |
| 2 | `RequireScope` is a no-op for session/OIDC | `Scopes` is a separate credential-constraint axis; it never satisfies the `Authz` axis (Component C). |
| 3 | Step-up flow incomplete | Full flow: initiation endpoint with correlated single-use TTL state, validated same-origin `return_to`, callback distinguishes login/step-up and updates the session; session data plumbed to context (Component E). |
| 4 | Admin principals vs step-up | Sensitive mutations restricted to session-authenticated humans; other principals get `403 STEP_UP_UNSUPPORTED` (Component E). |
| 5 | `AdminOnly` can't get a checker | ~~`RequireAdmin(checker)` factory~~ **SUPERSEDED by round-4 #3**: no `RequireAdmin` middleware; the registry `PlatformAdmin` policy is the sole admin gate and `RequirePlatformAdmin` is the shared primitive (Component B). |
| 6 | Break-glass not reversible / IdP claim | Bootstrap reconciles the dedicated `bootstrap_admin` relation; IdP-independence claim narrowed to authorization-not-authentication (Component A). |
| 7 | Manifest ≠ enforcement; router not testable | Single registry drives enforcement AND the manifest; router assembly extracted to `buildRouter` for CI across capability combos (Components C, D). |
| 8 | Writer wrapper interface contract | Wrapper demoted to diagnostic; if retained, forwards `Flusher`/`Hijacker`/`Pusher`/`ReaderFrom` via `ResponseController` (Component C). |

### Round 2

| # | Finding | Resolution |
|---|---|---|
| 1 | Step-up doesn't bind new identity to session | Callback requires fresh `sub` == state-bound subject == session `UserSub`, session still session-auth, `auth_time` recent & not-future, consumed atomically with the session refresh in `StepUpStore.Complete`; different-user test added (Component E). |
| 2 | Omission backstop bypassable via raw `r.Get` | Enforcement is a dispatcher between infra and the mux (match → policy → auth → authorize → delegate), so registration style can't bypass it; runtime bypass test added (Component C). |
| 3 | "Provenance-tagged" tuples unsupported | Dedicated `bootstrap_admin` relation reconciled in isolation; `admin` grants untouched (Component A). |
| 4 | `Authenticated` escape hatch | Narrow semantics (own-principal / non-sensitive-global only); every such route in the table + a test proving no cross-principal access (Component C). |
| 5 | Sensitive-admin coverage ambiguous | Explicit route-by-route policy table (method/path/step-up/auth) for all admin + platform-global MCP routes. |
| 6 | Full mutable `SessionData` in context | Immutable `StepUpSession{ID,UserSub,AuthTime,Acr}` value in context; step-up completion via the separate `StepUpStore` so the OAuth token is never exposed (Component E). |

### Round 3

| # | Finding | Resolution |
|---|---|---|
| 1 | Dispatcher runs before authentication; must preserve OpenAI rewriter | Explicit topology `infra → match/policy → conditional auth → authorize → handler`; the existing `auth.Middleware` runs inside the dispatcher before policy eval and the duplicate group auth middleware is removed; denials render in `Policy.ErrorStyle` (openai for `/openai/v1`); gateway-key restriction becomes `Policy.AllowGatewayKey`; real-stack integration test (Component C). |
| 2 | Outer wrapper skips infra middleware on denials | Infra middleware wraps the dispatcher, so denials still get request ID / security headers / CORS / logging / telemetry / recovery; test asserts a 403 carries them (Component C). |
| 3 | Session update references a nonexistent `user_sub` column | The sessions table is `id/data/created_at/expires_at` (no such column); step-up refresh is a read-modify-write of the `data` JSONB (`SELECT ... FOR UPDATE`, unmarshal, check `UserSub`, marshal, update) inside the tx (Component E). |
| 4 | State consume + session refresh not jointly atomic | Single `StepUpStore.Complete` runs consume (`DELETE ... RETURNING`) + refresh in **one transaction**; either both apply or neither; new `step_up_states` table (Component E). |
| 5 | Route table incomplete / contradicts definition | Table completed (adds profile, budgets/scoped, guardrails, usage reads); "sensitive" prose reconciled to the table; table declared authoritative + checked against `chi.Walk` (Component E, table, Component D). |
| 6 | Match-context propagation unspecified | Dispatcher uses a private match context for policy lookup + URL params and lets `mux.ServeHTTP` build its own routing context for dispatch (see round-4 #2); nested-mount / wildcard / `HEAD` / 405 covered by tests (Component C). |

### Round 4

| # | Finding | Resolution |
|---|---|---|
| 1 | `log` mode bypasses real denials | Toggle renamed `CHATPLATFORM_AUTHZ_UNREGISTERED_ROUTE=deny|log` and scoped **only** to the missing-registry-entry case; all registered-policy denials (auth, ReBAC, scope, gateway-key, step-up) always fail closed; test: non-admin denied in `log` mode (Component C). |
| 2 | Reusing matched chi context for dispatch is unsafe | Two contexts: a private `matchCtx` for policy lookup + URL params (never attached to the dispatched request), and the authenticated request without `RouteCtxKey` so `mux.ServeHTTP` builds its own; test asserts handler-observed pattern/params equal normal dispatch (Component C). |
| 3 | `RequireAdmin` vs registry = two sources of truth | Registry `PlatformAdmin` is the **sole** route-level admin gate; `AdminOnly`/inline group checks removed from registered routes; only `RequirePlatformAdmin` remains as the shared primitive; no `RequireAdmin` middleware (Component B). |
| 4 | Table lists an unmounted route | `/admin/messages/deleted` is not mounted in `main.go`; excluded from the authoritative table with a note (Component table). |
| 5 | JSON time round-trip fragility | Session refresh is a read-modify-write via `json.Unmarshal`/`Marshal` (not hand-built `jsonb_set`); a test round-trips `AuthTime` (RFC3339Nano/timezone) (Component E). |

### Round 5

| # | Finding | Resolution |
|---|---|---|
| 1 | OpenAI auth errors can't use `Policy.ErrorStyle` | For `ErrorStyle=="openai"` the dispatcher wraps the `auth.Middleware` invocation in `openaicompat.OpenAIErrorRewriterMiddleware`, so authentication failures (missing creds, invalid token, unknown user, invalid gateway key) are OpenAI-formatted; tests cover each (Component C). |
| 2 | `Authenticated` inventory absent | Requirement changed to a code-owned allowlist in `routeauthz` (justification + isolation-test name per route), enforced by the manifest test — not a hand-maintained spec table (Component C). |
| 3 | Callback classification lacks an interface op | Deterministic dispatch: login-cookie match → login; else exchange+verify then `StepUpStore.Complete`; unknown/expired → `INVALID_STATE`. No non-consuming lookup; `StepUpStore` stays `Begin`/`Complete` (Component E). |
| 4 | Expired step-up records never cleaned | Opportunistic `DELETE ... WHERE expires_at < now()` on `Begin` + the existing periodic session-cleanup ticker, via the `expires_at` index (Component E). |
| 5 | Stale test description | Testing section updated to the read-modify-write (`SELECT ... FOR UPDATE`) design (Testing). |
