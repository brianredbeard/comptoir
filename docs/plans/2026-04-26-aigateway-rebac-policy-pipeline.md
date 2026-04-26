# AI Gateway ReBAC Policy Pipeline Implementation Plan

Created: 2026-04-26
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 2
Worktree: No
Type: Feature

## Summary

**Goal:** Replace the NoopAuthorizer from Phase 2 with a two-phase ReBAC-backed policy pipeline. Introduce `pkg/aigateway/policy` with ordered preflight and post-route stages consumed by the runtime. Implement first-class authorization checks for `workspace#invoke_gateway`, `model#use`, and `provider#use` using the existing `rebac.Checker`. Fix the service-account identity gap in auth middleware. Expand the SpiceDB schema with gateway resource types.

**Architecture:** New `pkg/aigateway/policy` package defines `Request`, `RouteInfo`, `Stage`, `PostRouteStage`, `Pipeline`, and `Evaluator` interface. The runtime replaces `Authorizer` with `policy.Evaluator`, calling `EvaluatePreflight` before routing and `EvaluatePostRoute` after routing. Chatplatform adapters in `internal/platform/aigateway/` implement individual stages backed by `rebac.Checker`. PAT scope enforcement stays at the HTTP middleware level as a coarse upper-bound gate.

**Tech Stack:** Go, SpiceDB (authzed-go), `pkg/aigateway/policy`, `pkg/aigateway/runtime`, `internal/rebac`

## Requirements Carried Forward

Inherits from: [`docs/plans/2026-04-25-aigateway-library-and-rebac-roadmap.md`](./2026-04-25-aigateway-library-and-rebac-roadmap.md)

### Implemented in this phase

| ID | Requirement | Phase 3 handling |
|----|-------------|------------------|
| `AGW-R5` | Make ReBAC the gateway authorization spine | Implemented — PolicyEvaluator with ReBAC-backed stages replaces NoopAuthorizer |
| `AGW-R6` | Support discrete permissions on models, providers, deployments | Partial — model#use, provider#use, workspace#invoke_gateway implemented; budget#consume, gateway_key, guardrail, agent, gateway_endpoint permissions defined in schema but enforcement deferred |
| `AGW-R12` | Keep package boundaries optimized for AI-assisted development | Implemented — narrow policy package, composable stages, explicit seams |
| `AGW-R13` | Ensure phased plans do not silently drop details | Implemented — all requirements mapped |

### Explicitly deferred from this phase

| ID | Requirement | Why deferred | Destination |
|----|-------------|--------------|-------------|
| `AGW-R6` (partial) | budget#consume ReBAC authorization | Budget system is user-scoped amount enforcement only; service-account budget persistence deferred; adding ReBAC budget stage would force resource mapping decisions the current code does not support | Phase 8 |
| `AGW-R6` (partial) | gateway_key, guardrail, agent, gateway_endpoint enforcement | Schema defined; enforcement depends on features that do not exist yet (gateway key management, guardrail engine, agent execution API, endpoint management) | Phase 4+ as features are built |
| `AGW-R8` | Build richer model catalog | Catalog interface defined in Phase 2; expansion deferred | Phase 5 |
| `AGW-R9` | Add `/openai/v1/responses` | Requires shared runtime (created in Phase 2) | Phase 6 |
| `AGW-R10` | Health-aware, fallback-aware routing | Router interface defined with extensible RouteDecision | Phase 4, then Phase 7 |
| `AGW-R11` | Operational routing metadata | RouteDecision has room for it | Phase 7 |

## Scope

### In Scope

- Define `pkg/aigateway/policy` with `Request`, `RouteInfo`, `Stage`, `PostRouteStage`, `Pipeline`, `Evaluator` interface, `ErrPolicyDenied`
- Update `pkg/aigateway/runtime` — replace `Authorizer` interface with `policy.Evaluator`, add `workspaceID *uuid.UUID` to `Execute`/`ExecuteStream`, add post-route policy evaluation between routing and execution
- Fix service-account identity in `internal/auth/middleware.go` — parse `identity.Subject` as UUID, set `ServiceAccountID`, fail closed on non-UUID
- Expand SpiceDB schema with gateway resource types: `model_deployment`, `provider`, `gateway_key`, `budget`, `usage_report`, `guardrail`, `agent`, `gateway_endpoint`; add `invoke_gateway` permission to `workspace`; add `service_account` to `model` access
- Create ReBAC policy stages in `internal/platform/aigateway/` — `WorkspaceInvokeStage`, `ModelUseStage`, `ProviderUseStage`
- Update handler to parse `X-Workspace-ID` header and pass to runtime
- Wire pipeline in `cmd/server/main.go` replacing `NoopAuthorizer`
- Remove `NoopAuthorizer` from `internal/platform/aigateway/auth.go`

### Out of Scope

- `budget#consume` ReBAC authorization — deferred to Phase 8 (AGW-R6 partial)
- Enforcement of gateway_key, guardrail, agent, gateway_endpoint permissions — schema only in Phase 3
- Policy evaluation on ListModels — model catalog filtering by workspace/principal deferred
- Workspace-scoped API keys / gateway keys — Phase 4+
- Model catalog expansion — Phase 5 (AGW-R8)
- `/openai/v1/responses` endpoint — Phase 6 (AGW-R9)
- Routing/fallback logic — Phase 4/7 (AGW-R10, AGW-R11)
- SpiceDB schema migration tooling — manual application in Phase 3
- Changes to `any-llm-go` itself
- Pricing/budget pipeline changes — BudgetChecker stays as-is

## Approach

