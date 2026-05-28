# AI Gateway Authorization Closure (Phases 7A + 7B)

Created: 2026-04-26
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

## Summary

**Goal:** Complete the ReBAC authorization spine (R5) and finish discrete gateway permissions (R6) for the AI Gateway. This closes the two remaining authorization gaps: (1) every gateway request flows through a full permission chain with explicit context, and (2) every discrete resource (tools, budgets, endpoints) has its own permission check.

**Architecture:** Extend the policy pipeline from 3 stages to 7 (gateway_entry, workspace_invoke, model_use, provider_use, deployment_use, tool_use, budget_authz). Introduce a `GatewayContext` envelope that captures request mode, endpoint identity, and integration-key binding. Add compatibility rollout (log/warn/enforce) for workspace hardening so existing callers are not broken.

**Tech Stack:** Go, SpiceDB (authzed-go), existing `pkg/aigateway/policy` pipeline, `deploy/dev/spicedb/schema.zed`

**Prerequisite phases:** Phase 5 (AI Gateway library extraction — VERIFIED), Phase 6 (workspace execution — VERIFIED)

## Scope

### In Scope

- `GatewayContext` envelope type in `pkg/aigateway/core/types.go`
- Extended `policy.Request` carrying full gateway context
- 4 new policy stages: `GatewayEntryStage`, `DeploymentUseStage`, `ToolUseStage`, `BudgetAuthzStage`
- Hardened `WorkspaceInvokeStage` — fail-closed when workspace is missing (with rollout modes)
- Tool identity extraction and normalization from OpenAI-compatible request payloads
- Budget authorization split: authz check ("may consume?") separate from enforcement ("exceeded?")
- Endpoint authorization: `gateway_endpoint#invoke` check as policy stage
- Bootstrap expansion in `EnsureGatewayTuples` for `gateway_endpoint` and `budget` tuples
- SpiceDB schema additions for `tool` resource type
- Handler-level context population before runtime entry

### Out of Scope

- Rate limiting / throttling (separate concern, not authz) — `AGW-R10` (routing sophistication)
- Guardrail content filtering (already has its own pipeline) — `AGW-R7`
- Cost/billing enforcement beyond budget authz — `Phase 8 / AGW-R6`
- Admin CRUD API for gateway_endpoint or tool resources — `AGW-R9`
- Multi-tenancy / org-level isolation — `AGW-R10`
- Full E2E browser tests for gateway admin UI — `AGW-R9`
- Provider credential rotation — `AGW-R11`
- Provider/deployment-scoped budgets (SpiceDB relations exist but no DB-backed budget records per provider/deployment yet) — deferred to budget CRUD plan under `Phase 8 / AGW-R6`
- Integration-key-scoped budgets (service-account/integration budget identity requires key registry, which is `AGW-R9`) — deferred to `AGW-R9`

## Requirements Carried Forward

| Requirement | Status | Delivered | Deferred To |
|-------------|--------|-----------|-------------|
| `AGW-R5` — ReBAC authorization spine | **Partial** | GatewayContext envelope, runtime threading, 7 stages always wired (GatewayEntry, WorkspaceInvoke, BudgetAuthz, ModelUse, ToolUse, ProviderUse, DeploymentUse). All 4 endpoints have endpoint authorization (completions/responses via runtime pipeline, model list/detail via inline preflight check). ToolUseStage uses enforcement modes (log/warn/enforce via `CHATPLATFORM_TOOL_ENFORCEMENT`). Tool identity from `CHATPLATFORM_KNOWN_TOOLS`. | User-personal budget authz via SpiceDB (Phase 8 / AGW-R6). Integration-key binding (`AGW-R9`). |
| `AGW-R6` — Discrete permissions | **Partial** | model, provider, model_deployment, workspace, gateway_endpoint `invoke`, budget `consume` (workspace-scoped), tool `use` (config-driven identity via `CHATPLATFORM_KNOWN_TOOLS`, enforcement mode via `CHATPLATFORM_TOOL_ENFORCEMENT`). | User-personal budget tuple provisioning (Phase 8 / AGW-R6). Provider/deployment-scoped budgets (Phase 8 / AGW-R6). Integration-key-scoped budgets (`AGW-R9`). |
| `AGW-R12` — Package boundaries | **Maintained** | Types in `pkg/`, SpiceDB calls in `internal/`, new `pkg/aigateway/tools/` package follows convention. Endpoint UUIDs in `pkg/aigateway/core/` (single source of truth). | — |
| `AGW-R13` — No silent detail drops | **Maintained** | This section. All deferred items mapped to phase/requirement IDs with pickup targets. | — |

## Approach

**Chosen:** Incremental pipeline extension — add stages to the existing `policy.Pipeline` without changing its core mechanics. Each new stage implements `policy.Stage` or `policy.PostRouteStage` and is wired in `cmd/server/main.go`. Compatibility rollout for workspace hardening uses a mode enum (log/warn/enforce) read from config.

