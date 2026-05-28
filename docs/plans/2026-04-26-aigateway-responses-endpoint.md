# OpenAI Responses API Endpoint Implementation Plan

Created: 2026-04-26
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 2
Worktree: No
Type: Feature

## Summary

**Goal:** Implement `POST /openai/v1/responses` on the shared gateway kernel (runtime, policy, router), sharing 100% of policy/routing/execution with chat/completions. This is Phase 6 of the AI Gateway roadmap — the first endpoint that validates the kernel architecture by proving a different protocol surface rides the same runtime without modification.

**Architecture:** Thin protocol adapter. A new handler translates Responses API request/response shapes ↔ `providers.CompletionParams` / `providers.ChatCompletion`, then calls the existing `Runtime.Execute` / `Runtime.ExecuteStream`. Zero runtime orchestration changes (Execute/ExecuteStream unchanged; catalog read method GetModel extended separately in Phase 5). Conversation chaining via `previous_response_id` is handled in the handler layer with a `ResponseStore` (in-memory map + append-only JSONL file for persistence across restarts). Responses-native SSE streaming uses typed `event:` frames (not bare `data:` frames / `[DONE]`).

**Tech Stack:** Go, existing `any-llm-go` provider primitives, existing runtime/policy/router, JSONL file I/O

**Requirement coverage:**

- `AGW-R9` — Fully delivered: `/openai/v1/responses` on the shared gateway kernel.
- `AGW-R13` — Satisfied by forward trace below.

## Scope

### In Scope

- Responses API request types with correct external field names (`max_output_tokens`, `input`, `instructions`, `tools`, `previous_response_id`, `stream`, `temperature`, `top_p`)
- Responses API response types (`Response`, `OutputItem` for message + function\_call, `ContentPart`, `ResponseUsage`)
- Bidirectional translation: `ResponseRequest` → `CompletionParams` (with `max_output_tokens` → `MaxTokens`) and `ChatCompletion` → `Response`
- Tool call mapping: `providers.ToolCall` → `OutputItem{type: "function_call"}` and `function_call_output` input items → `Message{role: "tool"}`, with streaming assembly by ID
- Conversation chaining: `previous_response_id` → rebuild full message history from stored chain, scoped to principal and workspace for isolation
- ResponseStore: in-memory map + JSONL backing file, loaded on startup, with PrincipalID/WorkspaceID ownership enforcement
- Responses-native SSE: typed `event:` frames (`response.created`, `response.output_text.delta`, `response.output_text.done`, `response.completed`, etc.) — NOT `data: [DONE]` terminator
- Route registration with `chat:write` scope enforcement
- OpenAPI spec update
- Handler reuses existing `writeRuntimeError` for error mapping

### Out of Scope

- Built-in tools (`web_search`, `file_search`, `code_interpreter`) — OpenAI-specific, not multi-provider
- Background/async execution (`background` parameter, status polling)
- Truncation strategy (`truncation` parameter) — AGW-R9 does not require it
- `store` parameter (OpenAI-managed storage)
- Response `metadata` field
- Input item types beyond `message` and `function_call_output` (no `item_reference`, no file content)
- Image/PDF content parts in input — text-only for Phase 6
- Separate input-item retrieval APIs (`GET /responses/{id}/input_items`)

### Deferred Ideas

- DB-backed ResponseStore (Phase 8 budget expansion could co-locate) — `AGW-R6`
- Truncation/context window management — future protocol surface expansion
- Response retrieval API (`GET /responses/{id}`) — future

## Approach

**Chosen:** Thin protocol adapter

**Why:** Proves the kernel architecture by sharing 100% of runtime without modification. The only new code is types, translation, state management, and handler wiring — all at the protocol/handler layer.

**Alternatives considered:**