**Chosen:** Two-phase PolicyEvaluator — preflight stages before routing, post-route stages after routing

**Why:** Pre-route and post-route are materially different phases. `provider#use` depends on `RouteDecision.ProviderName`, which does not exist until after `Route()` returns. A single Authorizer method cannot express this phase ordering. Keeping pricing and budget as separate runtime concerns avoids turning the policy layer into a catch-all orchestration object. Blast radius is minimal — `NoopAuthorizer` is the only Authorizer implementation.

**Alternatives considered:**

- *Extended Authorizer interface (wider signature + AuthorizeRoute method)*: Rejected — keeps the wrong abstraction alive. A single "authorizer" method family will keep accumulating unrelated inputs and still won't express phase ordering clearly.
- *Pipeline replaces all preflight stages (auth + pricing + budget)*: Rejected — broadens scope unnecessarily for Phase 3. Pricing and budget already have working contracts in `runtime.go:85-102` and `usage.go:23-72`. Subsuming them into policy would force a larger refactor with less benefit.

## Context for Implementer

> Write for an implementer who has never seen the codebase.

### Patterns to follow

- Phase 2 runtime: `pkg/aigateway/runtime/runtime.go` — current orchestration flow (authorize → pricing → budget → route → execute → record). Phase 3 replaces the authorize step with preflight policy and adds a post-route policy step.
- Existing ReBAC pattern: `internal/authz/authorize.go:27-63` — `RequirePermission` combines PAT scope check + SpiceDB `checker.Check`. Individual policy stages follow this same pattern but are composable.
- Existing subject mapping: `internal/authz/authorize.go:66-87` — `MapPrincipalToSubject` converts `auth.PrincipalContext` to SpiceDB subject type/ID. Policy stages need the equivalent mapping from `core.Principal`.
- SpiceDB schema: `deploy/dev/spicedb/schema.zed` — existing resource type definitions. New types follow the same pattern.
- Interface naming: single-responsibility, `-er` suffix (`Evaluator`, not `PolicyPipeline`)

### Conventions

- `pkg/` = reusable, no `internal/` imports; `internal/` = product-specific
- `pkg/aigateway/policy` must not import `internal/`, `runtime`, or `any-llm-go`
- `pkg/aigateway/policy` imports only `core`, `github.com/google/uuid`, and stdlib
- Error wrapping: `fmt.Errorf("policy stage %s: %w", stage.Name(), err)`
- Context first parameter
- Table-driven tests with `t.Run()`

### Key files

| File | Purpose |
|------|---------|
| `pkg/aigateway/runtime/interfaces.go` | Current Authorizer interface — replaced by PolicyEvaluator |
| `pkg/aigateway/runtime/runtime.go` | Orchestration flow — gets preflight + post-route policy hooks |
| `pkg/aigateway/core/types.go` | Principal, SubjectType, AuthMethod — policy Request wraps these |
| `pkg/aigateway/core/errors.go` | Sentinel errors — ErrUnauthorized used by policy stages |
| `internal/rebac/client.go` | SpiceDB client (`Checker.Check`) — used by ReBAC stages |
| `internal/rebac/types.go` | `CheckRequest`, `LookupRequest` — ReBAC request types |
| `internal/authz/authorize.go` | Existing `RequirePermission` and `MapPrincipalToSubject` — pattern reference |
| `internal/auth/middleware.go:99-113` | Service-account principal construction — identity fix location |
| `internal/auth/principal.go` | `PrincipalContext` with typed IDs — source of truth for identity |
| `internal/platform/aigateway/auth.go` | `NoopAuthorizer` — deleted in this phase |
| `internal/platform/aigateway/router.go` | `ProviderRouter.Route` returns `RouteDecision` with `ProviderName` — post-route policy input |
| `internal/openaicompat/handler.go:34-76` | Handler principal construction + request flow — workspace header added here |
| `cmd/server/main.go:388-416` | Runtime wiring — pipeline replaces NoopAuthorizer |
| `deploy/dev/spicedb/schema.zed` | SpiceDB schema — expanded with gateway types |

### Gotchas

- **Service-account identity gap (MUST fix first):** Middleware sets `PrincipalID = identity.ClientID` (string, not UUID) for service accounts but does NOT set `ServiceAccountID`. Handler rejects principals with neither `UserID` nor `ServiceAccountID`. Real service-account traffic hitting the gateway gets 401 today. Task 3 fixes this before any ReBAC work — all downstream code depends on `ServiceAccountID` being populated.
- **Authorizer removal is a breaking change to `pkg/aigateway/runtime`:** Only one caller (`cmd/server/main.go:413`) and one implementation (`NoopAuthorizer`). Blast radius is small but tests that construct `Runtime` with `WithAuthorizer` must be updated.
- **PAT scope already enforced at route level:** `routes.go:19` applies `auth.RequireScope("chat:write")` as middleware. Policy stages do NOT duplicate this check. PAT scope is the coarse upper-bound gate; ReBAC is the fine-grained check beneath it.
- **Workspace context is optional in Phase 3:** `X-Workspace-ID` header parsed when present, nil when absent. `WorkspaceInvokeStage` skips its check when `WorkspaceID` is nil. This is documented as a Phase 3 limitation — enforcement is limited to `model#use` and `provider#use` when no workspace is supplied.
- **Handler test mocks set ServiceAccountID directly** (`handler_test.go:111-118`) — these pass but mask the real middleware bug. After the middleware fix, these test helpers remain valid (now matching real behavior).
- **`policy.Request` carries workspace context, NOT `core.Principal`:** Per design decision — `core.Principal` is identity; `policy.Request` is the request-scoped evaluation context that includes identity + workspace + model.

