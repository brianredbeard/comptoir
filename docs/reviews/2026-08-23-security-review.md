# Security Review: MCP Proxy, AI Gateway, Auth Surfaces

**Reviewer:** Security Review (multi-agent finder + adversarial false-positive filtering)
**Date:** 2026-08-23
**Scope:** Branch changes accumulated ahead of `origin/main` (aigateway, auth/authz, mcpctrl, openaicompat, usage, RAG sidecar, SQL, web frontend)
**Remediation plan:** docs/plans/2026-08-23-security-remediation.md
**Status:** COMPLETE — all confirmed findings fixed and merged to `main`

---

## Method

Five parallel finders scoped by subsystem (auth/authz; aigateway+usage; mcpctrl SSRF+openaicompat; python sidecar+SQL; HTTP handlers+sharing+frontend). Each candidate finding was then independently re-verified by a separate adversarial pass instructed to refute it; only findings surviving with confidence ≥ 8 were treated as confirmed vulnerabilities. Lower-confidence-but-real code defects surfaced during the sweep are recorded below as hardening items.

Confidence scale: 1–10. "Fixed in" references the commit on `main`.

---

## Confirmed findings (fixed)

### S1 — SSRF: unspecified address bypasses loopback block
- **Severity:** Medium · **Confidence:** 8 · **Category:** ssrf (attacker-controlled host)
- **Location:** `internal/mcpctrl/proxy.go` (`validateEndpoint`)
- **Detail:** `validateEndpoint` blocked loopback, link-local, and RFC1918/ULA ranges but not `0.0.0.0` / `::`. On Linux, `connect(0.0.0.0)` routes to `127.0.0.1`, defeating the loopback block. A workspace admin (`workspace:manage_integrations`) could point an MCP `endpoint_url` at `http://0.0.0.0:<port>/` to reach a loopback-only service on the gateway host.
- **Fix:** `checkIP` now also rejects `ip.IsUnspecified()`. **Fixed in `89996f5`.**

### S2 — SSRF: DNS rebinding (resolve-then-connect TOCTOU)
- **Severity:** Medium · **Confidence:** 7 · **Category:** ssrf (TOCTOU)
- **Location:** `internal/mcpctrl/proxy.go`, `internal/mcpctrl/test_connection.go`, `internal/mcp/session_factory.go`
- **Detail:** The pre-flight check resolved DNS once, but the HTTP transport re-resolved at connect time. A host under attacker DNS control could return a public IP at validation and a loopback/internal IP at connect.
- **Fix:** Added `NewSafeHTTPClient`/`NewSafeTransport` with an IP-pinning `safeDialContext` that re-resolves, rejects any blocked IP, and dials a validated IP directly. Wired into `ProxyRequest`, `TestMCPConnection`, and the live tool path in `session_factory.go`. Pre-flight check retained as defense-in-depth. **Fixed in `89996f5`.**

### S3 — Broken access control: `HandleTestConnection` missing ReBAC check
- **Severity:** Medium · **Confidence:** 6 (kept: unambiguous inconsistency, cheap fix) · **Category:** broken-access-control / IDOR
- **Location:** `internal/mcpctrl/handler.go` (`HandleTestConnection`, `POST /mcp/servers/{id}/test`)
- **Detail:** The only `server/{id}` handler with no `authz.RequirePermission` check. It disclosed a server's name and tool inventory, forced an outbound connection, and persisted health status for any server by UUID. Practical cross-workspace exploitation requires leaking an unguessable v4 UUID, hence the reduced confidence, but the missing check was unambiguous.
- **Fix:** Added an `mcp_server:manage` check (`manage = workspace->manage_integrations + admin`), returning `NOT_FOUND` on denial to avoid confirming existence across workspaces. **Fixed in `89996f5`.**

---

## Refuted as live exploits (hardened anyway)

