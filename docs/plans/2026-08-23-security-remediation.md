# Security Remediation: MCP SSRF, Test-Connection Authz, SpiceDB Encoding, Gateway-Key Binding, Guardrail Enforcement

Created: 2026-08-23
Author: Brian 'redbeard' Harrington <redbeard@redhat.com> (with Claude Opus 4.8)
Status: COMPLETE
Approved: Yes
Worktree: No
Type: Security / Bugfix

## Summary

**Goal:** Remediate the findings from the 2026-08-23 security review (docs/reviews/2026-08-23-security-review.md) and close two governance gaps it surfaced: guardrail enforcement was a no-op, and the gateway-key workspace binding claimed by the gateway-governance-surfaces plan was never actually implemented.

**Outcome:** Five commits merged linearly onto `main` (see Task table). Build, `vet`, full unit suite, and integration suite (against the live dev stack) all pass on the integrated result.

## Scope

### In Scope

- **MCP SSRF hardening** — reject unspecified addresses (`0.0.0.0`/`::`) and defend against DNS rebinding by pinning the validated IP at dial time across all MCP outbound paths (proxy, test-connection, live tool sessions).
- **MCP test-connection authorization** — add the ReBAC check the sibling handlers already carry.
- **SpiceDB ObjectId encoding** — escape backslash so a `\`-containing model/provider/tool ID cannot abort the atomic gateway tuple bootstrap.
- **Gateway-key workspace binding** — enforce the key's workspace in `extractPrincipal` (pre-enablement hardening).
- **Guardrail enforcement** — wire `GuardrailStage` into the production pipeline, wire the CRUD store, fix the inverted `apply` semantics, and fail closed on load error.

### Completed follow-ups (2026-08-23)

- **`gk_` middleware wiring** — DONE (`8831115`). `auth.Middleware` now receives a gateway-key store, gated on `GATEWAY_KEY_HMAC_SECRET` + a Postgres pool (disabled by default; gk_ tokens fall through to OIDC when unset). The admin gateway-key CRUD is mounted via `usage.Handler.WithGatewayKeyStore`. Combined with the binding fix (`4b9db19`), a gk_ key authenticates as its owner and is bound to the key's workspace. **SA-owned keys, rotation, and fine-grained scopes remain Phase 9** (see docs/plans/2026-04-28-gateway-governance-surfaces.md).
- **MCP DNS-rebinding test** — DONE (`c100c29`). Made the resolver injectable (`netResolver`) and added `TestSafeClient_DefeatsDNSRebinding`, which proves a host that validates as public but rebinds to loopback at connect is blocked at dial time.

### Still out of scope / follow-ups

- **Guardrail nil-workspace coverage** — user-personal / service-account requests (no workspace) bypass guardrails, since guardrails are workspace-scoped by schema. Documented limitation, not addressed here.
- **Phase 9 gateway-key features** — SA-owned keys, rotation, fine-grained scopes (see docs/plans/2026-04-28-gateway-governance-surfaces.md). SA-owned keys are blocked on a clientID → UUID resolution mechanism that does not yet exist (no `service_accounts` table).

### Completed follow-ups (2026-08-23, cont.)

- **`guardrail#apply` schema cleanup** — DONE. Removed the vestigial `permission apply = manage` from the `guardrail` definition in `deploy/dev/spicedb/schema.zed` (nothing reads it after the per-principal gate was removed; `manage` still gates CRUD). The running SpiceDB is unaffected until the schema is re-applied (`dev-up`); no re-apply is required for correctness.
- **Gateway-key fine-grained scopes** — DONE. Migration `000052` adds `scopes TEXT[]` to `gateway_keys` (existing rows backfilled to `{chat:read,chat:write}`). `RequireScope` now gates gateway keys in addition to PATs; the middleware populates `principal.Scopes` from the key; the create API accepts/validates scopes against `{chat:read, chat:write}`. A `gk_` key is now limited to its granted scopes rather than the owner's full access. Verified end-to-end: a `chat:read`-only key gets 403 on `/openai/v1/chat/completions` and 200 on `/openai/v1/models`. Unit tests + an integration round-trip (`TestGatewayKeyScopes_RoundTrip`) cover the pgx `text[]` path.