### Domain context

The gateway handles AI completion requests through an ordered pipeline: policy → budget → route → execute → record. Phase 2 introduced the runtime façade with six interfaces. Phase 3 replaces the no-op authorization interface with a real policy pipeline backed by SpiceDB ReBAC. The policy pipeline has two evaluation points: preflight (before routing, when we know the principal and model but not the provider) and post-route (after routing resolves which provider will execute the request).

## Runtime Environment

- **Build:** `go build ./cmd/server/...`
- **Test:** `go test ./... -count=1`
- **Vet:** `go vet ./...`

## Assumptions

- `rebac.Checker` interface is stable and `Check()` is the correct method for permission checks — supported by `internal/rebac/client.go:69-104` and `internal/authz/authorize.go:44-55` — Tasks 5, 7 depend on this
- `identity.Subject` from Keycloak is always a valid UUID for both users and service accounts — supported by Keycloak's default subject format — Task 3 depends on this
- `RouteDecision.ProviderName` accurately identifies the provider for ReBAC purposes — supported by `internal/platform/aigateway/router.go:28` which gets it from `GetProviderForModel` — Task 5 depends on this
- Model IDs used in requests match the resource IDs used in SpiceDB `model` tuples — Task 5 depends on this
- The runtime's public API can change between phases (no external consumers outside this repo) — supported by `pkg/aigateway` being internal to this project — Task 2 depends on this
- `rt.AuthzChecker` is available at wiring time when SpiceDB is configured — supported by `cmd/server/main.go:273` type assertion and `internal/platform/runtime/bootstrap.go:127-132` — Task 7 depends on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| SpiceDB unavailable at runtime — all ReBAC checks fail | Medium | High | Policy stages return error on Check failure; runtime maps to 502. Health check already monitors SpiceDB status (main.go:272-283). Graceful degradation: if SpiceDB is unavailable at startup, policy evaluator is nil and both stages are skipped (log warning). |
| Service-account Subject is not a UUID in some IdP configurations | Low | High | Fail closed: middleware returns 401 if uuid.Parse fails. Log the invalid subject for debugging. Document the UUID requirement. |
| Model resource IDs in SpiceDB don't match model IDs in requests | Medium | Medium | ReBAC stage uses the same model string from the request. Schema documentation specifies the resource ID format. |
| Runtime API change breaks existing handler tests | Certain | Low | All handler tests updated in Task 6. Only 1 production caller (main.go). |
| Workspace check always skipped when no header — effectively optional auth | Medium | Medium | Document as Phase 3 limitation. Phase 4+ workspace-scoped API keys will make workspace mandatory. |
| Post-route policy failure after routing but before execution — provider already selected but check denied | Low | Low | Correct behavior: deny cleanly. Provider selection has no side effects. |

## Goal Verification

### Truths

1. `pkg/aigateway/policy` exists and compiles with imports limited to `core`, `uuid`, and stdlib — no `internal/`, `runtime`, or `any-llm-go/providers`
2. `pkg/aigateway/runtime` no longer exposes `Authorizer` interface — `PolicyEvaluator` (`policy.Evaluator`) is the authorization contract
3. Runtime flow is: preflight policy → pricing → budget → route → post-route policy → execute → record
4. `workspace#invoke_gateway` ReBAC check executes when `X-Workspace-ID` header is present and skips cleanly when absent
5. `model#use` ReBAC check executes for every completion request with the requested model
6. `provider#use` ReBAC check executes after routing with the resolved provider name
7. Service-account requests produce a valid `core.Principal` with `SubjectType = "service_account"` and a UUID `ID` derived from `identity.Subject`
8. Service-account requests with a non-UUID Keycloak Subject are rejected at the middleware level (fail closed)
9. SpiceDB schema defines all gateway resource types with appropriate relations and permissions
10. `go test ./... -count=1` passes with zero failures
11. All deferred `AGW-R*` requirements are explicitly mapped forward

### Artifacts

- `pkg/aigateway/policy/policy.go`
- `pkg/aigateway/policy/errors.go`
- `pkg/aigateway/policy/policy_test.go`
- updated `pkg/aigateway/runtime/interfaces.go`
- updated `pkg/aigateway/runtime/runtime.go`
- updated `pkg/aigateway/runtime/runtime_test.go`
- updated `internal/auth/middleware.go`
- updated `internal/auth/middleware_test.go`
- `internal/platform/aigateway/policy_stages.go`
- `internal/platform/aigateway/policy_stages_test.go`
- deleted `internal/platform/aigateway/auth.go` (NoopAuthorizer removed)
- updated `internal/openaicompat/handler.go`
- updated `internal/openaicompat/handler_test.go`
- updated `cmd/server/main.go`
- updated `deploy/dev/spicedb/schema.zed`

## Progress Tracking

- [x] Task 1: Define policy types in pkg/aigateway/policy
- [x] Task 2: Update runtime for two-phase PolicyEvaluator
- [x] Task 3: Fix service-account identity in auth middleware
- [x] Task 4: Expand SpiceDB schema with gateway resource types
- [x] Task 5: Create ReBAC policy stages
- [x] Task 6: Update handler for workspace header and new runtime API
- [x] Task 7: Wire pipeline in main.go and remove NoopAuthorizer

**Total Tasks:** 7 | **Completed:** 7 | **Remaining:** 0

## Implementation Tasks

### Task 1: Define Policy Types in pkg/aigateway/policy

**Objective:** Create the policy package with the core abstractions: request types, stage interfaces, pipeline implementation, and evaluator interface.

**Dependencies:** None

**Files:**