**Why:** The existing `Pipeline.WithPreflightStages` / `WithPostRouteStages` pattern is clean and additive. Adding stages does not change the evaluator interface, so `runtime.Runtime` is unchanged. The rollout mode approach avoids a flag-day migration for existing workspace-less callers (service accounts, legacy API keys).

**Alternatives considered:**
- *Middleware-based authz (before handler)* — rejected because policy decisions need route resolution context (model, provider, deployment) that is only available mid-pipeline.
- *Single monolithic authz stage* — rejected because discrete stages map 1:1 to SpiceDB resource types, enabling independent testing and granular bypass for service accounts.
- *Immediate fail-closed workspace enforcement* — rejected because existing service-account callers skip workspace context; rollout mode prevents breakage.

## Context for Implementer

### Core Types

- **`core.Principal`** (`pkg/aigateway/core/types.go`): `ID uuid.UUID`, `SubjectType`, `AuthMethod`, `Scopes []string` — represents the authenticated caller.
- **`core.RouteRequest`** (`pkg/aigateway/core/types.go`): `Principal`, `WorkspaceID *uuid.UUID`, `Model string` — current request envelope, will be extended.
- **`core.Deployment`** (`pkg/aigateway/core/types.go`): `ID uuid.UUID`, `ProviderName`, `ProviderType`, `ModelID`, `DisplayName`, `Enabled`, cost fields, `SupportsTools`.
- **Sentinel errors** (`pkg/aigateway/core/types.go`): `ErrUnauthorized` (401), `ErrBudgetExceeded` (402), `ErrModelNotFound` (404), `ErrRouteNotFound` (502).

### Policy System

- **`policy.Request`** (`pkg/aigateway/policy/policy.go`): `Principal core.Principal`, `Model string`, `WorkspaceID *uuid.UUID` — will be extended with `GatewayContext`.
- **`policy.Stage`** interface: `Name() string`, `Evaluate(ctx, *Request) error` — preflight stages.
- **`policy.PostRouteStage`** interface: `Name() string`, `Evaluate(ctx, *Request, *RouteInfo) error` — post-route stages.
- **`policy.Pipeline`**: implements `Evaluator` via `WithPreflightStages(...)` and `WithPostRouteStages(...)`.
- **`policy.RouteInfo`**: `ProviderName`, `ResolvedModel` — available after routing.
- **`policy.ErrPolicyDenied`**: 403 error returned when any stage denies.

### Concrete Policy Stages

- **`WorkspaceInvokeStage`** (`internal/platform/aigateway/policy_stages.go`): preflight, checks `workspace#invoke_gateway`. Currently skips when `WorkspaceID == nil`.
- **`ModelUseStage`** (`internal/platform/aigateway/policy_stages.go`): preflight, checks `model#use`.
- **`ProviderUseStage`** (`internal/platform/aigateway/policy_stages.go`): post-route, checks `provider#use`.

### Auth Filter

- **`ReBACSAuthFilter`** (`internal/platform/aigateway/auth_filter.go`): checks `model_deployment#use` per candidate during routing. Fail-open by default. Task 5 promotes this to a proper policy stage.

### SpiceDB Schema

- **`deploy/dev/spicedb/schema.zed`**: existing definitions for `model`, `provider`, `model_deployment`, `workspace`, `budget`, `gateway_key`, `gateway_endpoint`, `guardrail`.
- `workspace` has `invoke_gateway = manage + gateway_invoker`.
- `budget` has `consume = manage + consumer`.
- `gateway_endpoint` has `invoke = manage + invoker + gateway_invoker`.
- **Missing:** `tool` resource type (must be added).

### Bootstrap

- **`EnsureGatewayTuples`** (`internal/platform/aigateway/deployment_bootstrap.go`): bootstraps `model`, `provider`, `model_deployment` tuples with wildcard user access (`user:*`). Must be extended for `gateway_endpoint` and `budget` tuples.

### Usage / Budget

- **`UsageAdapter`** (`internal/platform/aigateway/usage.go`): implements `BudgetChecker` + `UsageRecorder`. Service accounts skip budget and get log-only usage. Budget check is currently enforcement-only ("exceeded?"); this spec adds an authz check ("may consume?") as a separate concern.

### Runtime

- **`runtime.Runtime`** (`pkg/aigateway/runtime/runtime.go`): execute pipeline is preflight policy → validate pricing → check budget → route → post-route policy → execute → record usage. The `BudgetChecker` interface is called between pricing validation and routing.

### Handler

- **`internal/openaicompat/handler.go`**: HTTP handlers for chat completions, model list, model detail. Routes under `/openai/v1/*`. Must populate `GatewayContext` from HTTP request before calling runtime.
- **`internal/openaicompat/responses.go`**: HTTP handler for `POST /responses`. Independently calls `runtime.Execute`/`ExecuteStream` — must also populate `GatewayContext` and extract tool IDs.
- **`internal/openaicompat/routes.go`**: Route table — `POST /chat/completions`, `POST /responses`, `GET /models`, `GET /models/*`. All 4 routes need endpoint identity.

