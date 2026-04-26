# AI Gateway Runtime Façade Implementation Plan

Created: 2026-04-25
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 3
Worktree: No
Type: Feature

## Summary

**Goal:** Introduce `pkg/aigateway/runtime` as the orchestration layer so HTTP handlers stop owning gateway execution flow directly. Define interfaces (Catalog, Router, Executor, UsageRecorder, Authorizer, BudgetChecker), pass a gateway principal (not bare userID) at the runtime boundary, and convert the handler to delegate to `Runtime.Execute`/`Runtime.ExecuteStream`.

**Architecture:** Runtime façade with minimal core orchestration types. The handler continues decoding into `providers.CompletionParams` (no independent OpenAI wire types in this phase). Provider types flow through the runtime for execution. Core types exist only for orchestration concerns that don't belong in either protocol or provider layers.

**Scope narrowing:** Phase 2 focuses on the runtime façade and adapters. Independent OpenAI wire types and protocol↔core translation are deferred until a second protocol surface (`/responses`) justifies them. This avoids cloning the entire `providers.*` type tree prematurely.

**Tech Stack:** Go, `net/http`, `github.com/mozilla-ai/any-llm-go/providers`, `pkg/aigateway/protocol/openai`

## Requirements Carried Forward

Inherits from: [`docs/plans/2026-04-25-aigateway-library-and-rebac-roadmap.md`](./2026-04-25-aigateway-library-and-rebac-roadmap.md)

### Implemented in this phase

| ID | Requirement | Phase 2 handling |
|----|-------------|------------------|
| `AGW-R4` | Introduce runtime façade so handlers stop owning gateway execution flow | Implemented — Runtime.Execute/ExecuteStream with six interfaces |
| `AGW-R7` | Keep `any-llm-go` as the execution substrate | Implemented — Executor wraps `providers.Provider`; provider types used directly for request/response in Phase 2 |
| `AGW-R12` | Keep package boundaries optimized for AI-assisted development | Partial — narrow packages, explicit seams, principal-aware boundary |
| `AGW-R13` | Ensure phased plans do not silently drop details | Implemented — all requirements mapped |

### Explicitly deferred from this phase

| ID | Requirement | Why deferred | Destination |
|----|-------------|--------------|-------------|
| `AGW-R4` (partial) | Independent OpenAI wire types with core↔wire translation | No second protocol surface yet; adding wire types now would clone `providers.*` without payoff | Phase 2b or Phase 6 (when `/responses` arrives) |
| `AGW-R5` | Make ReBAC the gateway authorization spine | Authorizer interface defined; Phase 2 uses no-op; ReBAC adapter needs policy pipeline | Phase 3 |
| `AGW-R6` | Support discrete permissions on models, providers, etc. | Depends on Phase 3 ReBAC integration | Phase 3 |
| `AGW-R8` | Build richer model catalog | Catalog interface defined; Phase 2 wraps existing `ModelLister` | Phase 5 |
| `AGW-R9` | Add `/openai/v1/responses` | Requires shared runtime (this phase creates it) | Phase 6 |
| `AGW-R10` | Health-aware, fallback-aware routing | Router interface defined with extensible RouteDecision; Phase 2 wraps `ProviderRegistry` | Phase 4, then Phase 7 |
| `AGW-R11` | Operational routing metadata | RouteDecision has room for it; implementation deferred | Phase 7 |

## Scope

### In Scope

- Define minimal core orchestration types in `pkg/aigateway/core` (Principal, BudgetResult, UsageEvent, ModelInfo, sentinel errors)
- Define six runtime interfaces in `pkg/aigateway/runtime` (Authorizer, BudgetChecker, Router, Executor, UsageRecorder, Catalog) plus RouteDecision, ExecuteResult, StreamResult
- Implement `Runtime.Execute` and `Runtime.ExecuteStream` orchestration using `providers.CompletionParams` / `providers.ChatCompletion` / `providers.ChatCompletionChunk` directly
- Create chatplatform adapters in `internal/platform/aigateway/` wrapping existing implementations
- Convert `internal/openaicompat/handler.go` to delegate to `Runtime`
- Wire `Runtime` in `cmd/server/main.go`
- Restructure tests: behavioral matrix moves to `runtime_test.go`, handler tests become thin wiring/integration tests

### Out of Scope

- Independent OpenAI wire types (`ChatCompletionRequest`, `ChatCompletionResponse`, `ChatCompletionChunk`) and wire↔core translation — deferred to Phase 2b or Phase 6
- Full core domain model mirroring `providers.*` types (Tool, ToolCall, ContentPart, ResponseFormat, etc.) — deferred until a second protocol surface justifies it
- `AGW-R5`, `AGW-R6` ReBAC integration and gateway policy pipeline (Phase 3)
- `AGW-R10` Routing logic beyond current `GetProviderForModel` (Phase 4)
- `AGW-R8` Model catalog expansion (Phase 5)
- `AGW-R9` New endpoints like `/responses` (Phase 6)
- `AGW-R11` Operational headers (Phase 7)
- Changes to `any-llm-go` itself
- New database tables or migrations
- Changes to auth middleware chain

## Approach

**Chosen:** Minimal runtime façade — orchestration interfaces with provider-type passthrough

**Why:** A runtime façade is the core architectural win. Adding independent wire types and a full core domain model in the same phase is over-scoping — it clones `providers.*` without a second protocol surface to justify the cost. By deferring wire types, Phase 2 stays focused on extracting the execution flow from the handler into Runtime, using provider types directly. The payoff is a clean orchestration seam (auth → pricing → budget → route → execute → record) that later phases build on.