- Create: `pkg/aigateway/policy/policy.go`
- Create: `pkg/aigateway/policy/errors.go`
- Create: `pkg/aigateway/policy/policy_test.go`

**Key Decisions / Notes:**

- **`Request`** — request-scoped policy evaluation context. Carries `Principal core.Principal`, `Model string`, `WorkspaceID *uuid.UUID`. Does NOT duplicate identity fields — wraps `core.Principal` by value. Workspace context lives here, not in `core.Principal`.
- **`RouteInfo`** — post-route context. `ProviderName string`, `ResolvedModel string`. Deliberately separate from `runtime.RouteDecision` to avoid `policy` importing `runtime`. Contains only the fields post-route stages need.
- **`Stage`** interface — `Name() string` + `Evaluate(ctx context.Context, req *Request) error`. One stage per policy concern.
- **`PostRouteStage`** interface — `Name() string` + `Evaluate(ctx context.Context, req *Request, route *RouteInfo) error`. Receives route resolution data.
- **`Pipeline`** — holds `preflight []Stage` and `postRoute []PostRouteStage`. Constructed with functional options: `WithPreflightStages(...)`, `WithPostRouteStages(...)`.
  - `EvaluatePreflight(ctx, *Request) error` — runs preflight stages in order, short-circuits on first error, wraps error with stage name.
  - `EvaluatePostRoute(ctx, *Request, *RouteInfo) error` — runs post-route stages in order, same behavior.
  - Nil pipeline or empty stage list → passes (no-op).
- **`Evaluator`** interface:
  ```go
  type Evaluator interface {
      EvaluatePreflight(ctx context.Context, req *Request) error
      EvaluatePostRoute(ctx context.Context, req *Request, route *RouteInfo) error
  }
  ```
  `Pipeline` satisfies `Evaluator`. The runtime references `policy.Evaluator`.
- **`ErrPolicyDenied`** — sentinel error in `errors.go`. Stages wrap this to indicate authorization denial. Runtime maps `ErrPolicyDenied` to HTTP 403 (distinct from `core.ErrUnauthorized` which is 401 for authentication failures). This gives handlers a way to distinguish "you are not authenticated" (401) from "you are authenticated but not authorized for this resource" (403).
- **Dependency constraint:** `pkg/aigateway/policy` imports only `pkg/aigateway/core`, `github.com/google/uuid`, and stdlib. No `internal/`, `runtime`, or `any-llm-go` imports. (`uuid` is required for `WorkspaceID *uuid.UUID` in `Request`.)

**Definition of Done:**

- [ ] `go build ./pkg/aigateway/policy/...` compiles
- [ ] No imports from `internal/`, sibling gateway packages except `core`, `any-llm-go`, or non-`uuid` third-party packages
- [ ] Types: Request, RouteInfo
- [ ] Interfaces: Stage, PostRouteStage, Evaluator
- [ ] Pipeline satisfies Evaluator (compile check: `var _ Evaluator = (*Pipeline)(nil)`)
- [ ] ErrPolicyDenied sentinel error defined
- [ ] Tests: ordered evaluation, short-circuit on error, empty pipeline passes, error wraps stage name, post-route evaluation
- [ ] `go test ./pkg/aigateway/policy/ -v` passes

**Verify:**

- `go build ./pkg/aigateway/policy/...`
- `go test ./pkg/aigateway/policy/ -v -count=1`
- `go vet ./pkg/aigateway/policy/...`

---

### Task 2: Update Runtime for Two-Phase PolicyEvaluator

**Objective:** Replace the `Authorizer` interface with `policy.Evaluator`. Add `workspaceID *uuid.UUID` parameter to `Execute`/`ExecuteStream`. Insert post-route policy evaluation between routing and execution.

**Dependencies:** Task 1

**Files:**

- Modify: `pkg/aigateway/runtime/interfaces.go`
- Modify: `pkg/aigateway/runtime/runtime.go`
- Modify: `pkg/aigateway/runtime/runtime_test.go`

**Key Decisions / Notes:**

- **Remove from `interfaces.go`:** Delete `Authorizer` interface entirely. It is not extended or kept as a compatibility shim.
- **Runtime struct changes:**
  ```go
  type Runtime struct {
      policy        policy.Evaluator  // replaces authorizer
      budgetChecker BudgetChecker
      router        Router
      usageRecorder UsageRecorder
      catalog       Catalog
  }
  ```
- **Option changes:** Remove `WithAuthorizer`. Add `WithPolicy(p policy.Evaluator) Option`.
- **Method signature changes:**
  ```go
  Execute(ctx context.Context, principal core.Principal, workspaceID *uuid.UUID, params providers.CompletionParams) (*ExecuteResult, error)
  ExecuteStream(ctx context.Context, principal core.Principal, workspaceID *uuid.UUID, params providers.CompletionParams) (*StreamResult, error)
  ```
- **New execution flow (Execute):**
  1. Check router configured (unchanged)
  2. **Preflight policy:** if `rt.policy != nil`, construct `policy.Request{Principal: principal, Model: params.Model, WorkspaceID: workspaceID}`, call `rt.policy.EvaluatePreflight(ctx, req)`. On error: return it directly, preserving the inner error chain.
  3. Validate pricing (unchanged)
  4. Check budget (unchanged)
  5. Route (unchanged)
  6. **Post-route policy:** if `rt.policy != nil`, construct `policy.RouteInfo{ProviderName: decision.ProviderName, ResolvedModel: decision.ResolvedModel}`, call `rt.policy.EvaluatePostRoute(ctx, req, routeInfo)`. On error: return it directly, preserving the inner error chain.
  7. Execute (unchanged)
  8. Record usage (unchanged)