- **New runtime methods** (`ExecuteResponse` / `ExecuteResponseStream`): Rejected — breaks the "shared 100%" principle. The runtime gains protocol-specific knowledge, creating coupling that defeats the kernel architecture.
- **Separate handler package** (`internal/responsescompat/`): Rejected — duplicates auth extraction, principal construction, error mapping. The existing handler already encapsulates this pattern.

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:** `internal/openaicompat/handler.go:36-111` — `HandleChatCompletions` is the reference pattern for decode → principal → runtime → respond. The responses handler follows this same structure but with different types.
- **Conventions:** OpenAI protocol types in `pkg/aigateway/protocol/openai/`. Handler in `internal/openaicompat/`. Core types in `pkg/aigateway/core/`. Error mapping via `writeRuntimeError` at `handler.go:156-175`.
- **Key files:**
  - `pkg/aigateway/runtime/runtime.go` — Execute/ExecuteStream orchestration (DO NOT MODIFY)
  - `pkg/aigateway/runtime/interfaces.go` — Runtime interfaces (DO NOT MODIFY)
  - `pkg/aigateway/protocol/openai/sse.go` — SSEWriter for streaming
  - `pkg/aigateway/protocol/openai/types.go` — Existing OpenAI protocol types
  - `pkg/aigateway/protocol/openai/errors.go` — WriteError, StatusToErrorType
  - `internal/openaicompat/handler.go` — Existing handler (add ResponseStore field)
  - `internal/openaicompat/routes.go` — Route registration
  - `cmd/server/main.go:392-452` — Gateway wiring section
  - `internal/platform/openapi/spec.go:61-62` — OpenAPI spec paths
- **any-llm-go types (read-only reference, NOT in this repo):**
  - `providers.CompletionParams{Model, Messages, MaxTokens, Stream, StreamOptions, Tools, ToolChoice, Temperature, TopP, ...}`
  - `providers.ChatCompletion{ID, Object, Created, Model, Choices[]{Message{Role, Content, ToolCalls}, FinishReason}, Usage}`
  - `providers.ChatCompletionChunk{ID, Object, Created, Model, Choices[]{Delta{Role, Content, ToolCalls}, FinishReason}, Usage}`
  - `providers.Message{Role, Content(any), ToolCalls, ToolCallID}`
  - `providers.ToolCall{ID, Type, Function{Name, Arguments}}`
  - `providers.Usage{PromptTokens, CompletionTokens, TotalTokens}`
- **Gotchas:**
  - `providers.Message.Content` is `any` (can be string or `[]ContentPart`) — translation must handle both directions
  - `providers.ToolCall.Extra` is `json:"-"` — not serialized. Lost during JSONL persistence. Affects Gemini multi-turn tool chains; OpenAI/Anthropic tool chains work without it (use `ToolCallID` + `Function` only)
  - The Responses API uses `max_output_tokens` on the wire; `CompletionParams` uses `MaxTokens` — translation must map explicitly
  - Responses streaming uses `event: <type>\ndata: <json>\n\n` format — fundamentally different from completions' bare `data:` frames
  - The completions handler drains chunks then errors sequentially (`handler.go:135-148`); Responses streaming must interleave error events as `response.failed`, not as separate error drain
  - `auth.RequireScope("chat:write")` is the correct scope for the responses endpoint (same as completions)
- **Domain context:** The OpenAI Responses API is a newer API that uses `input`/`output` items instead of `messages`/`choices`. It supports conversation chaining via `previous_response_id` where each response stores its context. Streaming uses typed Server-Sent Events with lifecycle events (created → in\_progress → deltas → completed).

## Assumptions