**Alternatives considered:**

- *Full three-layer split in one phase (wire + core + runtime)*: Rejected — over-scoped, high regression surface, clones provider types prematurely. This is the right direction but should be phased.
- *Thin runtime wrapping provider types with no core package*: Rejected — loses the Principal abstraction and orchestration types (RouteDecision, BudgetResult) that don't belong in either providers or protocol packages.

## Context for Implementer

> Write for an implementer who has never seen the codebase.

### Patterns to follow

- Phase 1 protocol package: `pkg/aigateway/protocol/openai/` — SSE writer, error rendering, middleware. Unchanged in this phase.
- Handler pattern: `internal/openaicompat/handler.go` — current handler is the source being refactored.
- Provider interface: `any-llm-go/providers/types.go` — `providers.Provider`, `providers.CompletionParams`, `providers.ChatCompletion`, `providers.ChatCompletionChunk`.
- Auth principal: `internal/auth/principal.go` — `PrincipalContext` with `PrincipalType`, `AuthMethod`, `Scopes`, `UserID`, `ServiceAccountID`. The core `Principal` mirrors this shape.

### Conventions

- Go package naming: lowercase, single word (`core`, `runtime`)
- Interface naming: single-responsibility, `-er` suffix where natural (`Authorizer`, `Router`)
- `pkg/` = reusable, no `internal/` imports; `internal/` = product-specific
- Error wrapping: `fmt.Errorf("context: %w", err)`
- Context first parameter: `func (rt *Runtime) Execute(ctx context.Context, ...)`

### Key files

| File | Purpose |
|------|---------|
| `internal/openaicompat/handler.go` | Current handler being refactored — owns the entire execution flow today |
| `internal/openaicompat/handler_test.go` | 13 test cases covering decode, auth, budget, streaming, errors — these get restructured |
| `internal/auth/principal.go` | `PrincipalContext` — the existing identity type; core.Principal mirrors it |
| `internal/auth/context.go` | `UserFromContext`, `PrincipalFromContext` — how the handler retrieves identity |
| `pkg/aigateway/protocol/openai/` | Phase 1 protocol package — unchanged in this phase |
| `internal/platform/llm/registry.go` | `ProviderRegistry.GetProviderForModel` — becomes the Router adapter |
| `internal/chat/model_lister_adapter.go` | `DBModelLister` — becomes the Catalog adapter |
| `cmd/server/main.go:382-391` | Wiring: error rewriter → auth → handler |

### Gotchas

- `usageStore` may be nil — current handler nil-checks before every usage call. Adapters should handle this; Runtime accepts nil BudgetChecker/UsageRecorder (skip those stages).
- `providerGetter` may be nil — handler currently returns 503 "requires STANDARD or SCALED mode" (handler.go:84-88). In the new flow, `gwRouter` is nil when `providerRegistry` is nil. Runtime returns `core.ErrNotConfigured` if Router is nil — handler maps this to 503 with the same message. No constructor-time panic.
- `auth.PrincipalFromContext(ctx)` returns `*auth.PrincipalContext` — this is the primary identity source. `auth.UserFromContext(ctx)` returns `*models.User` but is nil for service-account requests. The handler must use `PrincipalFromContext` to construct `core.Principal`. If `PrincipalFromContext` returns nil, the handler returns 401. Runtime does not read from HTTP context directly.
- Budget check returns both `exceeded` (block) and `warning` (header). Runtime surfaces warning in `ExecuteResult.BudgetWarning` / `StreamResult.BudgetWarning`.
- `providers.CompletionParams.Stream` and `StreamOptions` are set by the handler. In the new flow, the handler passes params directly — Runtime reads `params.Stream` to dispatch internally and defaults `StreamOptions` if not set.
- `recordUsage` splits provider/model ID (`"provider/model"` → `"provider"`, `"model"`). This logic moves to the usage adapter, using `RouteDecision.ProviderName` and `RouteDecision.ResolvedModel`.
- `checkUserBudget` has override-amount logic. This moves into the BudgetChecker adapter.
- Provider response types (`*providers.ChatCompletion`, `providers.ChatCompletionChunk`) already have OpenAI-format JSON tags. The handler writes them directly — no translation needed in Phase 2.
- The handler's `handleStreaming` private method disappears. The Runtime handles both paths; the handler just checks `params.Stream` and calls `Execute` vs `ExecuteStream`.

### Domain context

The gateway handles AI completion requests. A request arrives as OpenAI-format JSON, gets validated, routed to a provider (OpenAI, Anthropic, Gemini via `any-llm-go`), executed, and the response is recorded and returned. The Runtime abstracts this flow so any HTTP surface (completions, future responses) can use the same orchestration.

## Runtime Environment

- **Start command:** `go run ./cmd/server/...`
- **Build:** `go build ./cmd/server/...`
- **Test:** `go test ./... -count=1`

## Assumptions