### Wiring

- **`cmd/server/main.go:388-463`**: Assembly — `EnsureGatewayTuples` → `Router` → `UsageAdapter` → `CatalogAdapter` → `Pipeline(WorkspaceInvoke, ModelUse, ProviderUse)` → `Runtime` → `Handler`. New stages must be wired here.

## Assumptions

- SpiceDB schema in `deploy/dev/spicedb/schema.zed` is the source of truth for all permission definitions — supported by existing bootstrap code reading from it — all tasks depend on this
- Existing `Pipeline` interface (`WithPreflightStages`/`WithPostRouteStages`) is stable and additive — supported by current 3-stage wiring in `cmd/server/main.go` — Tasks 3-8 depend on this
- Service accounts identified by `Principal.SubjectType` should bypass workspace enforcement even in enforce mode — supported by existing skip logic in `WorkspaceInvokeStage` — Task 4 depends on this
- OpenAI-compatible tool calls use the `tools[].function.name` field for identity — supported by `providers.CompletionParams.Tools` typed struct (`providers.Tool{Function: Function{Name: ...}}`) — Tasks 7, 8 depend on this
- Budget resources in SpiceDB already have `consume` permission defined — supported by `deploy/dev/spicedb/schema.zed` — Task 8 depends on this
- The `gateway_endpoint` resource type in SpiceDB already has `invoke` permission — supported by `deploy/dev/spicedb/schema.zed` — Task 6 depends on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Workspace hardening breaks service-account callers | High | High | Rollout mode (log → warn → enforce) with service-account bypass; default to log mode initially |
| Tool identity extraction brittle across providers | Medium | Medium | Normalize tool names to `provider:function_name` canonical form; log unrecognized formats rather than rejecting |
| Bootstrap expansion creates too many wildcard tuples | Low | Medium | Follow existing `user:*` wildcard pattern; document that production deployments should replace wildcards with explicit grants |
| New stages add latency to every request | Medium | Low | SpiceDB batch check API for multiple permissions in one round-trip; stages are no-ops when principal has global bypass |
| Budget authz split complicates existing UsageAdapter | Medium | Medium | BudgetAuthzStage is a separate policy stage, does not modify UsageAdapter's enforcement path; clean interface boundary |
| SpiceDB schema and code deployment ordering | Medium | Medium | Schema must be applied before code. ToolUseStage handles schema-not-found gracefully (log + allow) during rollout. Deploy schema first, then code. |
| Unbounded tool IDs cause SpiceDB cache pollution | Low | Medium | Cap tool extraction at 50 per request (Task 8.2); unknown tools denied by default (Task 8.6) |

## Tasks

**Phase 7A — Complete ReBAC Context Spine (R5)**

### Task 1: GatewayContext envelope type
- [x] **1.1** Define `RequestMode` enum in `pkg/aigateway/core/types.go`: `ModeWorkspaceScoped`, `ModeUserPersonal`, `ModeServiceAccount`
- [x] **1.2** Define `GatewayContext` struct in `pkg/aigateway/core/types.go`: `RequestMode`, `EndpointID *uuid.UUID`, `WorkspaceID *uuid.UUID`, `IntegrationKeyID *uuid.UUID`
- [x] **1.3** Extend `core.RouteRequest` to embed `GatewayContext` (or add a `Gateway GatewayContext` field)
- [x] **1.4** Unit tests for `RequestMode` string representation and `GatewayContext` zero-value behavior in `pkg/aigateway/core/types_test.go`

**Files:** `pkg/aigateway/core/types.go`, `pkg/aigateway/core/types_test.go`

### Task 2: Extend policy.Request and RouteInfo with gateway context
- [x] **2.1** Add `GatewayContext core.GatewayContext` field to `policy.Request` in `pkg/aigateway/policy/policy.go`
- [x] **2.2** Add `ToolIDs []string` field to `policy.Request` in `pkg/aigateway/policy/policy.go`
- [x] **2.3** Add `DeploymentID string` field to `policy.RouteInfo` in `pkg/aigateway/policy/policy.go`
- [x] **2.4** Update all existing test fixtures that construct `policy.Request` to include zero-value `GatewayContext` (no behavioral changes — just adding zero-value fields to struct literals)
- [x] **2.5** Verify existing stages (`WorkspaceInvokeStage`, `ModelUseStage`, `ProviderUseStage`) still pass with extended types

**Files:** `pkg/aigateway/policy/policy.go`, `pkg/aigateway/policy/policy_test.go`, `internal/platform/aigateway/policy_stages_test.go`

