# Phase 1: Extract Protocol Primitives — Implementation Plan

Created: 2026-04-25
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 1
Worktree: Yes
Type: Feature

## Summary

**Goal:** Extract OpenAI-compatible protocol primitives from `internal/openaicompat` into `pkg/aigateway/protocol/openai`, establishing the first reusable gateway library package while preserving current behavior.

**Architecture:** Create `pkg/aigateway/protocol/openai` as a self-contained package that owns protocol-rendering concerns first:

- OpenAI error formatting
- JSON response rendering
- SSE streaming helpers
- model-list envelope types
- error-rewriter middleware behavior

The existing `internal/openaicompat` handler becomes a thin adapter that delegates protocol concerns to the new package while continuing to use `any-llm-go` provider request and response types directly in Phase 1.

**Tech Stack:** Go, `net/http`, SSE (`text/event-stream`), JSON encoding, `any-llm-go`

## Requirements Carried Forward

This plan inherits the gateway requirements ledger from:

- [`docs/plans/2026-04-25-aigateway-library-and-rebac-roadmap.md`](./2026-04-25-aigateway-library-and-rebac-roadmap.md)

### Implemented in this phase

| ID | Requirement | Phase 1 handling |
|----|-------------|------------------|
| `AGW-R1` | Preserve current `POST /openai/v1/chat/completions` behavior during extraction | Implemented |
| `AGW-R2` | Preserve current `GET /openai/v1/models` behavior during extraction | Implemented |
| `AGW-R3` | Extract reusable OpenAI protocol primitives into a gateway library package | Implemented |
| `AGW-R7` | Keep `any-llm-go` as the execution substrate | Implemented |
| `AGW-R12` | Keep package boundaries and file organization optimized for AI-assisted development | Partial |
| `AGW-R13` | Ensure phased plans do not silently drop details as work is deferred | Implemented |

### Explicitly deferred from this phase

| ID | Requirement | Why deferred | Destination |
|----|-------------|--------------|-------------|
| `AGW-R4` | Introduce runtime façade | Requires a new execution boundary above protocol helpers | Phase 2 |
| `AGW-R5` | Make ReBAC the gateway authorization spine | Depends on runtime and policy insertion points | Phase 3 |
| `AGW-R6` | Support discrete permissions on models, providers, deployments, tools, budgets, and gateway surfaces | Depends on Phase 3 policy / ReBAC work | Phase 3 |
| `AGW-R8` | Build a richer model catalog with aliases, offerings, and capability metadata | Not required to extract protocol helpers safely | Phase 5 |
| `AGW-R9` | Add `/openai/v1/responses` on top of the shared gateway kernel | Must wait for shared runtime | Phase 6 |
| `AGW-R10` | Add health-aware, fallback-aware, deployment-aware routing | Requires router and runtime introduction | Phase 4, then Phase 7 |
| `AGW-R11` | Add operational routing metadata such as retries, fallbacks, and routed-provider headers | Depends on routing/runtime/telemetry layers | Phase 7 |

## Scope

### In Scope

- Extract error types and error rendering from `internal/openaicompat/errors.go`
- Extract SSE streaming helpers from `internal/openaicompat/handler.go`
- Extract JSON response rendering helpers needed for OpenAI protocol responses
- Extract the error-rewriter middleware from `internal/openaicompat/routes.go`
- Extract model-list protocol envelope and model wire type
- Add contract tests with golden fixtures for extracted protocol behavior
- Preserve existing test coverage: existing tests in `internal/openaicompat` must still pass
- Update `internal/openaicompat` to import and delegate to `pkg/aigateway/protocol/openai`

### Out of Scope

- `AGW-R4` Runtime façade (Phase 2)
- `AGW-R5`, `AGW-R6` ReBAC integration and gateway policy pipeline (Phase 3)
- `AGW-R10` Routing logic (Phase 4)
- `AGW-R8` Model catalog expansion beyond current `/models` output (Phase 5)
- `AGW-R9` New endpoints like `/responses` (Phase 6)
- `AGW-R10`, `AGW-R11` Operational headers, health tracking, and fallback behavior (Phase 7)
- `AGW-R6` Budget/governance expansion beyond current behavior (Phase 8)
- Changes to `any-llm-go` itself
- Changes to `cmd/server/main.go` wiring
- Introduction of a second canonical OpenAI request/response model with translation to/from `any-llm-go`

## Approach

**Chosen:** Bottom-up extraction with adapter shim

**Why:** Extracting protocol primitives first creates a clean foundation with minimal behavioral risk. The handler keeps working identically from the caller's perspective because Phase 1 is limited to moving rendering and middleware concerns out of `internal/openaicompat`.

We intentionally do **not** introduce a second canonical request/response model in this phase. The handler continues to:

- decode requests into `providers.CompletionParams`
- call providers directly
- use current provider response types

This keeps Phase 1 aligned with `AGW-R1`, `AGW-R2`, and `AGW-R7`, and avoids a premature translation layer before `AGW-R4` runtime boundaries exist.