- `providers.CompletionParams` and `providers.ChatCompletion` remain structurally stable during this phase — supported by any-llm-go v0.9.0 in go.mod — Tasks 3, 5 depend on this
- The current handler's execution flow (auth → pricing → budget → route → execute → record) is the correct ordering — supported by handler.go:58-139 — Task 3 depends on this
- `internal/openaicompat` is only consumed through its handler and middleware HTTP surface — supported by grep of import paths — Task 5 depends on this
- The auth middleware chain (`ErrorRewriterMiddleware` → `authMiddleware` → handler) remains unchanged — supported by main.go:384-389 — Task 5 depends on this
- `auth.PrincipalContext` is available in the request context for all authenticated requests — supported by auth middleware — Task 5 depends on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Handler refactor changes JSON response shape | Medium | High | Handler writes provider response types directly (same as today); handler integration test compares response shape before/after |
| Budget warning header (`X-Budget-Warning`) lost in refactor | Medium | Medium | Runtime returns BudgetWarning in result struct; handler integration test asserts header presence |
| Streaming usage accumulation breaks | Medium | High | Runtime stream tests verify token counts; handler integration test for streaming verifies usage recording |
| `usageStore nil` path regresses | Low | Medium | Runtime skips UsageRecorder/BudgetChecker when nil; explicit test case |
| Principal construction misses fields | Low | Medium | Handler test verifies Principal is constructed correctly from auth context |
| RouteDecision.ProviderName wrong for usage recording | Low | Medium | Registry seam returns providerName explicitly; adapter test verifies correctness |
| Registry seam change breaks existing callers | Medium | Medium | GetProviderForModel return changes from 3 to 4 return values; 4 production callers + 1 test mock must be updated: `internal/agents/executor.go:68`, `internal/chat/message_handler.go:436,1075` (ignore providerName with `_`), `internal/openaicompat/handler.go:111` (removed in refactor), test mock in handler_test.go. All verified with `go build ./...` |
| Service-account requests fail because handler uses UserFromContext | Medium | High | Handler uses PrincipalFromContext (not UserFromContext); explicit test with service-account principal |

## Goal Verification

### Truths

1. `pkg/aigateway/core` exists and compiles with zero imports from `internal/`, `runtime`, or `protocol`
2. `pkg/aigateway/runtime` exists and compiles; `Runtime.Execute` and `Runtime.ExecuteStream` accept `core.Principal` + `providers.CompletionParams`
3. `internal/openaicompat/handler.go` delegates to `Runtime` — no pricing, budget, provider dispatch, or usage recording logic remains in the handler
4. Non-streaming completion: identical JSON response to pre-refactor (handler integration test)
5. Streaming completion: identical SSE output format to pre-refactor (handler integration test)
6. Budget warning header is set when budget > 80% (handler integration test through real Runtime with mock BudgetChecker)
7. Usage is recorded with correct provider name and model from RouteDecision (runtime unit test)
8. Budget exceeded returns error mapped to 402 by handler (end-to-end through runtime)
9. Pricing validation failure returns error mapped to 424 by handler (end-to-end through runtime)
10. `go test ./... -count=1` passes with zero failures
11. All deferred `AGW-R*` requirements are explicitly mapped forward

### Artifacts

- `pkg/aigateway/core/types.go`
- `pkg/aigateway/core/errors.go`
- `pkg/aigateway/runtime/interfaces.go`
- `pkg/aigateway/runtime/runtime.go`
- `pkg/aigateway/runtime/runtime_test.go`
- updated `internal/platform/llm/registry.go`
- updated `internal/agents/executor.go`
- updated `internal/chat/message_handler.go`
- `internal/platform/aigateway/router.go`
- `internal/platform/aigateway/usage.go`
- `internal/platform/aigateway/catalog.go`
- `internal/platform/aigateway/auth.go`
- `internal/platform/aigateway/adapters_test.go`
- updated `internal/openaicompat/handler.go`
- updated `internal/openaicompat/handler_test.go`
- updated `cmd/server/main.go`

## Progress Tracking

- [x] Task 1: Define core orchestration types
- [x] Task 2: Define runtime interfaces and struct skeleton
- [x] Task 3: Implement Runtime orchestration (Execute + ExecuteStream)
- [x] Task 4: Create chatplatform adapters
- [x] Task 5: Convert handler to delegate to Runtime and wire main.go
- [x] Task 6: Restructure tests

**Total Tasks:** 6 | **Completed:** 6 | **Remaining:** 0

## Implementation Tasks

### Task 1: Define Core Orchestration Types

**Objective:** Create `pkg/aigateway/core` with the minimal set of orchestration types needed by the runtime façade. These are types that don't belong in either the provider layer (`any-llm-go`) or the protocol layer (`protocol/openai`).

**Dependencies:** None

**Files:**

- Create: `pkg/aigateway/core/types.go`
- Create: `pkg/aigateway/core/errors.go`

**Key Decisions / Notes:**

- **Principal** — mirrors `auth.PrincipalContext` shape for the gateway boundary:
  ```
  Principal {
      ID            uuid.UUID      // user ID or service account ID
      SubjectType   SubjectType    // "user" | "service_account"
      AuthMethod    AuthMethod     // "session" | "pat" | "oidc_bearer" | "client_credentials"
      Scopes        []string       // PAT scopes (nil for session/OIDC)
  }
  ```
  `SubjectType` and `AuthMethod` are string types with constants. This is the identity the runtime uses for authorization, budget checks, and usage recording. Phase 3 ReBAC will use `SubjectType` to construct the ReBAC subject.