- Phase 5 (catalog) is VERIFIED and merged — confirmed by `docs/plans/2026-04-26-aigateway-model-catalog.md` Status: VERIFIED. Tasks 1-5 depend on existing catalog being in place (no catalog changes needed).
- The JSONL file path for ResponseStore will be configurable via a constructor parameter, defaulting to `data/responses.jsonl` relative to working directory — Task 3 depends on this.
- `providers.Message.Content` round-trips as string for text-only messages — Task 1 depends on this.
- The responses endpoint shares the same auth middleware and scope model as completions (`chat:write`) — Task 5 depends on this.
- The `any-llm-go` providers package will not change its types during this phase — all tasks depend on stable `CompletionParams`/`ChatCompletion` shapes.

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Streaming event ordering incorrect for multi-output responses (message + tool calls) | Medium | High | Test with mock executor returning both text and tool calls in single response. Emit output items sequentially: all text first, then function\_calls. Document as known simplification vs OpenAI's output-index ordering. |
| JSONL file grows unbounded | Low | Medium | Add TTL-based eviction on startup (configurable, default 24h). Document as operational concern for production. |
| `providers.Message.Content` type assertion fails on non-string content | Low | High | Translation function handles `string`, `[]any`, and `nil` cases explicitly. Unit test all three. |
| Tool call `Extra` field lost during JSONL persistence | Medium | Medium | `ToolCall.Extra` (`json:"-"`, provider-specific round-trip metadata) is NOT preserved across chaining. This affects providers that require `Extra` for multi-turn tool conversations (known: Gemini uses it for internal function call state). OpenAI, Anthropic, and other providers that rely only on `ToolCallID` + `Function` for round-tripping are unaffected. Mitigation: tool support is functional for all providers on single-turn tool calls; multi-turn tool chains work for providers that do not require `Extra`. Streaming tool call assembly implemented via map[string]*ToolCall to merge deltas by ID. Document as a known limitation. Future: if `Extra` preservation becomes critical, add a `ToolCallExtras map[string]map[string]ProviderData` field to `StoredResponse` and re-inject on chain resolution. |
| Response ID cross-tenant access | Medium | High | Response IDs are globally unique but could leak across tenants/workspaces. Implemented ownership enforcement: `StoredResponse` includes `PrincipalID` and `WorkspaceID` fields. `Get` method verifies ownership, returns `ErrResponseUnauthorized` for cross-tenant access attempts. Test: `TestJSONLResponseStore_OwnershipIsolation`. |
| JSONL corruption on crash (partial write) | Low | High | Constructor skips lines that fail `json.Unmarshal` with warning log (skip-and-warn approach, not truncation). Unit test corrupt recovery. |
| Streaming error after done events creates contradictory lifecycle | Medium | High | Check errors channel BEFORE emitting done/completed events. If error present, emit `response.failed` with accumulated output and `status: "incomplete"` — never emit both done and failed. |
| Interrupted streaming response not stored | Medium | Low | If client disconnects mid-stream (context cancelled), handler exits chunk loop early. The partial response is NOT stored — `previous_response_id` for that response returns 404. This is intentional: incomplete responses should not be chained. |

## Goal Verification

### Truths

1. `POST /openai/v1/responses` accepts a valid Responses API request and returns a correctly-shaped response with `object: "response"` and `status: "completed"`.
2. The responses endpoint shares the same preflight policy → budget → route → post-route policy → execute → usage recording flow as completions — zero runtime changes.
3. A request with `previous_response_id` correctly rebuilds the conversation chain and produces context-aware output.
4. A streaming request emits typed SSE events (`response.created`, `response.output_text.delta`, `response.output_text.done`, `response.completed`) — NOT `data: [DONE]`.
5. Tool calls in the provider response produce `function_call` output items, and `function_call_output` input items correctly map to tool result messages.
6. `max_output_tokens` on the wire maps to `CompletionParams.MaxTokens` — not silently ignored.
7. The ResponseStore persists conversation items (user + assistant + tool messages, NO system/instructions), output items, AND ownership metadata (PrincipalID, WorkspaceID) per response, surviving process restart via JSONL. Instructions are transient — not stored, not chained. Ownership verified on retrieval.

### Artifacts

1. `pkg/aigateway/protocol/openai/responses.go` — types, translation, streaming event types
2. `pkg/aigateway/protocol/openai/responses_test.go` — translation unit tests
3. `pkg/aigateway/protocol/openai/store.go` — ResponseStore interface + JSONL implementation
4. `pkg/aigateway/protocol/openai/store_test.go` — store unit tests
5. `internal/openaicompat/responses.go` — handler
6. `internal/openaicompat/responses_test.go` — handler unit tests
7. Modified: `pkg/aigateway/protocol/openai/sse.go` — typed event support
8. Modified: `internal/openaicompat/handler.go`, `routes.go`, `cmd/server/main.go`, `internal/platform/openapi/spec.go`

## Progress Tracking

- [x] Task 1: Response types, field contracts, and bidirectional translation
- [x] Task 2: Responses-native SSE writer
- [x] Task 3: ResponseStore with JSONL persistence
- [x] Task 4: Responses handler (non-streaming + streaming)
- [x] Task 5: Route registration, wiring, and OpenAPI spec

**Total Tasks:** 5 | **Completed:** 5 | **Remaining:** 0

## Implementation Tasks

### Task 1: Response types, field contracts, and bidirectional translation

**Objective:** Define all Responses API wire types with correct external field names. Implement translation functions between Responses types and `providers.CompletionParams` / `providers.ChatCompletion`. Cover tool call mapping explicitly.

**Dependencies:** None

**Files:**

- Create: `pkg/aigateway/protocol/openai/responses.go`
- Test: `pkg/aigateway/protocol/openai/responses_test.go`

