# Portfolio Triage and LOCAL Mode Deprecation

**Date:** 2026-04-25
**Type:** Strategic review + deprecation plan
**Status:** Active

## Context

This document captures the outcome of a full portfolio review of all 34 plans in `docs/plans/`. It triages every outstanding (non-VERIFIED) work item, establishes sequencing, and defines the LOCAL mode deprecation plan.

### Strategic Decisions Made

1. **LOCAL mode is formally deprecated** as a product/runtime mode. Developer single-host setup is a deployment profile of STANDARD, not a separate architecture.
2. **Model namespacing** is deferred. The current `provider_name/model_id` key supports offering-level pricing. Namespacing matters before alias resolution and cross-provider rollups, not before cost config.
3. **Guarded ReBAC control plane** is accepted as a design direction but deferred as implementation work. The current mixed-auth model is functional.
4. **Workspace execution engine** is correctly COMPLETE for its defined scope. A2A runtime is an extension, not a gap.

---

## Priority Stack

### Tier 1: Product Gaps (blocking governance or broken surfaces)

#### 1. Model Token Cost Configuration

- **Plan:** `2026-04-23-model-token-cost-configuration.md`
- **Current status:** ~~DRAFT~~ **VERIFIED** (2026-04-25)
- **Disposition:** ~~Approve and implement~~ **Already implemented.** All Slice 1 tasks are complete: backend route registered, HandleUpdateModel handler, GetModel store method, cost fields in CreateModels/UpdateModel/ModelConfig, string-to-float parsing in HandleCreateProviderFull, cost inputs in ConfigureModelsStep, cost display + inline edit in ProviderList, MODEL_PRICING_UNCONFIGURED error translation in useChat. All Go and Vitest tests pass.
- **Remaining:** Slice 2 items (bulk "Set all costs", unpriced badges, rate card endpoint) are deferred and not blocking.

#### 2. MCP UI Empty State Fix

- **Plan:** `2026-04-24-mcp-ui-empty-state-fix.md`
- **Current status:** No header
- **Disposition:** Verify repro, then implement or close
- **Why:** 30-minute fix if still reproducible. Conflating load-error with empty-list is a known UX honesty issue consistent with the MCP health/lifecycle work already shipped.
- **Effort:** Trivial — add `loadError` state, conditional render
- **Dependencies:** None
- **Prerequisite:** Reproduce in running app before implementing. If the `mcp-server-health-and-lifecycle` plan already fixed this, close as superseded.

### Tier 2: Architectural Depth (extend execution capability)

#### 3. Workspace Execution A2A Runtime Verification

- **Plan:** `2026-04-24-workspace-execution-a2a-runtime-verification.md`
- **Current status:** PENDING, approved
- **Disposition:** Implement when automation depth is the priority
- **Why:** Extends the execution engine with cross-workspace A2A invocation. Already approved and well-planned (6 tasks). But this is a depth investment — sequence after the LOCAL decision and cost config.
- **Effort:** 6 tasks, integration test heavy, requires running infra
- **Dependencies:** Execution engine (COMPLETE)
- **Gate:** Only prioritize if A2A cross-workspace invocation is a near-term product need. If the team is investing in deployment breadth instead, defer.

### Tier 3: Deprecation and Cleanup

#### 4. LOCAL Mode Deprecation

- **Disposition:** Execute (plan below)
- **Why:** Removes a parallel config system, auth bypass, storage bypass, and ongoing planning overhead. Sharpens every other architectural decision.
- **Effort:** 3 phases, ~37 files
- **Dependencies:** Containerized dev bootstrap must exist before codepath removal

#### 5. Sidebar UX Residuals

- **Plan:** `2026-04-22-chat-sidebar-ux-remediation.md`
- **Current status:** No header (effectively superseded)
- **Disposition:** Mark superseded; extract residuals into a focused follow-up if still wanted
- **What shipped (via other plans):**
  - Browse/manage mode toggle (`power-user-history-management`, VERIFIED)
  - Batch delete via `batchDeleteConversations` (`power-user-history-management`, VERIFIED)
  - Row metadata: snippet preview, timestamp, workspace badge (`power-user-history-management`, VERIFIED)
  - Sidebar search/filter (`chat-sidebar-overhaul`, VERIFIED)
- **What did NOT ship (residuals):**
  - Draft-first conversation creation (lazy server-side create on first message send)
  - Auto-titling from first user message content
  - Visual contrast remediation (sidebar surface hierarchy, top-nav inactive label contrast, empty-state text contrast)
  - Semantic color token system
  - `New Chat` still hardcoded as the default title (line 117, 130 of ChatPage.tsx)