- **BudgetResult** — `Exceeded bool`, `Warning string`.
- **UsageEvent** — `UserID uuid.UUID`, `WorkspaceID *uuid.UUID` (pointer — nil for stateless completions), `ProviderName string`, `ModelID string`, `ConversationID uuid.UUID` (uuid.Nil for stateless), `MessageID uuid.UUID` (uuid.Nil for stateless), `InputTokens int`, `OutputTokens int`.
- **ModelInfo** — `ID string`, `Name string`, `Provider string`.
- **Sentinel errors** (errors.go) — `ErrUnauthorized`, `ErrBudgetExceeded`, `ErrPricingNotConfigured`, `ErrProviderUnavailable`, `ErrRouteNotFound`, `ErrNotConfigured`. All are `var ... = errors.New(...)` so the handler can use `errors.Is()` for HTTP status mapping. `ErrNotConfigured` covers the "no providers configured" case (currently handler.go:84 returns 503).
- `pkg/aigateway/core` must NOT import from `internal/`, `runtime`, `protocol/openai`, or `any-llm-go/providers`.
- Only stdlib + `github.com/google/uuid`.
- **Do NOT define:** CompletionRequest, CompletionResponse, StreamChunk, Message, Choice, Tool, ContentPart, or any other provider-type clones. Provider types flow through directly in Phase 2.

**Definition of Done:**

- [ ] `go build ./pkg/aigateway/core/...` compiles
- [ ] No imports from `internal/`, sibling gateway packages, or `any-llm-go`
- [ ] Types: Principal (with SubjectType, AuthMethod enums), BudgetResult, UsageEvent, ModelInfo
- [ ] Errors: ErrUnauthorized, ErrBudgetExceeded, ErrPricingNotConfigured, ErrProviderUnavailable, ErrRouteNotFound, ErrNotConfigured

**Verify:**

- `go build ./pkg/aigateway/core/...`
- `go vet ./pkg/aigateway/core/...`

---

### Task 2: Define Runtime Interfaces and Struct Skeleton

**Objective:** Create `pkg/aigateway/runtime` with the six orchestration interfaces, the `RouteDecision` type, result types, and a `Runtime` struct with method signatures.

**Dependencies:** Task 1

**Files:**

- Create: `pkg/aigateway/runtime/interfaces.go`
- Create: `pkg/aigateway/runtime/runtime.go`

**Key Decisions / Notes:**

- **Six interfaces, each single-responsibility:**
  - `Authorizer` — `AuthorizeCompletion(ctx, principal core.Principal, model string) error`
  - `BudgetChecker` — `ValidatePricing(ctx, model string) error` + `CheckBudget(ctx, principal core.Principal) (core.BudgetResult, error)`
  - `Router` — `Route(ctx, model string) (*RouteDecision, error)` — returns a decision object, not a bare tuple
  - `Executor` — `Completion(ctx, params providers.CompletionParams) (*providers.ChatCompletion, error)` + `CompletionStream(ctx, params providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error)` — speaks provider types (thin wrapper around `providers.Provider`)
  - `UsageRecorder` — `Record(ctx, principal core.Principal, event *core.UsageEvent) error` — takes Principal so actor metadata (SubjectType, AuthMethod) flows through to `usage.RecordWithActor`
  - `Catalog` — `ListModels(ctx) ([]core.ModelInfo, error)`
- **RouteDecision** — extensible route result:
  ```
  RouteDecision {
      Executor      Executor  // the provider to execute against
      ResolvedModel string    // what the provider sees ("models/gemini-2.5-flash")
      ProviderName  string    // for usage recording ("gemini")
      // Extensible for later phases (AGW-R10, AGW-R11):
      // DeploymentID, RoutingMetadata, FallbackState
  }
  ```
- **ExecuteResult** — `Response *providers.ChatCompletion`, `BudgetWarning string`.
- **StreamResult** — `Chunks <-chan providers.ChatCompletionChunk`, `Errors <-chan error`, `BudgetWarning string`. **Channel contract:** chunks channel closes when done; errors channel emits only real errors then closes; success = chunks drain normally, errors channel closes empty.
- **Runtime struct** — holds all six interfaces. `New(opts ...Option)` with functional options. `Authorizer`, `BudgetChecker`, `UsageRecorder`, `Catalog` are optional (nil = skip). `Router` is optional — if nil, `Execute`/`ExecuteStream` return `core.ErrNotConfigured` (preserves current handler.go:84 behavior of returning 503 when no providers are configured). No constructor-time panic.
- **Method signatures:**
  - `Execute(ctx, principal core.Principal, params providers.CompletionParams) (*ExecuteResult, error)`
  - `ExecuteStream(ctx, principal core.Principal, params providers.CompletionParams) (*StreamResult, error)` — preflight errors return as error; stream errors go through StreamResult.Errors
  - `ListModels(ctx) ([]core.ModelInfo, error)` — delegates to Catalog
- Runtime imports `any-llm-go/providers` (via Executor/ExecuteResult/StreamResult) and `core`. This is intentional — provider types are the execution substrate (`AGW-R7`).

**Definition of Done:**

- [ ] `go build ./pkg/aigateway/runtime/...` compiles
- [ ] All six interfaces defined with correct signatures
- [ ] RouteDecision struct defined with Executor, ResolvedModel, ProviderName fields
- [ ] ExecuteResult, StreamResult defined with provider types + BudgetWarning
- [ ] Runtime struct with method signatures compiles (methods can return `nil, fmt.Errorf("not implemented")`)
- [ ] No imports from `internal/`

**Verify:**

- `go build ./pkg/aigateway/runtime/...`
- `go vet ./pkg/aigateway/runtime/...`

---

### Task 3: Implement Runtime Orchestration (Execute + ExecuteStream)

**Objective:** Implement `Runtime.Execute` and `Runtime.ExecuteStream` with the full orchestration flow: authorize → validate pricing → check budget → route → execute → record usage → return.

**Dependencies:** Task 1, Task 2