**Key Decisions / Notes:**

- **Wire field contract:** The Responses API uses `max_output_tokens` (not `max_tokens`). The `ResponseRequest` struct uses JSON tag `"max_output_tokens"`. Translation: `ResponseRequest.MaxOutputTokens` → `CompletionParams.MaxTokens`.
- **Input item types to support:** `string` (→ single user message), `InputMessage{type:"message", role, content[]}`, `FunctionCallOutput{type:"function_call_output", call_id, output}`. InputMessage content parts: `InputTextContent{type:"input_text", text}`.
- **Output item types:** `OutputMessage{type:"message", role:"assistant", content[]}` with `OutputTextContent{type:"output_text", text}`, and `FunctionCallItem{type:"function_call", id, call_id, name, arguments, status}`.
- **Translation: ResponseRequest → CompletionParams (two-stage):**
  ```
  Stage A — Build conversation items (NO system message):
  1. If input is string → Message{Role: "user", Content: input}
  2. If input is array → map each item:
     - InputMessage → Message{Role: item.Role, Content: extracted text}
     - FunctionCallOutput → Message{Role: "tool", Content: item.Output, ToolCallID: item.CallID}
  (These are "conversation items" — stored for chaining. Instructions are NOT included.)

  Stage B — Build CompletionParams (handler does this, not translation):
  3. If instructions != "" → prepend Message{Role: "system", Content: instructions}
     (System message is transient — not stored, not chained)
  4. MaxOutputTokens → MaxTokens
  5. Tools → Tools (pass through, same shape)
  6. Temperature, TopP, Stream, etc. → direct mapping
  ```
- **Translation: ChatCompletion → Response:**
  ```
  1. ID → "resp_" + generated UUID
  2. Object → "response"
  3. For each choice[0].Message:
     - If Content != "" → OutputMessage with OutputTextContent
     - For each ToolCall → FunctionCallItem{CallID: tc.ID, Name: tc.Function.Name, Arguments: tc.Function.Arguments}
  4. Usage → ResponseUsage{InputTokens: Usage.PromptTokens, OutputTokens: Usage.CompletionTokens, TotalTokens: Usage.TotalTokens}
  5. Status → "completed" (or "failed" on error)
  ```
- **Streaming event types:** Define typed structs for each event kind: `ResponseCreatedEvent`, `OutputItemAddedEvent`, `ContentPartAddedEvent`, `OutputTextDeltaEvent`, `OutputTextDoneEvent`, `ContentPartDoneEvent`, `OutputItemDoneEvent`, `ResponseCompletedEvent`, `ResponseFailedEvent`. Each carries the minimum payload per OpenAI spec.
- **Follow existing type patterns:** See `types.go:1-46` for JSON tag conventions.

**Definition of Done:**

- [ ] All types compile and have correct JSON tags matching the OpenAI Responses API wire format
- [ ] `max_output_tokens` JSON tag verified — not `max_tokens`
- [ ] `ToCompletionParams()` correctly translates string input, message array input, function\_call\_output input, and instructions
- [ ] `FromChatCompletion()` correctly maps text content AND tool calls to output items
- [ ] Round-trip test: input items → CompletionParams → ChatCompletion → Response → verify output items
- [ ] No diagnostics errors

**Verify:**

- `go test ./pkg/aigateway/protocol/openai/... -run TestResponse -v`

---

### Task 2: Responses-native SSE writer

**Objective:** Extend the SSE infrastructure to support typed `event:` frames required by the Responses API streaming format. The completions endpoint continues using bare `data:` frames — this adds an additional method, not a replacement.

**Dependencies:** None (can run parallel with Task 1)

**Files:**

- Modify: `pkg/aigateway/protocol/openai/sse.go`
- Modify: `pkg/aigateway/protocol/openai/sse_test.go`

**Key Decisions / Notes:**

- **New method on SSEWriter:** `WriteTypedEvent(eventType string, data any) error`
  ```
  Format: event: <eventType>\ndata: <json>\n\n
  ```
  This is distinct from `WriteChunk` which writes bare `data: <json>\n\n`.
- **No `WriteDone` for Responses streams:** Responses streams terminate with `response.completed` or `response.failed` typed event — no `data: [DONE]`. The handler controls termination, not the writer.
- **Keep existing methods unchanged:** `WriteChunk`, `WriteDone`, `WriteStreamError` remain for completions compatibility.
- **Follow existing pattern** at `sse.go:33-47` for marshal → write → flush sequence.