- **Recommendation:** Draft-first creation and auto-titling are the highest-value residuals. Visual contrast is real but lower priority. If pursuing, write a new focused plan covering only the unimplemented items.

### Tier 4: Deferred (accepted as direction, not scheduled)

#### 6. Guarded ReBAC Control Plane

- **Plan:** `2026-04-25-guarded-rebac-control-plane.md`
- **Current status:** Proposed
- **Disposition:** Accept as design direction, defer implementation
- **Why deferred:** Sound architecture (closed-world ReBAC, typed admin workflows, trusted CLI, invariant enforcement). But it's a multi-phase migration with open questions, no task breakdown, and no admin UI for tuple management today. The current mixed-auth model works. Revisit when:
  - Admin/operator tooling is funded
  - A specific authorization incident or compliance requirement forces the issue
  - The workspace execution model requires stricter cross-workspace authz (may be triggered by A2A)
- **Preserve:** Keep the plan as a living design document. Future authz work should reference it.

#### 7. Model Namespacing and Pricing Strategy

- **Plan:** `2026-04-25-model-namespacing-and-pricing-strategy.md`
- **Current status:** Future consideration
- **Disposition:** Defer — correctly self-positioned
- **Why deferred:** The current `provider_name/model_id` key is sufficient for per-offering pricing. Namespacing becomes necessary before:
  - Client alias resolution for the OpenAI-compatible endpoint
  - Cross-provider reporting rollups (same model via multiple routes)
  - Multi-route pricing for the same logical model
- **Preserve:** Keep as design reference. The cost config plan (Tier 1) should not depend on this.

### Administrative Cleanup

#### 8. UX Audit Umbrella

- **Plan:** `2026-04-22-application-ux-audit-remediation.md`
- **Action:** Already marked VERIFIED (2026-04-25). All 5 phases shipped and verified per the plan's own status table. Problem 9.2 (UI test coverage) remains an ongoing concern but is not a discrete deliverable.

#### 9. Chat Sidebar UX Remediation

- **Plan:** `2026-04-22-chat-sidebar-ux-remediation.md`
- **Action:** Add superseded header. Residuals documented in Tier 3 item 5 above.

---

## LOCAL Mode Deprecation Plan

### Goal

Remove LOCAL as a product/runtime mode. Standardize on STANDARD with containerized local development infrastructure. Make "single-machine developer setup" a deployment profile, not a separate architecture.

### What LOCAL Currently Provides

| Capability | LOCAL Implementation | STANDARD Equivalent |
|-----------|---------------------|---------------------|
| Storage | SQLite (`internal/localstore/`) | PostgreSQL |
| Auth | Bypass (`internal/auth/local_provider.go`) | Keycloak OAuth |
| AuthZ | Bypass (`internal/rebac/local_checker.go`) | SpiceDB ReBAC |
| Provider config | None (broken — plan rejected) | DB-backed + admin console |
| OpenAI compat | Conditional routing | Same endpoint, full pipeline |

### What This Removes

- `internal/localstore/` — SQLite provider and message stores (2 files)
- `internal/auth/local_provider.go` + test — local auth bypass
- `internal/rebac/local_checker.go` + test — local authz bypass
- `internal/openaicompat/local_mode_test.go` — LOCAL-specific test
- Conditional branches in `internal/platform/runtime/` (mode detection, capabilities, bootstrap)
- Conditional branches in `internal/admin/handler.go`, `internal/chat/handler.go`, `internal/auth/handler.go`
- Frontend conditionals in `LoginPage.tsx`, `HealthBanner.tsx`, `CapabilitiesProvider`, `Layout`, `HelpPage`
- `docs/guides/local-mode.md`
- LOCAL references in `docs/guides/ramalama-provider-setup.md`, `docs/user-stories.md`, and various plan/spec docs

### What This Simplifies

- One provider configuration system (DB-backed via admin console)
- One auth model (Keycloak)
- One authz model (SpiceDB)
- One pricing/governance path
- One OpenAI endpoint behavior model
- Fewer conditionals in frontend capability detection and backend routing
- No migration ambiguity (LOCAL → STANDARD path disappears because LOCAL disappears)

### Phase 1: Deprecation Notice (do first)

**Goal:** Mark LOCAL as deprecated without breaking existing dev setups.

**Tasks:**

1. Add deprecation warnings to `internal/platform/runtime/bootstrap.go` — log a clear warning at startup when mode=LOCAL:
   ```
   WARN: LOCAL mode is deprecated and will be removed. Use STANDARD mode with containerized infrastructure.
   See docs/guides/developer-setup.md for the recommended local development workflow.
   ```