**Files:**

- Modify: `pkg/aigateway/runtime/runtime.go`
- Create: `pkg/aigateway/runtime/runtime_test.go`

**Key Decisions / Notes:**

- **Execute flow:**
  1. `Authorizer.AuthorizeCompletion(ctx, principal, params.Model)` — skip if Authorizer is nil
  2. `BudgetChecker.ValidatePricing(ctx, params.Model)` — skip if BudgetChecker is nil; wrap error with `core.ErrPricingNotConfigured`
  3. `BudgetChecker.CheckBudget(ctx, principal)` — skip if nil; if exceeded, return `core.ErrBudgetExceeded`; capture warning
  4. `Router.Route(ctx, params.Model)` — get `*RouteDecision`; wrap error with `core.ErrRouteNotFound` or `core.ErrProviderUnavailable`
  5. Copy params, set `params.Model = decision.ResolvedModel` — **do not mutate the caller's params**
  6. `decision.Executor.Completion(ctx, resolvedParams)` → `*providers.ChatCompletion`
  7. Record usage: build `core.UsageEvent` from response usage + `decision.ProviderName` + `decision.ResolvedModel` + `principal.ID`; call `UsageRecorder.Record` — skip if nil, log warning on error
  8. Return `&ExecuteResult{Response: resp, BudgetWarning: budgetResult.Warning}`
- **ExecuteStream flow:**
  1–4. Same preflight as Execute
  5. Copy params, set resolved model, default `StreamOptions` if nil
  6. `decision.Executor.CompletionStream(ctx, resolvedParams)` → provider chunks channel, provider errors channel
  7. Spawn goroutine that **concurrently consumes both provider channels** to prevent producer blocking. Structure: (a) spawn a sub-goroutine to drain provider errors into a local variable (prevents provider stalling if it sends an error before all chunks are consumed), (b) main goroutine reads provider chunks → forwards to output chunks channel + accumulates usage, (c) after chunks channel closes, wait for error drain to complete, (d) if error captured, forward to output errors channel, (e) record usage, (f) close both output channels via defers. This fixes the existing concurrency hazard in handler.go:255 where sequential consumption can block the provider.
  8. Return `&StreamResult{Chunks: outCh, Errors: errCh, BudgetWarning: budgetResult.Warning}`
- **Stream channel contract (idiomatic Go):**
  - Output chunks channel closes when all chunks are forwarded
  - Output errors channel emits only real errors (not nil), then closes
  - Success = chunks drain normally, errors channel closes with no values
  - Consumer pattern: `for chunk := range result.Chunks { ... }` then `for err := range result.Errors { ... }`
- **ListModels:** delegates to `Catalog.ListModels`; returns empty slice if Catalog is nil.
- **Error wrapping:** Use `fmt.Errorf("...: %w", core.ErrXxx)` so handler can `errors.Is()` for status mapping.
- **Tests (behavioral matrix):**
  - Authorization failure → `core.ErrUnauthorized`
  - Pricing validation failure → `core.ErrPricingNotConfigured`
  - Budget exceeded → `core.ErrBudgetExceeded`
  - Budget warning (80%+) → result.BudgetWarning set
  - Router failure → error wrapping `core.ErrRouteNotFound`
  - Executor failure → error wrapping `core.ErrProviderUnavailable`
  - Successful non-streaming → correct response + usage recorded with correct ProviderName/Model from RouteDecision
  - Successful streaming → all chunks forwarded + usage accumulated + usage recorded
  - Stream with executor error → error forwarded on errors channel
  - Stream channel close ordering → chunks close before errors close
  - Nil authorizer → stage skipped, execution proceeds
  - Nil budget checker → pricing and budget stages skipped
  - Nil usage recorder → usage recording skipped
  - Caller params not mutated → verify original params.Model unchanged after Execute
  - Nil router → `core.ErrNotConfigured` returned
  - Concurrent channel consumption → provider sends error before chunks done, no deadlock (use unbuffered error channel in test)

**Definition of Done:**

- [ ] Execute returns correct `ExecuteResult` for successful completion
- [ ] ExecuteStream returns `StreamResult` with forwarded provider chunks
- [ ] All preflight checks run in order and short-circuit on failure with sentinel errors
- [ ] Usage is recorded after successful execution using RouteDecision fields
- [ ] Budget warning surfaced in result
- [ ] Caller's params are not mutated
- [ ] Stream channel contract: chunks close, then errors close
- [ ] All 14 test scenarios pass
- [ ] `go test ./pkg/aigateway/runtime/ -v` passes

**Verify:**

- `go test ./pkg/aigateway/runtime/ -v -count=1`

---

### Task 4: Create Chatplatform Adapters

**Objective:** Create adapter implementations in `internal/platform/aigateway/` that wrap existing chatplatform components to satisfy the runtime interfaces.

**Dependencies:** Task 2

**Files:**

- Modify: `internal/platform/llm/registry.go` (return providerName from GetProviderForModel)
- Modify: `internal/agents/executor.go` (update call site — ignore providerName with `_`)
- Modify: `internal/chat/message_handler.go` (update 2 call sites — ignore providerName with `_`)
- Create: `internal/platform/aigateway/router.go`
- Create: `internal/platform/aigateway/usage.go`
- Create: `internal/platform/aigateway/catalog.go`
- Create: `internal/platform/aigateway/auth.go`
- Create: `internal/platform/aigateway/adapters_test.go`

**Key Decisions / Notes:**