**Definition of Done:**

- [ ] `WriteTypedEvent` writes correct `event: <type>\ndata: <json>\n\n` format
- [ ] `WriteTypedEvent` marshals data to JSON and flushes
- [ ] Existing `WriteChunk`, `WriteDone`, `WriteStreamError` unchanged (completions compat)
- [ ] Tests verify typed event wire format
- [ ] No diagnostics errors

**Verify:**

- `go test ./pkg/aigateway/protocol/openai/... -run TestSSE -v`

---

### Task 3: ResponseStore with JSONL persistence

**Objective:** Implement a conversation state store that persists both input messages and output items per response, backed by an in-memory map with append-only JSONL file for durability across restarts.

**Dependencies:** Task 1 (uses `Response` and `OutputItem` types)

**Files:**

- Create: `pkg/aigateway/protocol/openai/store.go`
- Test: `pkg/aigateway/protocol/openai/store_test.go`

**Key Decisions / Notes:**

- **StoredResponse struct — stores conversation messages and output with ownership metadata:**
  ```go
  type StoredResponse struct {
      ID                string               `json:"id"`
      PrincipalID       string               `json:"principal_id"`        // Owner principal ID for isolation
      WorkspaceID       string               `json:"workspace_id"`         // Workspace context (empty for stateless)
      Model             string               `json:"model"`
      CreatedAt         int64                `json:"created_at"`
      ConversationItems []providers.Message  `json:"conversation_items"` // user + assistant + tool messages — NO system/instructions
      Output            []OutputItem         `json:"output"`             // response output items
      Usage             *ResponseUsage       `json:"usage,omitempty"`
  }
  ```
  **⚠️ Instructions are transient:** Per the Responses API contract, `instructions` are NOT carried forward when chaining via `previous_response_id`. Each request may supply its own instructions (or none). `ConversationItems` stores only `user`, `assistant`, and `tool` messages — never `system` messages. Instructions are applied only at the `CompletionParams` stage as a system message for the current request.
  **🔒 Ownership isolation:** `Get(id, principalID, workspaceID)` verifies the response belongs to the requesting principal and workspace. Returns `ErrResponseUnauthorized` for cross-tenant access attempts.
- **Chain resolution (in handler, not store):**
  ```
  1. Get StoredResponse for previous_response_id
  2. history = stored.ConversationItems (no system messages)
  3. Append output-to-messages(stored.Output):
     - OutputMessage → Message{Role: "assistant", Content: text}
     - FunctionCallItem → Message{Role: "assistant", ToolCalls: [{ID: callID, Function: {Name, Arguments}}]}
  4. Append new input items (translated to messages, no system)
  5. If CURRENT request has instructions → prepend Message{Role: "system", Content: instructions}
  6. Result is the full message array for CompletionParams
  ```
  This ensures prior instructions are never replayed — only the current request's instructions (if any) become the system message.
- **ResponseStore interface:**
  ```go
  type ResponseStore interface {
      Get(id string) (*StoredResponse, error)
      Put(resp *StoredResponse) error
  }
  ```
- **JSONL implementation:** `JSONLResponseStore` with `sync.RWMutex`, in-memory `map[string]*StoredResponse`, append-only `*os.File`. Constructor creates parent directory via `os.MkdirAll(filepath.Dir(path), 0o750)`, opens file, replays lines to rebuild map, returns ready store. `Put` appends one JSON line + `\n` and inserts into map. `Get` reads from map.
- **Corruption recovery on startup (skip-and-warn):** Constructor handles three cases: (1) partial/corrupt lines (truncated write from crash) — log warning, skip line; (2) empty lines — skip silently; (3) valid JSON that fails to unmarshal into `StoredResponse` — log warning, skip line. Use `bufio.Scanner` line-by-line with `json.Unmarshal` — any unmarshal error skips the line rather than failing the constructor. No truncation of the JSONL file itself — corrupt lines remain in file but are not loaded into memory.
- **TTL eviction:** On construction, skip JSONL entries older than configurable TTL (default 24h). Document that JSONL file itself is not compacted — operational concern.
- **Error sentinel:** `ErrResponseNotFound` for missing IDs.
- **Thread safety:** `sync.RWMutex` — `Get` takes read lock, `Put` takes write lock.

**Definition of Done:**