2. Update `docs/guides/local-mode.md` — add deprecation banner at top, link to new developer setup guide
3. Add startup warning to frontend if capabilities indicate LOCAL mode
4. Update `docs/user-stories.md` — mark LOCAL user stories as deprecated

**Effort:** ~2 hours
**Dependencies:** None
**Output:** LOCAL still works but users are warned

### Phase 2: Containerized Developer Bootstrap (do before removal)

**Goal:** Provide a `podman compose` (or equivalent) developer setup that starts PostgreSQL, Keycloak, SpiceDB, and the Go backend with a single command.

**Tasks:**

1. Create `compose.dev.yaml` with services:
   - PostgreSQL (with migrations auto-applied)
   - Keycloak (with test realm and test users: alice/alice, bob/bob, admin/admin)
   - SpiceDB (with chatplatform schema loaded)
   - Optional: RAG sidecar
2. Create `scripts/dev-setup.sh` — one-command bootstrap:
   - Verify podman/docker available
   - Pull images
   - Start compose
   - Wait for health checks
   - Print "Ready: http://localhost:8080"
3. Create `docs/guides/developer-setup.md`:
   - Prerequisites (podman or docker)
   - Quick start (one command)
   - Service topology
   - How to run frontend dev server against the containerized backend
   - How to run tests
   - Troubleshooting
4. Create `.env.dev.example` with STANDARD mode defaults for local development
5. Update `Makefile` with `dev-up`, `dev-down`, `dev-logs` targets
6. Verify the full developer workflow:
   - `make dev-up`
   - Login via Keycloak
   - Create provider via admin console
   - Chat works end-to-end
   - `make dev-down`

**Effort:** ~1-2 days
**Dependencies:** None (all services already exist in STANDARD mode)
**Output:** Developers can start the full platform with `make dev-up`

### Phase 3: Remove LOCAL Codepaths (do after Phase 2 is verified)

**Goal:** Explicitly remove all LOCAL mode code. Not neglect — remove.

**Tasks:**

1. Remove `DeploymentModeLocal` constant and all `mode == LOCAL` branches in `internal/platform/runtime/`
2. Remove `internal/localstore/` package entirely
3. Remove `internal/auth/local_provider.go` and test
4. Remove `internal/rebac/local_checker.go` and test
5. Remove `internal/openaicompat/local_mode_test.go`
6. Clean conditional branches in:
   - `internal/admin/handler.go`
   - `internal/chat/handler.go`
   - `internal/auth/handler.go`
   - `internal/chat/attachment_handler_test.go`
   - `internal/platform/config/config_test.go`
7. Clean frontend conditionals:
   - `web/src/pages/LoginPage.tsx`
   - `web/src/pages/HelpPage.tsx`
   - `web/src/components/HealthBanner.tsx` + test
   - `web/src/components/Layout.test.tsx`
   - `web/src/contexts/CapabilitiesProvider.test.tsx`
8. Remove `docs/guides/local-mode.md`
9. Update `docs/guides/ramalama-provider-setup.md` — remove LOCAL references
10. Update all plan/spec docs that reference LOCAL as a supported mode
11. Run full test suite, fix any breakage
12. Update `internal/platform/runtime/mode_test.go` and `capabilities_test.go` — remove LOCAL test cases

**Effort:** ~1 day (mostly deletion + test fixup)
**Dependencies:** Phase 2 verified and working
**Risk:** Low — removing code, not adding. Primary risk is missed conditional branches. Mitigated by grep + full test suite.

**Verification:**
- `grep -r "LOCAL\|local.mode\|LocalMode\|DeploymentModeLocal" internal/ web/src/ --include='*.go' --include='*.ts' --include='*.tsx'` returns zero results
- Full test suite passes
- `make dev-up` + manual smoke test confirms STANDARD developer workflow

---

## Sequencing Summary

```
1. Model token cost configuration          ← VERIFIED (already implemented)
2. MCP UI empty state fix                  ← verify repro, implement or close
3. LOCAL deprecation Phase 1               ← deprecation warnings (2 hours)
4. LOCAL deprecation Phase 2               ← containerized dev bootstrap (1-2 days)
5. LOCAL deprecation Phase 3               ← remove codepaths (1 day)
6. Sidebar UX residuals                    ← mark superseded, extract if wanted
7. A2A runtime verification               ← implement when depth is the priority
   ─── deferred line ───
8. Guarded ReBAC control plane             ← design direction, revisit on trigger
9. Model namespacing                       ← future, revisit before alias resolution
```

Items 1-2 are independent. Items 3-5 are sequential. Items 6-7 are independent of each other and of 3-5. Items 8-9 are parked.