- **`ExecuteStream` follows the same pattern** — preflight before routing, post-route after routing, both before starting the stream.
- **⛔ Error propagation — MUST preserve inner error chain:**
  The old runtime code wraps authorization errors as `fmt.Errorf("authorize: %w", core.ErrUnauthorized)` (runtime.go:81), which **discards** the original error. The new code MUST NOT follow this pattern. Policy errors must propagate with the inner chain intact so the handler's `errors.Is(err, policy.ErrPolicyDenied)` check works.
  ```go
  // ✅ CORRECT — preserves inner error chain (ErrPolicyDenied reachable via errors.Is)
  if err := rt.policy.EvaluatePreflight(ctx, policyReq); err != nil {
      return nil, fmt.Errorf("preflight policy: %w", err)
  }

  // ❌ WRONG — old pattern, discards the original policy error
  if err := rt.policy.EvaluatePreflight(ctx, policyReq); err != nil {
      return nil, fmt.Errorf("authorize: %w", core.ErrUnauthorized)  // kills ErrPolicyDenied
  }
  ```
  The same applies to `EvaluatePostRoute`. The `%w` verb wraps the policy error (which itself wraps `policy.ErrPolicyDenied`), so the handler can inspect both `policy.ErrPolicyDenied` (→ 403) and any other error type.
- **Error mapping (handler responsibility):** Handler checks `errors.Is(err, policy.ErrPolicyDenied)` → 403, `errors.Is(err, core.ErrUnauthorized)` → 401. The `ErrPolicyDenied` check must come BEFORE the `ErrUnauthorized` check in the handler's switch.
- **Nil policy evaluator:** If `rt.policy == nil`, both preflight and post-route are skipped (same as old nil Authorizer behavior). This enables graceful degradation when SpiceDB is unavailable.
- **Tests to update/add:**
  - Replace all `WithAuthorizer` calls with `WithPolicy`
  - Replace `mockAuthorizer` with `mockPolicyEvaluator` (implements `policy.Evaluator`)
  - Add test: preflight denial → `policy.ErrPolicyDenied`
  - Add test: post-route denial → `policy.ErrPolicyDenied`
  - Add test: preflight passes, post-route denies → error from post-route
  - Add test: nil policy → both stages skipped, execution proceeds
  - Add test: workspaceID flows through to policy.Request
  - Existing behavioral tests (pricing, budget, routing, execution, streaming) remain — just updated signatures

**Definition of Done:**

- [ ] `Authorizer` interface removed from `interfaces.go`
- [ ] `WithAuthorizer` option removed, `WithPolicy` added
- [ ] `Execute`/`ExecuteStream` accept `workspaceID *uuid.UUID`
- [ ] Preflight policy runs before pricing/budget
- [ ] Post-route policy runs after routing, before execution
- [ ] Nil policy evaluator skips both stages
- [ ] Policy errors flow through without runtime wrapping
- [ ] All existing runtime tests updated and pass
- [ ] New preflight/post-route policy tests pass
- [ ] `go test ./pkg/aigateway/runtime/ -v` passes

**Verify:**

- `go test ./pkg/aigateway/runtime/ -v -count=1`
- `go vet ./pkg/aigateway/runtime/...`

---

### Task 3: Fix Service-Account Identity in Auth Middleware

**Objective:** Fix the service-account identity gap: parse `identity.Subject` (Keycloak UUID) as `uuid.UUID`, set `ServiceAccountID` on `PrincipalContext`, and fail closed if the Subject is not a valid UUID.

**Dependencies:** None (independent of policy work)

**Files:**

- Modify: `internal/auth/middleware.go`
- Modify: `internal/auth/middleware_test.go`

**Key Decisions / Notes:**

- **Current state (middleware.go:99-113):** Service account path creates `PrincipalContext` with `PrincipalID = identity.ClientID` but never sets `ServiceAccountID`. Downstream code (handler.go:64) rejects principals without `UserID` or `ServiceAccountID`, causing 401 for legitimate service-account traffic.
- **Fix:** In the service-account branch (middleware.go:99), parse `identity.Subject` as UUID. If valid, set `ServiceAccountID = &subjectUUID`. If invalid, return 401 with clear error message — do NOT construct a partial principal.
  ```go
  if identity.IsServiceAccount {
      subjectUUID, err := uuid.Parse(identity.Subject)
      if err != nil {
          slog.Error("service account has non-UUID subject",
              "client_id", identity.ClientID,
              "subject", identity.Subject,
          )
          api.WriteError(w, http.StatusUnauthorized, "INVALID_SA_IDENTITY",
              "service account identity could not be resolved")
          return
      }
      principal := &PrincipalContext{
          PrincipalType:    PrincipalServiceAccount,
          PrincipalID:      identity.ClientID,
          ServiceAccountID: &subjectUUID,
          AuthMethod:       AuthMethodClientCredential,
          KeycloakSubject:  identity.Subject,
          KeycloakClientID: &identity.ClientID,
      }
      // ... rest unchanged
  }
  ```
- **Fail closed:** This is deliberate. A service account with a non-UUID Subject would produce invalid ReBAC subjects downstream. Better to reject at the gate.
- **Import:** Add `"github.com/google/uuid"` to middleware.go if not already present.
- **Tests to add/update:**
  - Test: service account with valid UUID Subject → `ServiceAccountID` set correctly, request proceeds
  - Test: service account with non-UUID Subject → 401 returned, request blocked
  - Verify existing SA-related tests still pass (may need Subject set to a UUID string)

**Definition of Done:**