### S4 — Gateway-key workspace binding not enforced
- **Verdict:** REFUTED as a live exploit (confidence 1) — the `gk_` auth path is **dead code** in production (`auth.Middleware` is constructed without a gateway-key store, so no `gk_` token can be validated).
- **Underlying defect (real, pre-enablement):** a workspace-scoped gateway key resolved to the owner's full identity; the request workspace came entirely from the client `X-Workspace-ID` header, and `principal.GatewayKeyWorkspaceID` was never read. Omitting the header dropped to `ModeUserPersonal`, evading the workspace budget scope.
- **Action:** Fixed the binding in `extractPrincipal` before the feature is ever enabled (force the key's workspace, reject a mismatched header, reject an unbound key). **Fixed in `4b9db19`.** Note: the `gk_` middleware path itself remains unwired — see remediation plan follow-ups.

---

## Additional defects found during the sweep (fixed)

### H1 — SpiceDB ObjectId encoder treats backslash as safe
- **Severity:** Low (availability / fail-closed) · **Location:** `internal/platform/aigateway/deployment_bootstrap.go` (`isSpiceDBSafe`)
- **Detail:** `isSpiceDBSafe` listed `\` as an allowed ObjectId byte, but SpiceDB's charset is `a-zA-Z0-9/_|-=+` and `*` (the `\-` in the regex is an escaped hyphen). An ID containing a backslash would pass through unescaped and be rejected on write, aborting the atomic gateway tuple bootstrap and failing all gateway authorization closed — the same failure mode `a7523bb` fixed for `.`/`:`.
- **Fix:** Remove `\` from the safe set so it is escaped (`=5c`). **Fixed in `fd77947`.**

### H2 — Guardrail enforcement was a no-op (control did nothing)
- **Severity:** Medium (missing security control) · **Location:** `internal/platform/aigateway/guardrail_stage.go`, `cmd/server/main.go`, `internal/usage/handler.go`
- **Detail:** `GuardrailStage` was never added to the production pipeline and the guardrail CRUD store was never assigned, so admin-configured content filters / injection detection had zero runtime effect and rules could not even be created. Additionally the stage's per-principal `guardrail#apply` gate resolved to `apply = manage` (admins only) and **skipped** a rule when the requester lacked it — enforcing against admins and bypassing ordinary users, the opposite of intent. On load error the stage failed **open**.
- **Fix:** Wired the stage (last preflight stage) + store adapter; wired the CRUD store; removed the inverted per-principal `apply` gate (guardrails now apply to every request in the workspace); switched load-error handling to fail **closed** (consistent with the budget stage). **Fixed in `a7b0307` + `61e23a6`.**

---

## Areas reviewed and found safe (no change)

- **CORS:** `cmd/server/main.go` uses a static allowlist (`localhost:3000`, `127.0.0.1:3000`) with credentials — origin is not reflected. No reflected-origin-with-credentials bug.
- **Public share links:** `HandlePublicView` rejects non-`public` links (404); authenticated view is behind `authMiddleware`; create/list/revoke/export perform ReBAC `conversation` checks.
- **Frontend XSS:** no `dangerouslySetInnerHTML` / `innerHTML` / `eval` / `new Function` anywhere in `web/src`. Markdown renders through normal JSX (React auto-escapes).
- **OpenAI-compat response store:** `Get` enforces both `PrincipalID` and `WorkspaceID` equality; an attacker-set `X-Workspace-ID` cannot enable cross-user reads because the principal must still own the response.
- **OIDC bearer audience binding, scopeless-PAT denial, session revocation/cookie hardening:** verified correct (these were themselves the security fixes on the branch).
- **SQL:** all reviewed queries parameterized; dynamic fragments only add placeholder positions or draw from switch-allowlists (`DATE_TRUNC`, scope-type). No injection.
- **Python RAG sidecar:** `hmac.compare_digest` auth, fail-closed, no `pickle`/`yaml.load`/`eval`/`subprocess`; ingest uses OS-generated temp paths (no traversal).
- **OIDC token forwarding (MCP):** end-user bearer forwarded only to exact-match allowlisted hosts; third-party endpoints receive only the Vault API key.

---

## Excluded (per review policy)

DoS/resource-exhaustion, rate limiting, secrets-at-rest, path-only SSRF, log spoofing, and lack-of-audit-logs were out of scope for this review.