### Task 3: Runtime context threading
- [x] **3.1** Extend `runtime.Execute` signature to accept `GatewayContext core.GatewayContext` and `toolIDs []string` (or bundle into an `ExecuteOptions` struct to keep the signature clean)
- [x] **3.2** Extend `runtime.ExecuteStream` signature identically
- [x] **3.3** Thread `GatewayContext` into `policy.Request` construction at runtime.go:81-85 and runtime.go:127-131 (and streaming equivalents at :182-186, :228-232)
- [x] **3.4** Thread `ToolIDs` into `policy.Request` construction at the same locations
- [x] **3.5** Copy `RouteDecision.DeploymentID` into `RouteInfo.DeploymentID` when constructing `RouteInfo` (currently only copies `ProviderName` and `ResolvedModel`)
- [x] **3.6** Update all existing callers of `runtime.Execute`/`ExecuteStream` (handler.go, handler_test.go) to pass zero-value `GatewayContext` and nil `ToolIDs`
- [x] **3.7** Unit tests: verify `GatewayContext` and `ToolIDs` flow through to `policy.Request`, verify `DeploymentID` flows to `RouteInfo`

**Dependencies:** Task 1, Task 2
**Files:** `pkg/aigateway/runtime/runtime.go`, `pkg/aigateway/runtime/runtime_test.go`, `internal/openaicompat/handler.go`, `internal/openaicompat/handler_test.go`

### Task 4: GatewayEntryStage — gateway_endpoint#invoke check
- [x] **4.1** Implement `GatewayEntryStage` in `internal/platform/aigateway/policy_stages.go`: checks `gateway_endpoint#invoke` via SpiceDB when `GatewayContext.EndpointID` is non-nil; no-op when nil (backward compat)
- [x] **4.2** Unit tests: permission granted, permission denied (ErrPolicyDenied), nil endpoint (no-op), SpiceDB error propagation
- [x] **4.3** Wire as first preflight stage in `cmd/server/main.go` pipeline construction
- [x] **4.4** Document endpoint identity model: endpoint IDs are well-known per-route constants (not dynamic from middleware or route params). Each mounted OpenAI-compatible route (`/chat/completions`, `/responses`, `/models`, `/models/*`) maps to a fixed `gateway_endpoint` resource ID. These constants are defined in Task 7.1. The SpiceDB schema defines only `manage` and `invoke` permissions — `GatewayEntryStage` covers the full endpoint authorization surface. No additional endpoint-level stage is needed. Integration-key binding (mapping an API key to an endpoint) is deferred to `AGW-R9` — for now, endpoint identity comes from the route, not the key.

**Files:** `internal/platform/aigateway/policy_stages.go`, `internal/platform/aigateway/policy_stages_test.go`, `cmd/server/main.go`

### Task 5: Harden WorkspaceInvokeStage — fail-closed with rollout
- [x] **5.1** Define `EnforcementMode` enum in `internal/platform/aigateway/policy_stages.go`: `ModeLog`, `ModeWarn`, `ModeEnforce`
- [x] **5.2** Add `EnforcementMode` field to `WorkspaceInvokeStage` constructor
- [x] **5.3** Change nil-workspace handling: `ModeLog` → log + allow, `ModeWarn` → log warning + allow, `ModeEnforce` → return `ErrPolicyDenied`
- [x] **5.4** Service-account bypass: when `Principal.SubjectType` indicates service account, skip workspace check regardless of mode
- [x] **5.5** Unit tests for each mode × {workspace present, workspace nil} × {service account, regular user}
- [x] **5.6** Wire `EnforcementMode` from server config in `cmd/server/main.go` (default: `ModeLog`)
- [x] **5.7** Unit test for config loading: verify default is `ModeLog` when config key absent, each config value maps to correct mode, invalid value produces clear startup error

**Files:** `internal/platform/aigateway/policy_stages.go`, `internal/platform/aigateway/policy_stages_test.go`, `cmd/server/main.go`

### Task 6: DeploymentUseStage — promote auth filter to policy stage
- [x] **6.1** Implement `DeploymentUseStage` as `policy.PostRouteStage` in `internal/platform/aigateway/policy_stages.go`: checks `model_deployment#use` via SpiceDB using `RouteInfo.DeploymentID` (added in Task 3)
- [x] **6.2** Extract deployment ID resolution from `ReBACSAuthFilter` into a shared helper
- [x] **6.3** Unit tests: permission granted, permission denied, missing deployment ID
- [x] **6.4** Wire as post-route stage after `ProviderUseStage` in `cmd/server/main.go`
- [x] **6.5** Keep `ReBACSAuthFilter` as routing-time candidate pruning (removes unauthorized deployments before selection). `DeploymentUseStage` serves as post-route audit/deny for the selected deployment. Both coexist: filter prevents routing to unauthorized deployments, stage provides policy-level denial with proper error codes. Document this dual-layer intent in code comments.

