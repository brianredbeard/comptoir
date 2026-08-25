# Authorization Hardening: Platform-Admin ReBAC + Step-Up + Authz Backstop (TM-004, TM-027)

Created: 2026-08-24
Status: Draft (awaiting review)
Author: Claude (Opus 4.8) with Brian 'redbeard' Harrington
Scope: Threat-model remediation bucket 1 — authorization hardening

## Summary

Two findings, one coherent change to how the platform authorizes requests:

- **TM-004** — platform-admin authority currently derives *solely* from the
  `platform-admins` Keycloak group claim, checked inline in ≥4 places
  (`admin.AdminOnly`, `feedback` ×2, `mcpctrl` ×3, which also honors a stray
  `"admins"`). No ReBAC relation, no second gate, and drift between call sites.
- **TM-027** — `auth.Middleware` only *authenticates*; every route authorizes
  itself (`RequireScope`, inline ReBAC, `AdminOnly`). Nothing guarantees a route
  authorizes at all, so a handler added without a check is
  unauthorized-by-omission.

Locked design decisions (from brainstorming):
1. TM-004 admin model → **full ReBAC `platform` resource**.
2. TM-004 → **include step-up (re-auth) now** for sensitive admin mutations.
3. TM-027 backstop → **runtime default-deny gate + a route-manifest CI test**.

## Components

### A. SpiceDB `platform` resource (authoritative admin)

Add to `deploy/dev/spicedb/schema.zed` (and the ops-managed prod schema — schema
is applied out-of-band; no in-app `WriteSchema`):

```zed
definition platform {
    relation admin: user | service_account | team#member
    permission administer = admin
}
```

A single well-known object `platform:system` represents the platform. Admin
authority is granted two ways, both ReBAC tuples:

- **Group-derived (steady state):** `platform:system#admin@team:<platform-admins-team>#member`.
  `groupsync` already maintains `team:<id>#member@user:<uid>` for the
  `platform-admins` Keycloak group, so membership changes propagate on login with
  no new sync path.
- **Break-glass bootstrap:** `platform:system#admin@user:<uid>` for a small set of
  UUIDs from `CHATPLATFORM_BOOTSTRAP_ADMINS`, so a first admin exists before any
  group sync and an IdP outage can't lock everyone out.

**Bootstrap** (extend the existing `EnsureGatewayTuples` bootstrap): ensure the
`platform-admins` team row exists, then write
`platform:system#admin@team:<id>#member` and any configured break-glass
`@user:` tuples. Idempotent (touch semantics).

The group claim is now only an *input* that seeds ReBAC, never the runtime gate.

### B. Consolidated `RequirePlatformAdmin` gate

New in `internal/authz`:

```go
// RequirePlatformAdmin returns nil iff the principal has platform#administer.
func RequirePlatformAdmin(ctx context.Context, checker rebac.Checker) error
```

It resolves the principal from context and calls
`checker.Check(platform:system, administer, <subjectType>:<id>)`, fail-closed on
error or nil checker. `admin.AdminOnly` is reimplemented on top of it, and the
inline `platform-admins` (and `"admins"`) group checks in `feedback` and
`mcpctrl` are replaced with calls to it. Single source of truth; the `"admins"`
inconsistency is removed.

### C. Runtime authorization backstop (default-deny by omission)

Goal: a request that authenticates but reaches the response body without any
authorization decision is denied, not served.

- A middleware `authz.Gate` on the authenticated API groups puts a mutable
  `*Decision` in the request context and wraps the `ResponseWriter`.
- The authorization primitives record success on that decision:
  `RequirePermission`, `RequireScope`, `RequirePlatformAdmin`, plus explicit
  `authz.MarkAuthorized(ctx)` (for handlers whose safety comes from ownership
  already established) and `authz.MarkPublic(ctx)` (deliberately public routes).
- Enforcement is **pre-write**: the wrapped `ResponseWriter`'s first
  `WriteHeader`/`Write` checks the decision; if none is recorded it writes `403
  FORBIDDEN` ("authorization check missing") and drops the handler's output, and
  logs at error with the route pattern. Enforcing at first-write (not after the
  handler returns) works for streaming/SSE too, since handlers call a `Require*`
  before emitting.