**Alternatives considered:**

- *Top-down (runtime first)*: would require the protocol package to exist anyway
- *Big-bang extract*: moving handler + protocol + custom wire types at once increases regression risk
- *Protocol + translation in one phase*: creates a second canonical schema too early and makes behavior-preservation claims weaker

## Context for Implementer

- Current request decode path: [`internal/openaicompat/handler.go`](./internal/openaicompat/handler.go) decodes directly into `providers.CompletionParams`
- Current non-streaming response path: provider response is written directly with `api.WriteJSON`
- Current streaming response path: chunk JSON is marshaled directly and emitted as `data: {json}\n\n`, terminated by `data: [DONE]\n\n`
- Current error rewriter: [`internal/openaicompat/routes.go`](./internal/openaicompat/routes.go) rewrites `pkg/api.ErrorResponse` to OpenAI error format

### Key gotchas

- The middleware wrapper in `routes.go` currently does not implement `http.Flusher`. In the real server path (`cmd/server/main.go:384-389`), the handler's `w.(http.Flusher)` cast at `handler.go:248` runs against the middleware-wrapped writer, not the underlying writer. This is a latent production bug masked by `httptest.NewRecorder` implementing Flusher in tests. **Design decision:** the extracted error-rewriter wrapper must implement `http.Flusher` passthrough and must preserve streaming semantics when used in front of streaming handlers.
- Golden fixtures should validate protocol-owned output, not force a new custom response schema to serialize byte-for-byte like an incidental SDK struct
- Independent OpenAI request/response domain types are deferred to `AGW-R4` / Phase 2

## Assumptions

- `providers.CompletionParams`, `providers.ChatCompletion`, and `providers.ChatCompletionChunk` remain the handler boundary for Phase 1
- `pkg/api.ErrorResponse` shape remains stable during this extraction
- `internal/openaicompat` is still only consumed through its handler and middleware surface

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| SSE streaming behavior changes (headers, flushing, terminator) | Medium | High | Contract tests compare extracted stream output to current fixtures |
| Error rewriter behavior changes | Low | Medium | Middleware tests replay current rewrite scenarios |
| `http.Flusher` is lost through middleware wrapping (latent production bug) | Confirmed | High | Extracted middleware implements `Flusher` passthrough; two explicit tests required (see Task 5) |
| Model-list response changes shape | Low | Medium | Golden fixtures for `/models` output |
| Deferred requirements silently disappear between phases | Medium | High | Requirement IDs and destination-phase mapping are mandatory in this document |

## Goal Verification

### Truths

1. `pkg/aigateway/protocol/openai` exists and compiles with zero imports from `internal/`
2. All existing tests in `internal/openaicompat/` pass without modification
3. Golden fixture tests verify JSON output of extracted error responses
4. Golden fixture tests verify SSE stream output including `[DONE]`
5. The error rewriter middleware in the new package rewrites `pkg/api.ErrorResponse` identically to the current implementation
6. `internal/openaicompat/handler.go` imports and delegates to `pkg/aigateway/protocol/openai` for extracted protocol concerns
7. All deferred `AGW-R*` requirements are explicitly mapped forward

### Artifacts

- `pkg/aigateway/protocol/openai/types.go`
- `pkg/aigateway/protocol/openai/errors.go`
- `pkg/aigateway/protocol/openai/sse.go`
- `pkg/aigateway/protocol/openai/json.go`
- `pkg/aigateway/protocol/openai/middleware.go`
- `pkg/aigateway/protocol/openai/*_test.go`
- `pkg/aigateway/protocol/openai/testdata/*`
- updated `internal/openaicompat/handler.go`
- updated `internal/openaicompat/routes.go`

## Progress Tracking

- [x] Task 1: Capture golden fixtures from current implementation
- [x] Task 2: Define Phase 1 protocol types and JSON rendering
- [x] Task 3: Extract error rendering
- [x] Task 4: Extract SSE streaming helpers
- [x] Task 5: Extract error rewriter middleware
- [x] Task 6: Wire handler to use new protocol package
- [x] Task 7: Validate new protocol package against golden fixtures

**Total Tasks:** 7 | **Completed:** 7 | **Remaining:** 0

## Implementation Tasks

### Task 1: Capture Golden Fixtures from Current Implementation

**Objective:** Record the exact protocol output of the current `internal/openaicompat` implementation before extraction.

**Files:**

- Create: `pkg/aigateway/protocol/openai/testdata/`
- Create: error fixtures for 400, 401, 402, 424, 500, 502, 503
- Create: ~~`completion_response.json`~~ (removed — unused in Phase 1, custom response types deferred to Phase 2)
- Create: `streaming_output.txt`
- Create: `models_list.json`
- Create: `error_rewriter_401.json`
- Create: `internal/openaicompat/capture_golden_test.go` (temporary)

**Definition of Done:**