- [ ] `ServiceAccountID` populated from `identity.Subject` for service accounts
- [ ] Non-UUID Subject returns 401 (fail closed)
- [ ] Error logged with client_id and subject for debugging
- [ ] All existing middleware tests pass
- [ ] New SA identity tests pass
- [ ] `go test ./internal/auth/ -v` passes

**Verify:**

- `go test ./internal/auth/ -v -count=1`

---

### Task 4: Expand SpiceDB Schema with Gateway Resource Types

**Objective:** Add gateway resource type definitions to the SpiceDB schema. Add `invoke_gateway` permission to `workspace`. Add `service_account` access to `model`.

**Dependencies:** None (schema-only, independent)

**Files:**

- Modify: `deploy/dev/spicedb/schema.zed`

**Key Decisions / Notes:**

- **Workspace changes** — add `gateway_invoker` relation and `invoke_gateway` permission:
  ```zed
  definition workspace {
      // ... existing relations ...
      relation gateway_invoker: user | service_account | team#member

      // ... existing permissions ...
      permission invoke_gateway = manage + gateway_invoker
  }
  ```
- **Model changes** — add `service_account` to `user_access`:
  ```zed
  definition model {
      relation admin: user | service_account | team#member
      relation user_access: user | service_account | team#member
      permission manage = admin
      permission use = manage + user_access
  }
  ```
- **New definitions:** Each follows the same pattern: workspace relation for inheritance, admin/user relations, permissions. All include `service_account` as a subject type:
  ```
  model_deployment: workspace, provider, admin, user_access → manage, use
  provider:         workspace, admin, user_access → manage, use
  gateway_key:      workspace, owner, user_access → manage, use, revoke
  budget:           workspace, admin, consumer → manage, consume, view
  usage_report:     workspace, viewer → view
  guardrail:        workspace, admin → manage, apply
  agent:            workspace, owner, runner → manage, run, view
  gateway_endpoint: workspace, admin, invoker → manage, invoke
  ```
- **No migration tooling:** Schema is applied manually via `zed schema write` during deployment. Phase 3 does not introduce automated schema migration.
- **Additive only:** No existing definitions are removed or have relations deleted. Only additions.

**Definition of Done:**

- [ ] `workspace` has `gateway_invoker` relation and `invoke_gateway` permission
- [ ] `model` includes `service_account` in subject types
- [ ] All 8 new resource types defined: model_deployment, provider, gateway_key, budget, usage_report, guardrail, agent, gateway_endpoint
- [ ] Each new type has workspace relation, appropriate admin/user relations, and computed permissions
- [ ] Schema validates: `zed schema validate deploy/dev/spicedb/schema.zed` (if zed CLI available, otherwise syntax review)

**Verify:**

- Manual review of schema syntax
- `zed schema validate deploy/dev/spicedb/schema.zed` (if available)

---

### Task 5: Create ReBAC Policy Stages

**Objective:** Implement three composable policy stages backed by `rebac.Checker`: `WorkspaceInvokeStage` (preflight), `ModelUseStage` (preflight), `ProviderUseStage` (post-route). Remove `NoopAuthorizer`.

**Dependencies:** Task 1, Task 2, Task 4 (schema must include `service_account` in model/provider relations before stages can be tested with SA subjects — SpiceDB rejects subject types not in the relation definition)

**Files:**

- Create: `internal/platform/aigateway/policy_stages.go`
- Create: `internal/platform/aigateway/policy_stages_test.go`
- Delete content of: `internal/platform/aigateway/auth.go` (remove `NoopAuthorizer`)

**Key Decisions / Notes:**

- **Subject mapping helper** — each stage needs to map `core.Principal` to SpiceDB subject type/ID. Create a private helper `mapSubject(p core.Principal) (subjectType, subjectID string)`:
  - `core.SubjectTypeUser` → `("user", p.ID.String())`
  - `core.SubjectTypeServiceAccount` → `("service_account", p.ID.String())`
  This mirrors `authz.MapPrincipalToSubject` but works from `core.Principal` instead of `auth.PrincipalContext`.

- **`WorkspaceInvokeStage`** (implements `policy.Stage`):
  - Holds `checker rebac.Checker`
  - `Name()` → `"workspace_invoke_gateway"`
  - `Evaluate(ctx, req)`:
    - If `req.WorkspaceID == nil` → log at debug level (`slog.Debug("workspace invoke check skipped — no workspace context")`) and return nil. This provides an audit trail for operators to monitor how many requests bypass workspace auth.
    - Call `checker.Check(ctx, CheckRequest{ResourceType: "workspace", ResourceID: req.WorkspaceID.String(), Permission: "invoke_gateway", SubjectType: subType, SubjectID: subID})`
    - If err → wrap and return
    - If !allowed → `fmt.Errorf("workspace %s: invoke_gateway denied: %w", req.WorkspaceID, policy.ErrPolicyDenied)`

- **`ModelUseStage`** (implements `policy.Stage`):
  - Holds `checker rebac.Checker`
  - `Name()` → `"model_use"`
  - `Evaluate(ctx, req)`:
    - Call `checker.Check(ctx, CheckRequest{ResourceType: "model", ResourceID: req.Model, Permission: "use", SubjectType: subType, SubjectID: subID})`
    - If err → wrap and return
    - If !allowed → `fmt.Errorf("model %s: use denied: %w", req.Model, policy.ErrPolicyDenied)`