- [ ] `Put` stores response and appends to JSONL file
- [ ] `Get` retrieves stored response by ID
- [ ] `Get` returns `ErrResponseNotFound` for missing IDs
- [ ] Constructor replays JSONL file to rebuild map
- [ ] Constructor handles corrupt/partial lines (truncated write) — skips with warning log (no file truncation)
- [ ] Constructor handles empty lines and invalid JSON — skips with warning log
- [ ] TTL eviction skips old entries on load
- [ ] Constructor creates parent directory via `os.MkdirAll` if it doesn't exist
- [ ] Concurrent access safe (mutex verified)
- [ ] JSONL file contains `ConversationItems` (no system messages), `Output`, `PrincipalID`, `WorkspaceID` for ownership
- [ ] `Get` verifies ownership (PrincipalID + WorkspaceID match) — returns `ErrResponseUnauthorized` for mismatch
- [ ] No diagnostics errors

**Verify:**

- `go test ./pkg/aigateway/protocol/openai/... -run TestStore -v`

---

### Task 4: Responses handler (non-streaming + streaming)

**Objective:** Implement the HTTP handler for `POST /openai/v1/responses`. Non-streaming and streaming paths, conversation chain resolution, tool call round-trips. Uses the same `Runtime.Execute` / `Runtime.ExecuteStream` as completions — zero runtime changes.

**Dependencies:** Task 1, Task 2, Task 3

**Files:**

- Create: `internal/openaicompat/responses.go`
- Modify: `internal/openaicompat/handler.go` (extract `extractPrincipal` helper, add `ResponseStore` field + `HandlerOption` type + `WithResponseStore` option)
- Test: `internal/openaicompat/responses_test.go`

**Key Decisions / Notes:**

- **Handler struct change (done in this task, not Task 5):** Add `responseStore oaiproto.ResponseStore` field, `HandlerOption` type, `WithResponseStore` option, and variadic `NewHandler(rt *runtime.Runtime, opts ...HandlerOption)`. Existing tests use `NewHandler()` not struct literals — verified safe. All `handler_test.go` calls remain compatible (variadic = no change needed at call sites without options).
- **Handler method:** `HandleResponses(w http.ResponseWriter, r *http.Request)` on existing `Handler` struct.
- **Non-streaming flow:**
  ```
  1. Decode ResponseRequest from body
  2. Validate:
     - model != "" (required)
     - input is present and non-nil
     - if input is string: must be non-empty
     - if input is array: must be non-empty, each item must have known type ("message" or "function_call_output") — unknown types return 400
  3. Extract principal (same as HandleChatCompletions:56-78)
  4. Parse X-Workspace-ID header (same as HandleChatCompletions:81-89)
  5. Resolve conversation chain:
     a. If previous_response_id != "":
        - h.responseStore.Get(previous_response_id)
        - Build history: stored.ConversationItems + output-to-messages(stored.Output)
     b. Else: history = empty
  6. Translate: input items → messages (user + tool only, NO system message yet)
  7. Concatenate: history + current input messages = conversationItems
  8. If current request has instructions → prepend Message{Role: "system", Content: instructions} to get final messages array
  9. Build CompletionParams{Model, Messages: finalMessages, MaxTokens: req.MaxOutputTokens, Temperature, TopP, Tools, ...}
  10. runtime.Execute(ctx, principal, workspaceID, params)
  11. Set X-Budget-Warning header if result.BudgetWarning != ""
  12. Translate: ChatCompletion → Response (with tool call mapping)
  13. Store: responseStore.Put(StoredResponse{ID, ConversationItems: conversationItems, Output: response.Output, ...})
      (ConversationItems excludes the system/instructions message — instructions are transient)
  14. Return Response as JSON
  ```