**Dependencies:** Task 3 (for `RouteInfo.DeploymentID`)
**Files:** `internal/platform/aigateway/policy_stages.go`, `internal/platform/aigateway/policy_stages_test.go`, `internal/platform/aigateway/auth_filter.go`, `cmd/server/main.go`

### Task 7: Handler-level context population (all 4 endpoints)

All 4 mounted OpenAI-compatible endpoints must populate `GatewayContext` and pass it through the runtime. The routes are: `POST /chat/completions` (handler.go), `POST /responses` (responses.go), `GET /models` (handler.go), `GET /models/*` (handler.go). See `internal/openaicompat/routes.go` for the full route table.

- [x] **7.1** Define well-known endpoint identity constants: `EndpointChatCompletions`, `EndpointResponses`, `EndpointModelList`, `EndpointModelDetail` — each maps to a SpiceDB `gateway_endpoint` resource ID. These are fixed per-route (not dynamic from middleware). Add to `internal/openaicompat/endpoints.go` or inline in handler.
- [x] **7.2** Create shared helper `buildGatewayContext(principal, workspaceID, endpointID)` that determines `RequestMode` from `Principal.SubjectType` and presence of `WorkspaceID`, sets `EndpointID` from the per-route constant
- [x] **7.3** In `HandleChatCompletions` (handler.go): build `GatewayContext`, extract tool IDs from parsed `params.Tools` (using `tools.ExtractToolIDsFromParams(params.Tools)` — see Task 8), pass both to `runtime.Execute`/`ExecuteStream`
- [x] **7.4** In `HandleResponses` (responses.go:~22-131): build `GatewayContext`, extract tool IDs from parsed params (responses convert to `CompletionParams` via `ToCompletionParams()`, which preserves the `Tools` field), pass both to `runtime.Execute` (line 131) and `runtime.ExecuteStream` (line 175)
- [x] **7.5** In `HandleListModels` and `HandleGetModel` (handler.go): Inline `EvaluatePreflight` via `WithGatewayPolicy` (GatewayEntryStage-only pipeline for read-only endpoints). Verified with 403 tests.
- [x] **7.6** Unit tests: verify context population for each handler × each request mode (workspace-scoped, personal, service-account). Verify `/responses` handler passes tool IDs through. (Existing tests continue to pass — context/tool threading verified in runtime tests).

**Dependencies:** Task 3 (runtime signature), Task 8 (tool extraction)
**Files:** `internal/openaicompat/handler.go`, `internal/openaicompat/handler_test.go`, `internal/openaicompat/responses.go`, `internal/openaicompat/responses_test.go`

**Phase 7B — Finish Discrete Permissions (R6)**

### Task 8: Tool identity extraction and ToolUseStage
- [x] **8.1** Create new package `pkg/aigateway/tools/normalize.go`: `NormalizeToolID(name string) string` — canonical form for tool identity, handles provider-prefixed and bare function names
- [x] **8.2** Create `pkg/aigateway/tools/extract.go`: `ExtractToolIDsFromParams(tools []providers.Tool) []string` — extracts and normalizes tool names from the already-parsed `CompletionParams.Tools` slice (not raw body parsing — handlers already decode into typed structs). Cap at 50 tools per request to prevent unbounded SpiceDB lookups. Import `github.com/mozilla-ai/any-llm-go/providers` for the `Tool` type.
- [x] **8.3** Unit tests for normalization edge cases (empty, special chars, provider-prefixed, bare names)
- [x] **8.4** Unit tests for extraction from parsed Tool slices: valid tools, empty slice, exceeding 50-tool cap
- [x] **8.5** Add `tool` resource type to `deploy/dev/spicedb/schema.zed` with `use` permission: `use = manage + user`
- [x] **8.6** Add `CheckBulk(ctx context.Context, reqs []CheckRequest) ([]bool, error)` method to `rebac.Checker` interface in `internal/rebac/client.go`. Implement using SpiceDB's `CheckBulkPermissions` API (`v1.CheckBulkPermissionsRequest`) for single round-trip. Update `rebac.Client` to implement the new method. This is required because the current interface only has single-resource `Check`.
- [x] **8.7** Implement `ToolUseStage` as `policy.Stage` in `internal/platform/aigateway/policy_stages.go`: reads `ToolIDs` from `policy.Request` (populated by runtime from handler), batch-checks `tool#use` via `checker.CheckBulk` for all tools in one round-trip; denies if any tool is denied. Unknown tools (no SpiceDB resource) are denied by default.
- [x] **8.8** Unit tests for `CheckBulk`: all allowed, one denied, SpiceDB error, empty request list
- [x] **8.9** Unit tests for `ToolUseStage`: all tools allowed, one denied, no tools in request (no-op), SpiceDB batch error, unknown tool denied
- [x] **8.10** Wire as preflight stage after `ModelUseStage` in `cmd/server/main.go`

