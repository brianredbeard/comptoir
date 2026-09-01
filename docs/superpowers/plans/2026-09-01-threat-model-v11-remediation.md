# Threat Model v1.1 Remediation Program

**Source:** `docs/reviews/threat-model-2026-09-01-verification.md` (v1.1, CONFIDENTIAL/gitignored).
**Basis:** reconciled against the CURRENT tree on `security/authz-hardening-phase2b2` (the v1.1 report's "open" list was partly stale — several items are already in `main`).

## Reconciled status (current code)

**Already RESOLVED (no work):** TM-008, TM-010, TM-011, TM-012, TM-022, TM-026, TM-028, TM-030, TM-032.

**OPEN:** TM-001, TM-004 (root-cause), TM-007, TM-018, TM-019, TM-021, TM-033.
**PARTIAL:** TM-006, TM-013, TM-015, TM-016, TM-023, TM-025, TM-034.

## Execution order (each phase = design-if-needed → implement → review → checkpoint)

### Phase A — Step-up efficacy + `step_up_states` hardening (TM-033, TM-034) — BOUNDED, in progress
Completes the step-up work already on this branch. No new architecture.
- **Distinct step-up-completed marker:** add `SessionData.StepUpAt`; the step-up callback sets `StepUpAt` (login sets only `AuthTime`); `RequireStepUp` checks `StepUpAt` freshness (+future-skew, zero → deny) instead of `AuthTime`. Fixes "ordinary login satisfies step-up."
- **Extend coverage:** set `StepUp:true` on the destructive admin mutations currently ungated (user suspend/activate/profile, provider enable/refresh, gateway-key delete, all guardrail mutations, all budget mutations, moderation resolve). (Overrides the spec's "reversible → no step-up" calls — authorized by the review.)
- **acr wiring:** `CHATPLATFORM_ADMIN_STEPUP_MIN_ACR` (optional); `RequireStepUp` enforces `su.Acr` meets it when set. Default empty = require the ceremony but no specific ACR.
- **TM-034:** per-session cap on outstanding `step_up_states` (Begin deletes this session's prior rows before insert → ≤1/session); the least-privilege grant is folded into TM-007.

### Phase B — TM-004 root-cause decouple — NEEDS DESIGN + APPROVAL
Admin authority currently derives from the `platform-admins` group claim via `groupsync` → `platform:system#admin`. Decouple so a token claim alone cannot confer platform admin: options — (a) stop groupsync from conferring platform-admin; require an out-of-band ReBAC `admin` grant (ops/CLI), like `bootstrap_admin` but not break-glass-only; (b) require step-up-with-MFA (`acr`) as a mandatory second factor for the authority decision. Design doc + approval before coding (changes admin provisioning).

### Phase C — TM-007 audit tamper-evidence + least-privilege app role — NEEDS DESIGN
Hash-chain (prev_hash) or signed audit entries; INSERT-only / least-privilege DB role (extend to `step_up_states`, closing TM-034's grant sub-item). Design the chaining + role model, then implement.

### Phase D — TM-001 hardened STANDARD deployment profile — BOUNDED
`deploy/` quadlets: externalize secrets, enable TLS, non-dev (sealed) Vault, unpublished datastore ports. Self-contained; no app code.

### Phase E — TM-021 PAT HMAC-indexed lookup — BOUNDED
Add an HMAC index column to `personal_access_tokens`; look up by HMAC (not full-table argon2 scan). Migration + store change.

### Phase F — TM-006 indirect prompt-injection scanning — NEEDS DESIGN
Scan RAG chunks / attachment text / tool output before they enter model context (currently only user messages are scanned). Design where/how (latency, false positives) then implement.

### Phase G — remaining PARTIALs — BOUNDED, batched
TM-013 (stop leaking `err.Error()` in handler 500s), TM-023 (image dimension/decompression-bomb caps), TM-015 (whole-request Write timeout or documented exception), TM-016 (govulncheck + SBOM in CI), TM-025 (CSRF token on state-changing API routes — light design), TM-019 (encrypt OAuth token at rest — reuse existing AES-GCM crypto).

### Phase H — TM-018 encryption at rest for content/embeddings — NEEDS DESIGN, LONG
Largest; encrypt document/message content + embeddings. Design (key management, search impact) then implement.

## Merge gates (before phase2b2 → main)
1. Live interactive step-up smoke test through Keycloak (dev users admin/alice/bob).
2. TM-004 treated as open until Phase B lands.