- **`ProviderUseStage`** (implements `policy.PostRouteStage`):
  - Holds `checker rebac.Checker`
  - `Name()` → `"provider_use"`
  - `Evaluate(ctx, req, route)`:
    - Call `checker.Check(ctx, CheckRequest{ResourceType: "provider", ResourceID: route.ProviderName, Permission: "use", SubjectType: subType, SubjectID: subID})`
    - If err → wrap and return
    - If !allowed → `fmt.Errorf("provider %s: use denied: %w", route.ProviderName, policy.ErrPolicyDenied)`

- **Remove `NoopAuthorizer`:** Delete `NoopAuthorizer` struct and method from `auth.go`. If `auth.go` has no other content, delete the file. (It currently contains only NoopAuthorizer.)

- **Tests (mock `rebac.Checker`):**
  - WorkspaceInvokeStage: allowed → nil, denied → ErrPolicyDenied, workspace nil → nil (skipped), checker error → error
  - ModelUseStage: allowed → nil, denied → ErrPolicyDenied, checker error → error
  - ProviderUseStage: allowed → nil, denied → ErrPolicyDenied, checker error → error
  - Each stage: verify CheckRequest fields match expected values (resource type, ID, permission, subject mapping)

**Definition of Done:**

- [ ] `WorkspaceInvokeStage` satisfies `policy.Stage` (compile check)
- [ ] `ModelUseStage` satisfies `policy.Stage` (compile check)
- [ ] `ProviderUseStage` satisfies `policy.PostRouteStage` (compile check)
- [ ] Workspace stage skips when `WorkspaceID` is nil
- [ ] Denied checks return `policy.ErrPolicyDenied` (verifiable with `errors.Is`)
- [ ] Subject mapping: user → `("user", uuid)`, service_account → `("service_account", uuid)`
- [ ] `NoopAuthorizer` removed from `auth.go`
- [ ] All stage tests pass with mock checker
- [ ] `go test ./internal/platform/aigateway/ -v` passes

**Verify:**

- `go test ./internal/platform/aigateway/ -v -count=1`
- `go vet ./internal/platform/aigateway/...`

---

### Task 6: Update Handler for Workspace Header and New Runtime API

**Objective:** Parse `X-Workspace-ID` header in the handler, validate as UUID, pass `workspaceID` to runtime. Update error mapping for `policy.ErrPolicyDenied` → 403. Update handler tests for new runtime API.

**Dependencies:** Task 2, Task 3

**Files:**

- Modify: `internal/openaicompat/handler.go`
- Modify: `internal/openaicompat/handler_test.go`

**Key Decisions / Notes:**

- **Workspace header parsing** — in `HandleChatCompletions`, after principal construction:
  ```go
  var workspaceID *uuid.UUID
  if wsHeader := r.Header.Get("X-Workspace-ID"); wsHeader != "" {
      parsed, err := uuid.Parse(wsHeader)
      if err != nil {
          oaiproto.WriteError(w, http.StatusBadRequest, "invalid X-Workspace-ID: must be a valid UUID")
          return
      }
      workspaceID = &parsed
  }
  ```
- **Updated runtime calls:**
  ```go
  result, err := h.runtime.Execute(ctx, principal, workspaceID, params)
  result, err := h.runtime.ExecuteStream(ctx, principal, workspaceID, params)
  ```
- **Error mapping update** — add `policy.ErrPolicyDenied` check before `core.ErrUnauthorized`:
  ```go
  case errors.Is(err, policy.ErrPolicyDenied):
      oaiproto.WriteError(w, http.StatusForbidden, err.Error())
  case errors.Is(err, core.ErrUnauthorized):
      oaiproto.WriteError(w, http.StatusUnauthorized, err.Error())
  ```
  Import `"github.com/redhat/chatplatform/pkg/aigateway/policy"`.
- **Handler test updates:**
  - `newTestRuntime` helper: remove `WithAuthorizer` if present, add optional `WithPolicy` parameter
  - Add `mockPolicyEvaluator` implementing `policy.Evaluator`
  - Update all `h.runtime.Execute/ExecuteStream` calls in test expectations for new signature
  - Add test: `X-Workspace-ID` present → workspaceID passed to runtime
  - Add test: `X-Workspace-ID` invalid UUID → 400
  - Add test: `X-Workspace-ID` absent → workspaceID nil, request proceeds
  - Add test: policy denial → 403 (distinct from 401)
  - Existing tests: update for new Execute/ExecuteStream signatures (add `nil` for workspaceID where not testing it)

**Definition of Done:**

- [ ] `X-Workspace-ID` header parsed and validated as UUID
- [ ] Invalid `X-Workspace-ID` returns 400 with clear error message
- [ ] Missing `X-Workspace-ID` results in nil workspaceID (not an error)
- [ ] Runtime calls pass workspaceID parameter
- [ ] `policy.ErrPolicyDenied` mapped to 403
- [ ] `core.ErrUnauthorized` still mapped to 401
- [ ] All handler tests updated for new runtime API
- [ ] New workspace header tests pass
- [ ] `go test ./internal/openaicompat/ -v` passes

**Verify:**

- `go test ./internal/openaicompat/ -v -count=1`
- `go vet ./internal/openaicompat/...`

---

### Task 7: Wire Pipeline in main.go and Remove NoopAuthorizer

**Objective:** Create the policy pipeline with ReBAC stages, wire it into the gateway runtime, replace `WithAuthorizer(NoopAuthorizer{})` with `WithPolicy(pipeline)`. Handle the case where SpiceDB is unavailable.

**Dependencies:** Task 2, Task 5, Task 6

**Files:**

- Modify: `cmd/server/main.go`

**Key Decisions / Notes:**