## Requirements Touched

| Requirement | Status After This Plan | Notes |
|-------------|------------------------|-------|
| `AGW-R6` (guardrail) | Enforcement now actually live at runtime | Corrects docs/plans/2026-04-28-gateway-governance-surfaces.md, which marked this COMPLETE while the stage was unwired. `apply` per-principal gate removed as misdesigned. |
| `AGW-R6` (gateway_key) | Binding corrected **and** gk_ auth path now wired (config-gated) | Enabled when `GATEWAY_KEY_HMAC_SECRET` set. SA-owned keys, rotation, scopes remain Phase 9. |

## Tasks (all merged to `main`)

| # | Change | Commit | Key files | Tests |
|---|--------|--------|-----------|-------|
| 1 | MCP SSRF (unspecified + rebinding pinning) & test-connection authz | `89996f5` | `internal/mcpctrl/proxy.go`, `test_connection.go`, `handler.go`, `internal/mcp/session_factory.go` | `ssrf_validate_test.go`, `proxy_dial_test.go`, `handler_test.go` |
| 2 | Escape backslash in SpiceDB ObjectId encoding | `fd77947` | `internal/platform/aigateway/deployment_bootstrap.go` | `deployment_bootstrap_test.go` |
| 3 | Bind gateway keys to their own workspace | `4b9db19` | `internal/openaicompat/handler.go` | `handler_test.go` |
| 4 | Enforce workspace guardrails at runtime (wire stage + CRUD, fix apply, fail-closed) | `a7b0307` | `cmd/server/main.go`, `internal/platform/aigateway/guardrail_stage.go`, `guardrail_adapter.go`, `internal/usage/handler.go` | `guardrail_stage_test.go`, `guardrail_adapter_test.go`, `handler_guardrail_test.go` |
| 5 | End-to-end guardrail enforcement integration test | `61e23a6` | — | `test/integration/aigateway_guardrail_test.go` |
| 6 | DNS-rebinding defeated at dial time (injectable resolver) | `c100c29` | `internal/mcpctrl/proxy.go` | `proxy_dial_test.go` |
| 7 | Wire gateway-key (gk_) auth path in production | `8831115` | `cmd/server/main.go`, `internal/usage/handler.go` | `middleware_gateway_key_test.go`, `handler_gateway_key_wiring_test.go` |

## Verification

Run on the integrated `main` (all five commits present):

- `go build ./...` — clean
- `go vet ./internal/... ./cmd/... ./pkg/...` — clean
- `go test ./...` — all unit tests pass
- Integration suite against the live dev stack (Postgres + SpiceDB + Keycloak):
  - `go test -tags integration -count=1 ./test/integration/...` — all pass, including `TestMCP*` and `TestGuardrailEnforcement_EndToEnd`
- Runtime smoke: server boots with the new pipeline; `/api/v1/admin/guardrails` returns 403 for a non-admin (route mounted + admin-gated), versus 404 for a non-existent control route — confirming the previously-dead CRUD path is live.

## Follow-up Ideas

- Remaining Phase 9 gateway-key features: SA-owned keys (clientID → UUID resolution) and rotation (fine-grained scopes done — see below).
- Confine `gk_` keys to the `/openai/v1` surface entirely (today a `gk_` token can also reach the owner's regular app routes that lack `RequireScope`). Scopes limit the scope-guarded routes; a surface/audience restriction would fully contain integration keys.
- Consider guardrail coverage for non-workspace (personal / service-account) requests if that threat model matters.
- **Discovered (pre-existing) bug:** the guardrail tuple bootstrap and `seedGuardrailTuples` write `guardrail#admin@workspace:<ws>`, but the `guardrail#admin` relation only permits `user | service_account | team#member` — SpiceDB rejects the write (`subjects of type workspace are not allowed on relation guardrail#admin`). `guardrail#manage` still resolves via the `workspace->manage` arrow, so enforcement is unaffected, but the admin-tuple write always fails (log noise + a wasted write). Fix: drop the `admin@workspace` tuple (redundant with the workspace arrow) or change the `admin` relation to accept a workspace subject.