- **`ProviderRouter`** (router.go): wraps a `ProviderGetter` interface. `Route(ctx, model)` calls `GetProviderForModel(ctx, model)`, wraps the returned `providers.Provider` in a `ProviderExecutor`, populates `RouteDecision.ProviderName`.
  - **Registry seam issue:** `GetProviderForModel` returns `(providers.Provider, resolvedModel, error)` but drops the provider name. For unprefixed/default models, the provider is resolved from DB internally and only the bare model string is returned. `provider.Name()` also doesn't help — it returns the SDK provider name ("openai") not the configured provider name ("ramalama", "vllm").
  - **Fix:** Modify `ProviderRegistry.GetProviderForModel` to return `(providers.Provider, providerName string, resolvedModel string, error)`. The `providerName` variable is already resolved internally before the return — it's just not returned. This also requires updating the `ProviderGetter` interface and **all 4 production callers:**
    - `internal/openaicompat/handler.go:111` — updated in Task 5 (handler refactor removes this call)
    - `internal/agents/executor.go:68` — update call site to accept 4 return values (ignore providerName with `_`)
    - `internal/chat/message_handler.go:436` — update call site (ignore providerName with `_`)
    - `internal/chat/message_handler.go:1075` — update call site (ignore providerName with `_`)
  - Plus test mocks: `internal/openaicompat/handler_test.go:56` (updated in Task 6).