- **Pipeline construction** — after existing adapter creation (main.go:390-405), before runtime creation:
  ```go
  // Create policy pipeline with ReBAC stages
  var gwPolicy policy.Evaluator
  if rebacChecker, ok := rt.AuthzChecker.(*appRebac.Client); ok {
      gwPolicy = policy.NewPipeline(
          policy.WithPreflightStages(
              &aigateway.WorkspaceInvokeStage{Checker: rebacChecker},
              &aigateway.ModelUseStage{Checker: rebacChecker},
          ),
          policy.WithPostRouteStages(
              &aigateway.ProviderUseStage{Checker: rebacChecker},
          ),
      )
  } else {
      slog.Warn("SpiceDB not available — gateway policy evaluation disabled")
  }
  ```
- **Runtime creation** — replace `WithAuthorizer(aigateway.NoopAuthorizer{})` with `WithPolicy(gwPolicy)`:
  ```go
  gatewayRuntime := gwRuntime.New(
      gwRuntime.WithRouter(gwRouter),
      gwRuntime.WithBudgetChecker(gwBudgetChecker),
      gwRuntime.WithUsageRecorder(gwUsageRecorder),
      gwRuntime.WithCatalog(gwCatalog),
      gwRuntime.WithPolicy(gwPolicy),
  )
  ```
- **Graceful degradation:** When `rt.AuthzChecker` is not a `*appRebac.Client` (SpiceDB unavailable), `gwPolicy` is nil. Runtime skips both policy stages. This preserves the current NoopAuthorizer behavior — no regression.
- **Import additions:**
  ```go
  "github.com/redhat/chatplatform/pkg/aigateway/policy"
  ```
- **Import removals:** May be able to remove the `aigateway.NoopAuthorizer` reference. If `auth.go` is deleted in Task 5, ensure no other references to it from main.go.
- **Stage fields:** Verify whether `WorkspaceInvokeStage`, `ModelUseStage`, `ProviderUseStage` export their `Checker` field (uppercase) or use a constructor. If constructors: `aigateway.NewWorkspaceInvokeStage(rebacChecker)`. If exported field: `&aigateway.WorkspaceInvokeStage{Checker: rebacChecker}`. Plan assumes constructors for consistency.

**Definition of Done:**

- [ ] Pipeline created with WorkspaceInvokeStage, ModelUseStage (preflight) and ProviderUseStage (post-route)
- [ ] `WithAuthorizer(NoopAuthorizer{})` replaced with `WithPolicy(pipeline)`
- [ ] Graceful degradation: nil policy when SpiceDB unavailable
- [ ] Warning logged when SpiceDB unavailable
- [ ] `go build ./cmd/server/...` compiles
- [ ] `go vet ./...` clean
- [ ] Integration test: full pipeline (WorkspaceInvoke + ModelUse preflight, ProviderUse post-route) wired through Runtime with mock checker/router/executor — tests all-pass, preflight-deny, post-route-deny, checker-error scenarios
- [ ] `go test ./... -count=1` passes (full suite)

**Verify:**

- `go build ./cmd/server/...`
- `go test ./... -count=1`
- `go vet ./...`

## Design Decisions

- **PolicyEvaluator replaces Authorizer (decided):** Two-phase interface with `EvaluatePreflight` (before routing) and `EvaluatePostRoute` (after routing). Pre-route and post-route are materially different phases — `provider#use` depends on `RouteDecision.ProviderName` which only exists after `Route()`. Keeping pricing and budget as separate runtime concerns avoids turning policy into a catch-all.
- **policy.Request carries workspace context, not core.Principal (decided):** `core.Principal` is identity. `policy.Request` is the request-scoped evaluation context wrapping identity + model + workspace. This avoids overloading identity with request-scoped state.
- **Service-account identity fixed in middleware, fail closed (decided):** Middleware owns normalization of authenticated identity into `PrincipalContext`. Fixing only the handler would leave every other consumer exposed. Fail closed on non-UUID Subject because a partial principal would produce invalid ReBAC subjects downstream.
- **Workspace check optional in Phase 3 (decided):** `X-Workspace-ID` header parsed when present. When absent, `WorkspaceInvokeStage` skips. Enforcement is limited to `model#use` and `provider#use` for requests without workspace context. Phase 4+ workspace-scoped API keys will make workspace mandatory.
- **budget#consume deferred to Phase 8 (decided):** Budget system is user-scoped amount enforcement only. Service-account budget persistence is explicitly deferred. Adding ReBAC budget authorization now would force resource mapping decisions the current code does not support.
- **ErrPolicyDenied → 403, ErrUnauthorized → 401 (decided):** Distinct sentinel errors for "not authenticated" (no principal, bad token) vs "authenticated but not authorized for this resource" (principal exists but ReBAC check denied). Handler checks `policy.ErrPolicyDenied` first.
- **Graceful degradation when SpiceDB unavailable (decided):** Pipeline wiring uses type assertion on `rt.AuthzChecker`. If SpiceDB is not configured, policy evaluator is nil and both stages are skipped. This preserves current behavior (NoopAuthorizer allowed everything).

## Open Questions

None remaining — workspace context delivery, runtime API shape, service-account identity, budget scope, and error semantics all resolved.

## Forward Trace Summary

| Requirement | Next phase after Phase 3 |
|-------------|--------------------------|
| `AGW-R6` (budget#consume) | Phase 8 |
| `AGW-R6` (gateway_key, guardrail, agent, endpoint enforcement) | Phase 4+ as features are built |
| `AGW-R8` | Phase 5 |
| `AGW-R9` | Phase 6 |
| `AGW-R10` | Phase 4, then Phase 7 |
| `AGW-R11` | Phase 7 |