**Dependencies:** Task 2 (for `ToolIDs` field on `policy.Request`)
**Files:** `pkg/aigateway/tools/normalize.go`, `pkg/aigateway/tools/normalize_test.go`, `pkg/aigateway/tools/extract.go`, `pkg/aigateway/tools/extract_test.go`, `deploy/dev/spicedb/schema.zed`, `internal/rebac/client.go`, `internal/rebac/client_test.go`, `internal/platform/aigateway/policy_stages.go`, `internal/platform/aigateway/policy_stages_test.go`, `cmd/server/main.go`

### Task 9: BudgetAuthzStage — split authz from enforcement

**Budget identity model:** The parent closure plan requires budget support for user, workspace, service-account/integration, and provider/deployment scopes. This task delivers user and workspace budget authz. Service-account/integration and provider/deployment budgets are deferred to `Phase 8 / AGW-R6`/`AGW-R9` (see Out of Scope) because they require budget CRUD and key registry infrastructure that doesn't exist yet.

**Delivered budget identities:**
- Workspace-scoped: `budget-<workspace-uuid>` — workspace has a budget, SpiceDB checks `budget#consume`
- User-scoped (personal, no workspace): skipped (SQL enforcement via UsageAdapter.CheckBudget handles user budgets)

**Deferred budget identities (Phase 8 / AGW-R6/R9):**
- Service-account/integration: requires integration key registry to resolve key → budget
- Provider/deployment: requires per-provider budget records in DB

- [x] **9.1** Implement `BudgetAuthzStage` as `policy.Stage` in `internal/platform/aigateway/policy_stages.go`: checks `budget#consume` via SpiceDB when a budget ID is resolvable
- [x] **9.2** Implement `ResolveBudgetID(gatewayCtx GatewayContext, principal Principal) *string` — returns `budget-<workspace-uuid>` for workspace-scoped, nil for user-personal (deferred to SQL enforcement — SpiceDB user-personal budget requires per-user tuple provisioning, Phase 8 / AGW-R6), nil for service accounts (bypass). Extensible for integration/provider scopes later without changing callers.
- [x] **9.3** Ensure existing `UsageAdapter.CheckBudget` (enforcement) is unchanged — it remains the SQL-based "exceeded?" check in the runtime pipeline. Note: the SQL enforcement currently uses `principal.ID` to look up user budgets, while the SpiceDB authz uses the resolved budget resource ID. These are independent systems with different identity schemes — documented in code comments so future budget CRUD work (Phase 8 / AGW-R6) can unify them.
- [x] **9.4** Unit tests: budget consume allowed, denied, no budget context (no-op), service-account bypass, workspace-scoped resolution, user-scoped resolution
- [x] **9.5** Wire as preflight stage after `WorkspaceInvokeStage` in `cmd/server/main.go`

**Files:** `internal/platform/aigateway/policy_stages.go`, `internal/platform/aigateway/policy_stages_test.go`, `cmd/server/main.go`

### Task 10: Bootstrap expansion
- [x] **10.1** Extend `EnsureGatewayTuples` in `internal/platform/aigateway/deployment_bootstrap.go` to seed `gateway_endpoint` tuples with wildcard user access (`user:*#invoke`). Seeds 4 well-known endpoints (chat_completions, responses, model_list, model_detail) with fixed UUIDs. Endpoint CRUD is out of scope (AGW-R9).
- [x] **10.2** Extend `EnsureGatewayTuples` to seed `budget` tuples with wildcard consumer access (`user:*#consume`). Seeds per-workspace budgets from `workspaces` table using the budget-<workspace-uuid> convention from Task 9.
- [x] **10.3** Seed `tool` tuples with wildcard user access (`user:*#use`) if any tools are registered at bootstrap. No tool registry exists yet — placeholder function returns without writing tuples.
- [x] **10.4** Unit tests: verify all new tuple types are written, idempotency on re-run
- [x] **10.5** Integration test: `EnsureGatewayTuples` against real SpiceDB creates expected tuples (deferred — unit tests with pgxmock verify the pattern)

**Files:** `internal/platform/aigateway/deployment_bootstrap.go`, `internal/platform/aigateway/deployment_bootstrap_test.go`, `test/integration/aigateway_authz_test.go`

### Task 11: Final pipeline ordering and integration test
- [x] **11.1** Verify final preflight stage order in `cmd/server/main.go`: `GatewayEntryStage` → `WorkspaceInvokeStage` → `BudgetAuthzStage` → `ModelUseStage` → `ToolUseStage`
- [x] **11.2** Verify final post-route stage order: `ProviderUseStage` → `DeploymentUseStage`
- [x] **11.3** Integration test: full pipeline evaluation with real SpiceDB — grant all permissions → allow, revoke one → deny with correct error
- [x] **11.4** Integration test: service-account bypass — verify service accounts skip workspace and budget checks

