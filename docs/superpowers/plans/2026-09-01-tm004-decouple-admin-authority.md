# TM-004 Phase B — Decouple platform-admin authority from the group claim (Option 3: defense in depth)

**Authority for this design:** user directive (2026-09-01) — Option 3 (out-of-band ReBAC admin relation + mandatory MFA step-up), with constraints below.

## Decisions (from the directive)
- **Out-of-band ReBAC admin is the authority.** Remove `platform:system#admin@team:<platform-admins>#member`. The Keycloak `platform-admins` group NO LONGER confers platform admin. Group sync continues for ORDINARY teams (workspace membership) — unchanged.
- **Platform admins are managed by an ops CLI** (grant/revoke `platform:system#admin@user:<uuid>`) **plus `CHATPLATFORM_BOOTSTRAP_ADMINS`** (config-owned, break-glass `bootstrap_admin` relation, kept SEPARATE from ordinary admin tuples).
- **Mandatory MFA step-up** for sensitive human-admin actions is RETAINED as protection against stolen sessions / operator mistakes — NOT treated as an independent authority source (a compromised issuer could forge both `groups` and `acr`).
- **CLI uses privileged operator credentials** (direct SpiceDB + DB access via server-class env/config) that are UNavailable to normal application sessions; it is NOT an HTTP route.
- **Grant/revoke are audited.**
- **Service-account administration** uses narrowly-scoped workflows, not a broad MFA bypass — the CLI grants USER admins only; SA platform-admin is out of scope for this CLI.
- **UI visibility** should eventually derive from effective ReBAC authority rather than the `platform-admins` claim (noted as follow-up; not in this phase).

## Tasks

### Task 1 — Stop group-conferred platform admin + reconcile it away
`internal/authz/platform_bootstrap.go` `EnsurePlatformAdmins`:
- REMOVE step 1 (the `platform:system#admin@team:<platform-admins-team>#member` write).
- ADD reconciliation that DELETES any EXISTING `platform:system#admin@team:*#member` tuple bound to the platform-admins team, so upgraded deployments lose the group path (idempotent; if absent, no-op).
- KEEP the `bootstrap_admin@user` reconciliation from config unchanged. Do NOT touch ops-granted `admin@user` tuples (leave them alone — only the team tuple and bootstrap set are reconciled).
- The `teams`/groupsync machinery stays for workspace teams; only the platform-admin team binding is removed.
- Update the doc comment.
- Tests (pgxmock + fake checker): startup removes a pre-existing `admin@team#member` tuple; leaves `admin@user` (ops) tuples; still reconciles bootstrap_admin to the config set.

### Task 2 — Ops CLI: `platform-admin grant|revoke|list`
New `cmd/platform-admin/main.go` (a separate operator binary; NOT wired into the HTTP server):
- Loads config the same way the server does (SpiceDB endpoint/token, DB conn) from env — privileged operator creds.
- `grant <user-uuid>`: write `platform:system#admin@user:<uuid>` via the rebac client; write an audit event (`platform.admin.grant`, actor=`operator:cli`, target user).
- `revoke <user-uuid>`: delete that tuple; audit `platform.admin.revoke`.
- `list`: read `platform:system` relationships, print `admin@user`, `admin@team`, and `bootstrap_admin@user` subjects (so operators can see effective authority).
- Validate the UUID (canonical form via `uuid.Parse(...).String()`, matching runtime subject canonicalization).
- Reuse `internal/rebac` client + `internal/audit` writer + `internal/platform/config`. Do NOT duplicate SpiceDB wiring — reuse runtime/bootstrap helpers where practical.
- Tests: grant writes the correct tuple + audit; revoke deletes it + audit; invalid UUID → error; list formats the three relations.

### Task 3 — Mandatory MFA step-up posture
- Document (in the authz spec + a config comment) that `CHATPLATFORM_ADMIN_STEPUP_MIN_ACR` SHOULD be set in non-dev to require MFA for sensitive admin actions (enforcement already wired in Phase A). 
- In `config.ValidateSecurity` (non-dev), emit a WARNING (not fatal) if `AdminStepUpMinACR` is empty — surfaces the recommended MFA posture without breaking deployments that accept the risk.
- Test: ValidateSecurity warns when min-ACR unset in standard/scaled (assert via a returned/loggable signal if the function supports it; else a unit test on a small helper).

### Task 4 — Docs
- Update `docs/superpowers/specs/2026-08-24-authz-hardening-tm004-tm027-design.md` (or a short addendum) + any admin guide: platform admins are provisioned via `cmd/platform-admin` + `CHATPLATFORM_BOOTSTRAP_ADMINS`, the `platform-admins` Keycloak group no longer grants platform admin, and MFA step-up is mandatory-by-policy for sensitive actions. Note UI-visibility-from-ReBAC as a follow-up.

## Verify
`gofmt -w`, `go build ./...`, `go vet ./...`, `go test ./...` green. Live (dev stack): after Task 1, a user in the `platform-admins` group is NO LONGER platform admin (unless granted via CLI/bootstrap); `cmd/platform-admin grant <uuid>` then makes them admin; `zed`/`RequirePlatformAdmin` reflects it.

## Out of scope (follow-ups)
- UI visibility derived from effective ReBAC authority.
- Service-account platform-admin workflow (narrowly scoped) — separate design.