- **Streaming flow — Responses-native events:**
  ```
  1. Steps 1-7 same as non-streaming
  2. runtime.ExecuteStream(ctx, principal, workspaceID, params)
  3. Set X-Budget-Warning header if result.BudgetWarning != "" (BEFORE first SSE event)
  4. Create SSEWriter
  5. Emit response.created (Response with status: "in_progress", empty output)
  6. Track state: accumulated text, accumulated tool calls, output item index, accumulated usage
  7. For first chunk with content: emit response.output_item.added (message item), response.content_part.added
  8. For each chunk:
     a. If delta has text content → emit response.output_text.delta
     b. If delta has tool calls → accumulate (tool call arguments may be streamed across chunks)
     c. If chunk has Usage → accumulate (usage may be in last chunk only, or incremental)
  9. After all chunks — CHECK ERRORS BEFORE DONE EVENTS:
     a. Drain errors channel. If error present:
        - Emit response.failed (Response with status: "failed", accumulated output, error details)
        - Do NOT emit done/completed events. Do NOT store response.
        - Return.
     b. If no error (success path):
        - Emit response.output_text.done (full accumulated text)
        - Emit response.content_part.done, response.output_item.done for text message
        - For each assembled tool call (from map[string]*ToolCall merging deltas by ID): emit output_item.added + output_item.done (function_call item)
        - Emit response.completed (full Response with status: "completed", accumulated usage, all output items)
  10. Store response (same as non-streaming step 13 — ConversationItems excluding instructions, only on success path)
  ```
  **⚠️ Critical ordering:** Errors MUST be checked before done/completed events. Emitting both done and failed is a contradictory lifecycle violation. The runtime closes the Chunks channel before sending to Errors (`runtime.go:286-288`), so draining Errors after Chunks is safe.
- **Streaming usage:** Usage comes from `chunk.Usage` fields accumulated during streaming. If the provider didn't send usage data (no `StreamOptions.IncludeUsage`), `ResponseUsage` in the completed event will be nil. This is documented and acceptable.
- **Interrupted streams:** If the client disconnects mid-stream (context cancelled), the handler exits the chunk loop early. The partial response is NOT stored — `previous_response_id` for it returns 404. Intentional: incomplete responses should not be chained.
- **Error handling:** Reuse `writeRuntimeError` (`handler.go:156-175`) for pre-stream errors. In-stream errors emit `response.failed` typed event. `ErrResponseNotFound` from store → 404 with message `"response '<id>' not found"`.
- **ResponseStore nil check:** If `h.responseStore == nil`, `previous_response_id` returns 400 error. Requests without `previous_response_id` work without a store.
- **Principal extraction:** Extract to shared helper `extractPrincipal(r *http.Request) (core.Principal, *uuid.UUID, error)` to DRY with HandleChatCompletions. Put in `handler.go`.
- **Ownership isolation:** Pass `principal.ID.String()` and workspace ID string to `store.Get()` for ownership verification. Set `PrincipalID` and `WorkspaceID` when storing. Returns `ErrResponseUnauthorized` (403) for cross-tenant access.
- **Streaming tool call assembly:** Use `map[string]*providers.ToolCall` to merge deltas by ID across chunks (arguments stream across chunks). Emit complete tool calls after all chunks drained.
- **Multi-part content:** Concatenate all text parts in both directions (input and output), handling `providers.Message.Content` as string, []any, or nil.
- **Test patterns:** Follow `handler_test.go:25-80` mock patterns. Mock ResponseStore. Test: basic request, streaming, chaining, tool calls, error mapping, ownership isolation.

**Definition of Done:**