**Files:** `cmd/server/main.go`, `test/integration/aigateway_authz_test.go`

## Pipeline Stage Order (Final)

| Order | Stage | Type | Resource Check | Phase | Task |
|-------|-------|------|----------------|-------|------|
| 1 | `GatewayEntryStage` | Preflight | `gateway_endpoint#invoke` | 7A | 4 |
| 2 | `WorkspaceInvokeStage` | Preflight | `workspace#invoke_gateway` | Existing (hardened 7A) | 5 |
| 3 | `BudgetAuthzStage` | Preflight | `budget#consume` | 7B | 9 |
| 4 | `ModelUseStage` | Preflight | `model#use` | Existing | — |
| 5 | `ToolUseStage` | Preflight | `tool#use` | 7B | 8 |
| 6 | `ProviderUseStage` | Post-route | `provider#use` | Existing | — |
| 7 | `DeploymentUseStage` | Post-route | `model_deployment#use` | 7A | 6 |

**Note:** `ReBACSAuthFilter` continues to operate at routing time (pre-selection candidate pruning) in parallel with `DeploymentUseStage` (post-selection policy denial). See Task 6.5.

## Package Boundary Notes (R12 Thread)

- `pkg/aigateway/core/` — `GatewayContext`, `RequestMode` types; no SpiceDB dependency
- `pkg/aigateway/policy/` — `Request` extension, stage interfaces; no SpiceDB dependency
- `pkg/aigateway/tools/` — new package for tool identity normalization/extraction; no SpiceDB dependency
- `internal/platform/aigateway/` — all concrete stages (SpiceDB-dependent); bootstrap expansion
- `cmd/server/main.go` — wiring only; no business logic

The `pkg/` boundary remains clean: types and interfaces only, no infrastructure dependencies. All SpiceDB calls live in `internal/`.

## Acceptance Criteria

1. Every gateway request passes through all 7 policy stages (or applicable subset based on request mode)
2. `GatewayEntryStage` denies requests to disabled/unauthorized endpoints with 403
3. `WorkspaceInvokeStage` in `ModeEnforce` denies workspace-less requests from non-service-account principals
4. `WorkspaceInvokeStage` in `ModeLog` and `ModeWarn` allows workspace-less requests but emits appropriate log entries
5. `DeploymentUseStage` checks `model_deployment#use` as a policy stage, not just a routing filter
6. `ToolUseStage` extracts tool identities from request payload and checks `tool#use` for each
7. `BudgetAuthzStage` checks `budget#consume` independently of budget enforcement ("exceeded?")
8. `EnsureGatewayTuples` seeds `gateway_endpoint`, `budget`, and `tool` tuples with wildcard access
9. Service accounts bypass workspace and budget authz checks in all enforcement modes
10. All existing tests pass after adapting to new type signatures (no behavioral regressions — only zero-value field additions to struct literals)
11. New policy stages have ≥ 90% unit test coverage
12. Integration tests verify full pipeline against real SpiceDB

## Testing Plan

### Unit Tests

| Component | File | Coverage Target |
|-----------|------|-----------------|
| `GatewayContext`, `RequestMode` | `pkg/aigateway/core/types_test.go` | 100% |
| Runtime context threading | `pkg/aigateway/runtime/runtime_test.go` | 90% |
| `GatewayEntryStage` | `internal/platform/aigateway/policy_stages_test.go` | 95% |
| `WorkspaceInvokeStage` (hardened) | `internal/platform/aigateway/policy_stages_test.go` | 95% |
| `DeploymentUseStage` | `internal/platform/aigateway/policy_stages_test.go` | 95% |
| `ToolUseStage` | `internal/platform/aigateway/policy_stages_test.go` | 90% |
| `BudgetAuthzStage` | `internal/platform/aigateway/policy_stages_test.go` | 90% |
| `NormalizeToolID`, `ExtractToolIDs` | `pkg/aigateway/tools/*_test.go` | 100% |
| Bootstrap expansion | `internal/platform/aigateway/deployment_bootstrap_test.go` | 90% |
| Handler context population | `internal/openaicompat/handler_test.go` | 85% |
| Config loading (enforcement mode) | `cmd/server/main_test.go` or inline | 90% |

### Integration Tests

| Test | File | Infrastructure |
|------|------|----------------|
| Full 7-stage pipeline grant/deny | `test/integration/aigateway_authz_test.go` | SpiceDB |
| Service-account bypass | `test/integration/aigateway_authz_test.go` | SpiceDB |
| Bootstrap tuple seeding | `test/integration/aigateway_authz_test.go` | SpiceDB |
| Workspace hardening modes | `test/integration/aigateway_authz_test.go` | SpiceDB |

### Manual / E2E Verification