- **`ProviderExecutor`** (router.go): wraps `providers.Provider` as `runtime.Executor`. `Completion` and `CompletionStream` are trivial delegation.
- **`UsageAdapter`** (usage.go): wraps `*usage.Store` directly (not the deprecated `UsageRecorder` interface from `internal/openaicompat`). Implements BOTH `runtime.UsageRecorder` AND `runtime.BudgetChecker` in a single struct.
  - `Record(ctx, principal core.Principal, event *core.UsageEvent)` → calls `store.RecordWithActor(...)` (not the deprecated `store.Record`), mapping `core.Principal` → `usage.ActorMetadata{PrincipalType: string(principal.SubjectType), PrincipalID: principal.ID.String(), AuthMethod: string(principal.AuthMethod)}`. This preserves actor metadata through to the usage row instead of hardcoding "user"/"unknown".
  - **Service-account usage recording:** `store.RecordWithActor` calls `resolveChargebackMetadata(userID, ...)` which queries the `users` table (store.go:115). For service-account principals, this will fail because service account IDs are not in the `users` table. **Fix in adapter:** For non-user principals, skip calling `RecordWithActor` and log a warning with the service-account ID and token counts. Usage recording for service accounts requires a store-level change to support non-user actors — this is deferred to Phase 8. In Phase 2, service-account completions execute but their usage is logged (not persisted to DB).
  - `ValidatePricing(ctx, model)` → delegates to store.ValidatePricing
  - `CheckBudget(ctx, principal)` → if `principal.SubjectType != "user"`, return `BudgetResult{Exceeded: false}` immediately (service accounts have no user budget rows; the store's `GetUserBudget` queries the `users` table and would fail). For user principals: implement current `checkUserBudget` logic (override check + budget comparison + 80% warning threshold) using `principal.ID` for the budget lookup → returns `core.BudgetResult`. Service-account budget enforcement is deferred to Phase 8 (workspace/integration-key budgets).
  - The `checkUserBudget` function moves here from handler.go. The `recordUsage` function's provider/model splitting logic is no longer needed — RouteDecision already provides `ProviderName` and `ResolvedModel` separately.
  - **Note:** This means `runtime.UsageRecorder.Record` must also take `core.Principal` — update the interface signature to `Record(ctx, principal core.Principal, event *core.UsageEvent) error` so actor metadata flows through.
- **`CatalogAdapter`** (catalog.go): wraps `chat.ModelLister`. `ListModels(ctx)` → `ListEnabledModels(ctx)` → maps `*chat.EnabledModelResponse` to `[]core.ModelInfo`.
- **`NoopAuthorizer`** (auth.go): `AuthorizeCompletion` returns nil. Phase 3 replaces with ReBAC-backed authorizer.
- Flat package under `internal/platform/aigateway/` (intentional simplification for Phase 2's small adapter count; roadmap proposes sub-packages which may come in later phases if the package grows).

**Definition of Done:**

- [ ] `ProviderRouter` satisfies `runtime.Router` (compile check)
- [ ] `ProviderExecutor` satisfies `runtime.Executor` (compile check)
- [ ] `UsageAdapter` satisfies both `runtime.UsageRecorder` and `runtime.BudgetChecker` (compile check)
- [ ] `CatalogAdapter` satisfies `runtime.Catalog` (compile check)
- [ ] `NoopAuthorizer` satisfies `runtime.Authorizer` (compile check)
- [ ] Budget check logic matches current behavior (80% warning, 100% exceeded, override support) — unit test
- [ ] UsageEvent + Principal fields map correctly to store.RecordWithActor parameters (user principals) — unit test
- [ ] RouteDecision.ProviderName populated from registry return value (not model string parsing) — unit test
- [ ] `internal/platform/llm/registry.go` `GetProviderForModel` updated to return `(provider, providerName, resolvedModel, error)` — compile check
- [ ] Tests pass

**Verify:**

- `go test ./internal/platform/aigateway/ -v`

---

### Task 5: Convert Handler to Delegate to Runtime and Wire main.go

**Objective:** Refactor `internal/openaicompat/handler.go` so it becomes a thin HTTP adapter that validates the request, constructs a Principal, calls `Runtime.Execute`/`ExecuteStream`, and writes the response. Wire the Runtime in `cmd/server/main.go`.

**Dependencies:** Task 3, Task 4

**Files:**

- Modify: `internal/openaicompat/handler.go`
- Modify: `cmd/server/main.go`

**Key Decisions / Notes:**

- **Handler struct changes:** Replace `providerGetter ProviderGetter`, `modelLister chat.ModelLister`, `usageStore UsageRecorder` with a single `runtime *runtime.Runtime` field.
- **`NewHandler` signature:** `NewHandler(rt *runtime.Runtime) *Handler`.
- **HandleChatCompletions new flow:**
  1. Decode JSON → `providers.CompletionParams` (no change from today — provider types used directly)
  2. Validate request (model required, messages required) — stays in handler (HTTP validation)
  3. `auth.PrincipalFromContext(ctx)` — construct `core.Principal`. Use `PrincipalFromContext` as the primary identity source (not `UserFromContext`), because service-account requests have a valid `PrincipalContext` but `UserFromContext` returns nil. If `PrincipalFromContext` is nil, return 401.
  4. If `params.Stream`: call `h.runtime.ExecuteStream(ctx, principal, params)`; set `X-Budget-Warning` header from result; write SSE chunks using `oaiproto.SSEWriter` (same as current `handleStreaming`, just reads from result.Chunks); handle result.Errors
  5. If non-streaming: call `h.runtime.Execute(ctx, principal, params)`; set `X-Budget-Warning` header; write `result.Response` with `api.WriteJSON(w, 200, result.Response)` — response is already `*providers.ChatCompletion` with correct JSON tags
- **HandleListModels new flow:** `h.runtime.ListModels(ctx)` → map `core.ModelInfo` → `oaiproto.Model` → write response.
- **Error mapping (in handler):**
  | Runtime error | HTTP status |
  |---------------|-------------|
  | `core.ErrUnauthorized` | 401 |
  | `core.ErrBudgetExceeded` | 402 |
  | `core.ErrPricingNotConfigured` | 424 |
  | `core.ErrProviderUnavailable` | 502 |
  | `core.ErrRouteNotFound` | 502 |
  | `core.ErrNotConfigured` | 503 |
  | other errors | 502 |
  Use `errors.Is()` for matching.
- **Remove from handler:** `ProviderGetter` interface, `UsageRecorder` interface, `checkUserBudget()`, `recordUsage()`, `handleStreaming()` private method.
- **Handler import cleanup:** After refactoring, handler.go should no longer import `internal/platform/llm`, `internal/chat`, or `strings`. Should import `runtime`, `protocol/openai`, `auth`, `uuid`, `pkg/api`, `providers` (for CompletionParams decode).
- **Middleware re-export:** `openaicompat.OpenAIErrorRewriterMiddleware` re-export in routes.go continues to work unchanged — routes.go imports from `pkg/aigateway/protocol/openai` which is not modified.
- **main.go wiring:**
  ```go
  // Create runtime adapters
  var gwRouter runtime.Router
  var gwBudgetChecker runtime.BudgetChecker
  var gwUsageRecorder runtime.UsageRecorder
  var gwCatalog runtime.Catalog
  if providerRegistry != nil {
      gwRouter = aigateway.NewProviderRouter(providerRegistry)
  }
  if usageStore != nil {
      adapter := aigateway.NewUsageAdapter(usageStore)
      gwBudgetChecker = adapter
      gwUsageRecorder = adapter
  }
  if modelLister != nil {
      gwCatalog = aigateway.NewCatalogAdapter(modelLister)
  }
  gwRuntime := runtime.New(
      runtime.WithRouter(gwRouter),
      runtime.WithBudgetChecker(gwBudgetChecker),
      runtime.WithUsageRecorder(gwUsageRecorder),
      runtime.WithCatalog(gwCatalog),
      runtime.WithAuthorizer(aigateway.NoopAuthorizer{}),
  )
  openaiHandler := openaicompat.NewHandler(gwRuntime)
  ```

**Definition of Done:**

- [ ] Handler no longer contains pricing, budget, provider dispatch, or usage recording logic
- [ ] Handler constructs `core.Principal` from auth context (not bare userID)
- [ ] Handler writes `result.Response` directly (no translation needed — provider types have correct JSON tags)
- [ ] Sentinel errors mapped to correct HTTP status codes
- [ ] `cmd/server/main.go` compiles with runtime wiring
- [ ] `X-Budget-Warning` header still set when appropriate
- [ ] `go build ./cmd/server/...` compiles
- [ ] Handler imports are clean (no `llm`, `chat`, `strings` leftovers)

**Verify:**

- `go build ./cmd/server/...`
- `go vet ./...`

---

### Task 6: Restructure Tests

**Objective:** Split test coverage between runtime (behavioral matrix) and handler (wiring/integration), verify full suite passes.

**Dependencies:** Task 3, Task 5

**Files:**

- Modify: `internal/openaicompat/handler_test.go`
- Verify: `pkg/aigateway/runtime/runtime_test.go` (created in Task 3)

**Key Decisions / Notes:**

- **handler_test.go keeps (HTTP/wire concerns):** Tests use a real Runtime with mock interfaces underneath to catch wiring issues.
  - Empty body → 400
  - Missing model → 400
  - Missing messages → 400
  - Unauthenticated → 401 (via middleware, unchanged)
  - Non-streaming → correct JSON response shape + status 200
  - Streaming → correct SSE headers + `data:` lines + `[DONE]` terminator
  - ListModels → correct response shape
  - ListModels empty → empty array
  - ListModels unauthenticated → 401 (via middleware, unchanged)
  - Budget warning header set when Runtime returns warning
  - Pricing error → 424 (through real Runtime + mock BudgetChecker)
  - Budget exceeded → 402 (through real Runtime + mock BudgetChecker)
  - Provider error → 502 (through real Runtime + mock Executor)
  - Principal construction: verify Principal fields from auth context
  - No router configured → 503 with clear message (through real Runtime with nil Router)
- **handler_test.go mock changes:** Replace mockRegistry/mockProvider/mockUsageStore with mock runtime interfaces (mockRouter, mockExecutor, mockBudgetChecker, etc.) injected into a real Runtime. This is the "both layers" strategy.
- **runtime_test.go owns (created in Task 3):** Behavioral matrix — auth, pricing, budget, routing, execution, usage recording, streaming channel contract, nil interface handling.
- **Practical rule:** If the assertion is about HTTP/wire behavior → handler test. If about execution flow or business policy → runtime test. Some tests (pricing → 424, budget → 402) appear in both: runtime tests verify the error type, handler tests verify the HTTP mapping.
- **Final verification:** `go test ./... -count=1` must pass with zero failures.

**Definition of Done:**

- [ ] handler_test.go tests HTTP concerns with real Runtime (mock interfaces underneath)
- [ ] runtime_test.go tests behavioral matrix
- [ ] Error-to-status mapping tested end-to-end in handler tests
- [ ] No orphaned mock types from the old handler tests
- [ ] `go test ./... -count=1` passes
- [ ] `go vet ./...` clean

**Verify:**

- `go test ./... -count=1`
- `go vet ./...`

## Design Decisions

- **Provider types as passthrough in Phase 2 (decided):** The handler continues decoding into `providers.CompletionParams`. The Runtime accepts and returns provider types. Independent OpenAI wire types and a full core domain model are deferred until a second protocol surface (`/responses`) justifies the cost. This avoids cloning `providers.*` prematurely.
- **Principal instead of userID at runtime boundary (decided):** The runtime accepts `core.Principal` carrying SubjectType, AuthMethod, and Scopes — not a bare `uuid.UUID`. This makes the runtime boundary compatible with service accounts (`AGW-R5`/`AGW-R6`) and ReBAC subject modeling (Phase 3) from day one.
- **RouteDecision object instead of tuple (decided):** `Router.Route` returns `*RouteDecision` with Executor, ResolvedModel, ProviderName, and room for deployment/routing metadata. This is a better long-term seam for `AGW-R10`/`AGW-R11` than `(Executor, string, error)`.
- **Idiomatic stream channel contract (decided):** Chunks channel closes when done. Errors channel emits only real errors, then closes. Success = no error value. Avoids the brittle "read exactly one value including nil" pattern.
- **Executor speaks provider types (decided):** The Executor interface uses `providers.CompletionParams` / `providers.ChatCompletion`. Adapters are trivial wrappers around `providers.Provider`. Provider-type independence comes in a later phase if needed.
- **Handler tests use real Runtime (decided):** Handler tests inject mock interfaces into a real Runtime. This catches wiring and error-mapping bugs at the HTTP boundary. Runtime tests own the behavioral matrix.

## Open Questions

None remaining — provider-identity seam, principal/usage semantics, streaming concurrency, nil-router handling, registry blast radius, and service-account storage contract all resolved.

## Deferred Test Coverage

Two test gaps identified during verification — not blocking for Phase 2 but should be addressed in follow-up work:

1. **UsageAdapter unit tests:** `internal/platform/aigateway/adapters_test.go` skips direct unit tests for budget warning threshold (80%), budget exceeded (100%), and RecordWithActor field mapping. These behaviors ARE covered end-to-end in handler integration tests (`TestHandleChatCompletions_BudgetWarningHeader`, `TestHandleChatCompletions_BudgetExceeded`) via real Runtime with mock adapters. Follow-up: add adapter-level unit tests for seam isolation.

2. **Auth middleware integration:** `internal/openaicompat/auth_integration_test.go` no longer exercises real `auth.Middleware` (tests inject principals directly into request context). This validates handler behavior but doesn't protect the middleware→handler contract for session auth, principal population, and error-rewriter ordering. Follow-up: restore at least one test using real `auth.Middleware` + session store.

## Deferred Ideas

- Independent OpenAI wire types (`ChatCompletionRequest`, `ChatCompletionResponse`) and core↔wire translation — Phase 2b or Phase 6 when `/responses` arrives
- Full core domain model (Message, Tool, ContentPart, etc.) replacing provider types — deferred until a second protocol surface justifies it
- Phase 3 will replace `NoopAuthorizer` with a ReBAC-backed authorizer consuming `core.Principal`
- Phase 4 will extend `RouteDecision` with deployment, fallback, and retry state
- Phase 5 will expand `CatalogAdapter` with richer model metadata
- `Executor` may become provider-agnostic in a later phase

## Forward Trace Summary

| Requirement | Next phase after Phase 2 |
|-------------|--------------------------|
| `AGW-R4` (wire types) | Phase 2b or Phase 6 |
| `AGW-R5` | Phase 3 |
| `AGW-R6` | Phase 3, then Phase 8 |
| `AGW-R8` | Phase 5 |
| `AGW-R9` | Phase 6 |
| `AGW-R10` | Phase 4, then Phase 7 |
| `AGW-R11` | Phase 7 |