- [x] Fixtures exist and are committed
- [x] Fixtures are captured from current code before rewiring

### Task 2: Define Phase 1 Protocol Types and JSON Rendering

**Objective:** Create only the protocol-owned types and JSON helpers actually needed in this phase.

**Files:**

- Create: `pkg/aigateway/protocol/openai/types.go`
- Create: `pkg/aigateway/protocol/openai/json.go`
- Test: `pkg/aigateway/protocol/openai/types_test.go`

**Key decisions:**

- Define `Model`
- Define `ModelListResponse`
- Define `OpenAIError` / `OpenAIErrorDetail` if not placed elsewhere
- Define only minimal helper types needed by the SSE writer in this phase
- Do **not** add `ChatCompletionRequest`, `ChatCompletionResponse`, or provider translation helpers in Phase 1

**Definition of Done:**

- [x] Phase 1 types match current protocol output where applicable
- [x] `WriteJSON` sets content type and writes correctly
- [x] Package compiles with `go build ./pkg/aigateway/...`

### Task 3: Extract Error Rendering

**Objective:** Move OpenAI error rendering out of `internal/openaicompat/errors.go`.

**Files:**

- Create: `pkg/aigateway/protocol/openai/errors.go`
- Test: `pkg/aigateway/protocol/openai/errors_test.go`

**Definition of Done:**

- [x] `WriteError` matches current output
- [x] Status-to-error-type mapping matches current behavior

### Task 4: Extract SSE Streaming Helpers

**Objective:** Extract reusable SSE writing helpers from the current streaming path.

**Files:**

- Create: `pkg/aigateway/protocol/openai/sse.go`
- Test: `pkg/aigateway/protocol/openai/sse_test.go`

**Definition of Done:**

- [x] SSE headers are set correctly
- [x] Chunk output format matches current stream output
- [x] `[DONE]` terminator matches current behavior
- [x] Error-in-stream formatting matches current behavior

### Task 5: Extract Error Rewriter Middleware

**Objective:** Move the OpenAI error-rewriter middleware into the new protocol package.

**Files:**

- Create: `pkg/aigateway/protocol/openai/middleware.go`
- Test: `pkg/aigateway/protocol/openai/middleware_test.go`

**Definition of Done:**

- [x] Internal `api.ErrorResponse` payloads are rewritten correctly
- [x] Success responses pass through unchanged
- [x] Wrapper implements `http.Flusher` passthrough when the inner writer supports it
- [x] Unit test: wrapped writer satisfies `http.Flusher` interface assertion
- [x] Integration-style test: streaming through the middleware emits chunks and `[DONE]` correctly

### Task 6: Wire Handler to Use New Protocol Package

**Objective:** Update `internal/openaicompat` to delegate extracted concerns to the protocol package without introducing a second canonical schema.

**Files:**

- Modify: `internal/openaicompat/handler.go`
- Modify: `internal/openaicompat/routes.go`
- Modify or remove: `internal/openaicompat/errors.go`

**Definition of Done:**

- [x] Existing `internal/openaicompat` tests pass unchanged
- [x] Handler uses protocol package for extracted concerns
- [x] `cmd/server/main.go` compiles without changes

### Task 7: Validate New Protocol Package Against Golden Fixtures

**Objective:** Verify the extracted protocol package reproduces the captured protocol behavior for the concerns it owns.

**Files:**

- Create: `pkg/aigateway/protocol/openai/golden_test.go`
- Remove: temporary capture test from Task 1

**Definition of Done:**

- [x] Golden tests pass for errors, streaming output, models list, and middleware rewrite behavior
- [x] `go test ./... -count=1` passes

## Design Decisions

- **Middleware Flusher passthrough (decided):** The extracted error-rewriter wrapper must implement `http.Flusher` passthrough. The current wrapper does not, which is a latent production bug — the handler's `w.(http.Flusher)` cast fails through the middleware in the real server path. "Avoid wrapping streaming routes" was rejected as the weaker design because it creates implicit coupling between routing and protocol behavior that will regress later.
- **Independent OpenAI wire types (deferred to Phase 2):** Custom request/response domain types and provider translation belong at the runtime boundary (`AGW-R4`), not in the protocol-rendering layer.

## Deferred Ideas

- Independent OpenAI request/response domain types and provider translation are explicitly deferred to `AGW-R4` / Phase 2
- `pkg/aigateway/protocol/openai` could eventually generate types from OpenAI's OpenAPI spec
- Phase 1 golden fixtures may later move under `pkg/aigateway/testing/`

## Forward Trace Summary

| Requirement | Next phase after Phase 1 |
|-------------|--------------------------|
| `AGW-R4` | Phase 2 |
| `AGW-R5` | Phase 3 |
| `AGW-R6` | Phase 3, then Phase 8 |
| `AGW-R8` | Phase 5 |
| `AGW-R9` | Phase 6 |
| `AGW-R10` | Phase 4, then Phase 7 |
| `AGW-R11` | Phase 7 |