- [ ] Non-streaming: valid request → correct Response JSON with `object: "response"` and `status: "completed"`
- [ ] Non-streaming: `X-Budget-Warning` header set when `result.BudgetWarning != ""`
- [ ] Streaming: valid request with `stream: true` → typed SSE events in correct order (created → item.added → part.added → text.delta(s) → [check errors] → text.done → part.done → item.done → completed)
- [ ] Streaming: errors checked BEFORE done/completed events — never emit both done and failed
- [ ] Streaming: `X-Budget-Warning` header set BEFORE first SSE event
- [ ] Streaming: usage populated from accumulated chunk.Usage (nil if provider didn't send)
- [ ] No `data: [DONE]` terminator in responses streams
- [ ] `previous_response_id` → correctly chains conversation with prior input + output as context
- [ ] Chaining does NOT carry forward prior instructions — each request's instructions are transient
- [ ] Test: chain two requests with different instructions → second request uses only its own instructions, not first's
- [ ] `previous_response_id` not found → 404 (maps `ErrResponseNotFound`)
- [ ] Tool calls in provider response → `function_call` output items
- [ ] `function_call_output` input items → tool result messages to provider
- [ ] `max_output_tokens` → `CompletionParams.MaxTokens`
- [ ] Input validation: empty model → 400, nil/empty input → 400, unknown input item type → 400
- [ ] Error mapping reuses `writeRuntimeError` (same status codes as completions)
- [ ] `extractPrincipal` helper extracted and `HandleChatCompletions` refactored to use it
- [ ] `Handler` struct gains `responseStore` field + `WithResponseStore` option
- [ ] Runtime Execute/ExecuteStream orchestration unchanged — handler calls existing methods (GetModel addition is from Phase 5 catalog, read-only, does not affect orchestration flow)
- [ ] All tests pass, no diagnostics errors

**Verify:**

- `go test ./internal/openaicompat/... -run TestHandleResponses -v`

---

### Task 5: Route registration, wiring, and OpenAPI spec

**Objective:** Wire the responses endpoint into the application. Add route, inject ResponseStore, update OpenAPI spec.

**Dependencies:** Task 4

**Files:**

- Modify: `internal/openaicompat/routes.go` (add POST /responses route)
- Modify: `cmd/server/main.go` (wire ResponseStore)
- Modify: `internal/platform/openapi/spec.go` (add endpoint)

**Key Decisions / Notes:**

- **Handler struct changes are in Task 4** (ResponseStore field, WithResponseStore option, extractPrincipal helper). Task 5 only wires them.
- **Route registration** in `routes.go`:
  ```go
  r.With(auth.RequireScope("chat:write")).Post("/responses", h.HandleResponses)
  ```
  Inside the existing `/openai/v1` route group.
- **main.go wiring** at ~line 449 (after `gatewayRuntime` creation):
  ```go
  // Create response store for conversation chaining
  responseStore, err := oaiproto.NewJSONLResponseStore("data/responses.jsonl")
  // handle err...
  openaiHandler := openaicompat.NewHandler(gatewayRuntime, openaicompat.WithResponseStore(responseStore))
  ```
- **Ensure `data/` directory exists** before creating store. The constructor should create the file if it doesn't exist.
- **OpenAPI spec** at `spec.go:62`:
  ```go
  "/openai/v1/responses": pathItem("POST", "OpenAI-compatible responses endpoint (stateless + chained, streaming supported)", "openai-compat", 200),
  ```
- **Backward compatibility:** `NewHandler(rt)` still compiles (variadic options). Verified: handler tests use `NewHandler()`, not struct literals — safe.
- **`data/` directory:** The `JSONLResponseStore` constructor creates the directory via `os.MkdirAll`. Add `data/` to `.gitignore` if not already present to prevent accidental commits.

**Definition of Done:**

- [ ] `POST /openai/v1/responses` is registered and reachable
- [ ] `chat:write` scope enforced on the route
- [ ] ResponseStore injected via `WithResponseStore` in main.go
- [ ] `NewHandler(gatewayRuntime, openaicompat.WithResponseStore(responseStore))` call in main.go
- [ ] OpenAPI spec includes the new endpoint with tag `openai-compat`
- [ ] Route-level integration test: POST to `/openai/v1/responses` through chi router verifies route registration and scope enforcement
- [ ] `go build ./cmd/server/...` succeeds
- [ ] Full test suite passes: `go test ./... -count=1`
- [ ] No diagnostics errors

**Verify:**

- `go build ./cmd/server/...`
- `go test ./internal/openaicompat/... -v`
- `go test ./pkg/aigateway/protocol/openai/... -v`
- `go vet ./...`

---

## Requirements Carried Forward

| ID | Requirement | Status | Notes |
|----|-------------|--------|-------|
| `AGW-R9` | Add `/openai/v1/responses` on top of the shared gateway kernel | **Delivered** | This plan's primary deliverable |
| `AGW-R13` | Ensure phased plans do not silently drop details | **Satisfied** | Forward trace: all deferred items mapped to future phases |
| `AGW-R1` | Preserve `POST /openai/v1/chat/completions` behavior | **Preserved** | No runtime changes — completions unaffected |
| `AGW-R2` | Preserve `GET /openai/v1/models` behavior | **Preserved** | No changes to models endpoints |
| `AGW-R7` | Keep `any-llm-go` as execution substrate | **Preserved** | Translation targets `providers.CompletionParams` |
| `AGW-R12` | Keep codebase optimized for AI-assisted development | **Satisfied** | New files are self-contained; handler < 400 lines; protocol types in single file |

## Open Questions

- Simplified streaming output ordering (all text first, then function\_calls) vs OpenAI's output-index ordering — documented as known divergence, acceptable for Phase 6.
- JSONL file compaction strategy for production — operational concern, deferred to ops/SRE.
