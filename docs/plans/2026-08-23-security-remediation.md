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

### Out of Scope / Follow-ups

- **`gk_` middleware wiring** — the gateway-key auth path is still not wired in production (`auth.Middleware` is constructed without a gateway-key store). This remediation fixes the *binding logic* so it is correct when the feature is enabled; enabling the feature (SA identity, rotation, scopes) remains the Phase 9 work described in docs/plans/2026-04-28-gateway-governance-surfaces.md.
- **MCP DNS-rebinding integration test** — the dial-time guard is covered by a unit test (`TestNewSafeHTTPClient_BlocksAtDialTime`). A rebinding-specific integration test needs `safeDialContext` to accept an injectable resolver (small refactor); deferred.
- **`guardrail#apply` schema cleanup** — with the per-principal gate removed, `permission apply = manage` on the `guardrail` definition in `deploy/dev/spicedb/schema.zed` is now vestigial. Left in place (harmless; `manage` still gates CRUD) pending a schema pass; no live-SpiceDB re-apply was required by this remediation.
- **Guardrail nil-workspace coverage** — user-personal / service-account requests (no workspace) bypass guardrails, since guardrails are workspace-scoped by schema. Documented limitation, not addressed here.

## Requirements Touched

| Requirement | Status After This Plan | Notes |
|-------------|------------------------|-------|
| `AGW-R6` (guardrail) | Enforcement now actually live at runtime | Corrects docs/plans/2026-04-28-gateway-governance-surfaces.md, which marked this COMPLETE while the stage was unwired. `apply` per-principal gate removed as misdesigned. |
| `AGW-R6` (gateway_key) | Workspace binding logic corrected (pre-enablement) | `gk_` middleware path still unwired; enabling remains Phase 9. |

## Tasks (all merged to `main`)

| # | Change | Commit | Key files | Tests |
|---|--------|--------|-----------|-------|
| 1 | MCP SSRF (unspecified + rebinding pinning) & test-connection authz | `89996f5` | `internal/mcpctrl/proxy.go`, `test_connection.go`, `handler.go`, `internal/mcp/session_factory.go` | `ssrf_validate_test.go`, `proxy_dial_test.go`, `handler_test.go` |
| 2 | Escape backslash in SpiceDB ObjectId encoding | `fd77947` | `internal/platform/aigateway/deployment_bootstrap.go` | `deployment_bootstrap_test.go` |
| 3 | Bind gateway keys to their own workspace | `4b9db19` | `internal/openaicompat/handler.go` | `handler_test.go` |
| 4 | Enforce workspace guardrails at runtime (wire stage + CRUD, fix apply, fail-closed) | `a7b0307` | `cmd/server/main.go`, `internal/platform/aigateway/guardrail_stage.go`, `guardrail_adapter.go`, `internal/usage/handler.go` | `guardrail_stage_test.go`, `guardrail_adapter_test.go`, `handler_guardrail_test.go` |
| 5 | End-to-end guardrail enforcement integration test | `61e23a6` | — | `test/integration/aigateway_guardrail_test.go` |

## Verification

Run on the integrated `main` (all five commits present):

- `go build ./...` — clean
- `go vet ./internal/... ./cmd/... ./pkg/...` — clean
- `go test ./...` — all unit tests pass
- Integration suite against the live dev stack (Postgres + SpiceDB + Keycloak):
  - `go test -tags integration -count=1 ./test/integration/...` — all pass, including `TestMCP*` and `TestGuardrailEnforcement_EndToEnd`
- Runtime smoke: server boots with the new pipeline; `/api/v1/admin/guardrails` returns 403 for a non-admin (route mounted + admin-gated), versus 404 for a non-existent control route — confirming the previously-dead CRUD path is live.

## Follow-up Ideas

- Wire the `gk_` middleware path (Phase 9) and add live gateway-key auth tests once SA identity/rotation/scopes are designed.
- Add the resolver-injectable DNS-rebinding integration test for the MCP proxy.
- Schema pass to drop the now-unused `guardrail#apply` permission.
- Consider guardrail coverage for non-workspace (personal / service-account) requests if that threat model matters.