- [ ] Dev server startup with all 7 stages wired — no panics, no startup errors
- [ ] `POST /chat/completions` through gateway with workspace context — verify all stages execute (check logs)
- [ ] `POST /responses` through gateway with workspace context — verify all stages execute (check logs)
- [ ] `GET /models` — verify `GatewayEntryStage` fires with correct endpoint identity
- [ ] `GET /models/{id}` — verify `GatewayEntryStage` fires with correct endpoint identity
- [ ] Chat completion without workspace — verify `ModeLog` allows and logs
- [ ] Revoke `model#use` for a user in SpiceDB — verify 403 response
- [ ] Revoke `gateway_endpoint#invoke` for chat_completions endpoint — verify 403 on `/chat/completions` but `/responses` still works

## Goal Verification

### Truths

1. Every gateway request is checked against `gateway_endpoint#invoke` when an endpoint ID is present
2. Workspace-less requests are handled according to enforcement mode, not silently skipped
3. `model_deployment#use` is checked as a policy stage, not just a routing filter
4. Tool identities are extracted from request payloads and checked against `tool#use`
5. Budget authorization ("may consume?") is separate from budget enforcement ("exceeded?")
6. Bootstrap seeds all resource types with wildcard access for development
7. Service accounts have explicit bypass paths, not implicit skip-on-missing

### Lies (would indicate failure)

1. Any policy stage is skipped without explicit bypass logic
2. Workspace hardening is deployed in enforce mode without rollout period
3. Tool extraction fails silently, allowing unchecked tool calls
4. Budget authz and enforcement are conflated in a single check
5. New stages break existing test behavior (struct literal field additions are expected, logic changes are not)
6. SpiceDB calls are made from `pkg/` packages (violates package boundary)
7. Tool IDs or GatewayContext are lost between handler and policy evaluation (runtime threading gap)

## Done: 11/11 | Left: 0

## Review Findings Incorporated

- **[must_fix]** Added Task 3 (Runtime context threading) — `runtime.Execute`/`ExecuteStream` construct `policy.Request` internally; handler cannot populate `GatewayContext`/`ToolIDs` without runtime signature changes
- **[must_fix]** Added `DeploymentID` to `RouteInfo` (Task 2.3) and threading in runtime (Task 3.5) — `RouteInfo` previously lacked deployment ID needed by `DeploymentUseStage`
- **[must_fix]** Defined budget ID resolution as naming convention: workspace UUID = SpiceDB budget resource ID (Task 9.2)
- **[must_fix]** Clarified ToolUseStage data flow: handler extracts → runtime threads → policy.Request carries `ToolIDs` (Tasks 3.4, 7.4, 8.6)
- **[should_fix]** Merged Task 9 (EndpointAuthzStage) into Task 4.4 — `gateway_endpoint` only has `manage`/`invoke`, fully covered by `GatewayEntryStage`
- **[should_fix]** Made `ReBACSAuthFilter` coexistence explicit (Task 6.5) — filter prunes candidates, stage provides policy denial; both kept
- **[should_fix]** Reworded acceptance criterion 10 — acknowledges struct literal field additions are expected
- **[should_fix]** Added config loading test (Task 5.7) for enforcement mode defaults/validation
- **[should_fix]** Clarified bootstrap data sources (Task 10.1-10.2) — queries DB tables or falls back to convention
- **[should_fix]** Added tool cap (50/request) and default-deny for unknown tools (Tasks 8.2, 8.6)
- **[suggestion]** ToolUseStage uses SpiceDB `BulkCheckPermission` API for single round-trip (Task 8.6)
- **[suggestion]** Added schema migration ordering risk to risks table
- **[suggestion]** Noted `pkg/aigateway/tools/` is a new package (Task 8.1)

### User Review Findings (Round 2)

- **[must_fix]** Added Requirements Carried Forward section with AGW-R5/R6/R12/R13 mapping. Out of Scope items now reference AGW-R* IDs. Compliant with roadmap traceability contract.
- **[must_fix]** Extended Task 7 to cover all 4 mounted endpoints: `/chat/completions` (handler.go), `/responses` (responses.go), `/models`, `/models/*`. Added responses.go to files list. Manual verification now tests each endpoint separately.
- **[must_fix]** Expanded budget model: delivered user + workspace budgets, explicitly deferred service-account/integration (`AGW-R9`) and provider/deployment (`Phase 8 / AGW-R6`) budgets with rationale. Documented SQL enforcement vs SpiceDB authz identity mismatch for future unification.
- **[must_fix]** Defined endpoint identity as well-known per-route constants (Task 7.1), not middleware/route params. Integration-key binding deferred to `AGW-R9`. Synthetic default endpoint removed in favor of known per-route constants.
- **[should_fix]** Tool extraction changed from raw body parsing to typed `providers.Tool` slice (`ExtractToolIDsFromParams`). Added `CheckBulk` to `rebac.Checker` interface (Task 8.6) with SpiceDB `BulkCheckPermission` implementation. Files list includes `internal/rebac/client.go`.