- Public API routes (`/capabilities`, `/openapi.json`) sit outside the gate or
  call `MarkPublic`.

Failure mode is fail-closed and *loud* (logged with the route), so a
mis-instrumented handler surfaces immediately in dev/CI.

### D. Route-manifest CI test

A test uses `chi.Walk` over the fully-mounted router and asserts every route is
classified in an explicit manifest map keyed by `METHOD path` → one of
`public | authorized | admin`. An unclassified route fails the test, forcing a
conscious authorization decision when routes are added. This is static
defense-in-depth complementing the runtime gate.

### E. Step-up authentication for sensitive admin mutations

"Sensitive" = admin writes that change security posture: provider
create/update/delete (credential-bearing), user status changes, platform config
changes, gateway-key minting, guardrail/budget admin. (Read-only admin lists are
not gated.)

- **Capture** `auth_time` (and `acr`) into `SessionData` at login: add to
  `OIDCClaims` and persist on session create (callback already verifies the ID
  token via `Verifier.Verify`).
- **Enforce** with `auth.RequireStepUp(maxAge)` wrapping sensitive admin routes:
  if `now - session.AuthTime > maxAge` (default 5 min, `CHATPLATFORM_ADMIN_STEPUP_MAX_AGE`),
  respond `401 STEP_UP_REQUIRED` with a JSON body carrying a re-auth URL
  (`OAuth2Config.AuthCodeURL(state, oidc.MaxAge(0)` / `oauth2.SetAuthURLParam("prompt","login")`).
- **Re-auth** reuses the existing callback; it refreshes `auth_time` on the
  session. Frontend redirects on `STEP_UP_REQUIRED`, then retries.

## Testing

- `RequirePlatformAdmin`: allow when ReBAC returns true; deny on false/error/nil.
- `authz.Gate`: (a) no decision → 403 at first write; (b) `RequirePermission`
  success → passes; (c) `MarkPublic` → passes; (d) streaming handler that
  authorizes then writes → passes.
- Route manifest: unclassified route → test fails (self-test with a temp router).
- Step-up: stale `auth_time` → 401 `STEP_UP_REQUIRED` with re-auth URL; fresh →
  passes; missing `auth_time` treated as stale (fail-closed).
- Bootstrap seeding: tuples written idempotently; break-glass admin authorized
  with no group.

## Rollout, risks, migration

- **Schema first:** the `platform` definition must be applied to SpiceDB before
  the new binary deploys (ops runbook; dev stack loads `schema.zed`). Until the
  tuple exists, `RequirePlatformAdmin` fails closed → configure
  `CHATPLATFORM_BOOTSTRAP_ADMINS` to avoid lockout.
- **Runtime gate is the riskiest piece:** a legitimately-public or
  ownership-only handler that never calls a `Require*` would start returning 403.
  Mitigations: the manifest test enumerates every route before merge; `MarkPublic`
  /`MarkAuthorized` are explicit escape hatches; roll out the gate in
  "log-only" mode first (`CHATPLATFORM_AUTHZ_GATE=log|enforce`) to observe
  omissions in staging before enforcing.
- **Step-up** changes the admin UX (occasional re-auth); the 5-min window and a
  clear `STEP_UP_REQUIRED` contract keep it predictable.

## Out of scope

- Hardening the Keycloak group→claim mapper itself (IdP/ops configuration).
- Re-architecting per-resource workspace authorization (unchanged).
- MFA/`acr` *enforcement* policy beyond capturing the claim (captured now; a
  specific acr requirement can be layered onto `RequireStepUp` later).

## Suggested implementation order (one commit each)

1. Schema `platform` definition + bootstrap seeding + `CHATPLATFORM_BOOTSTRAP_ADMINS`.
2. `RequirePlatformAdmin`; migrate the 4 inline checks; reimplement `AdminOnly`.
3. `authz.Gate` + `Decision` recording in the primitives; wire into route groups (log-only default).
4. Route-manifest CI test.
5. Step-up: capture `auth_time`, `RequireStepUp`, apply to sensitive admin routes, `STEP_UP_REQUIRED` contract.
