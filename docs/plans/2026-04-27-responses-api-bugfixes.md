# Responses API Bugfixes

Created: 2026-04-27
Author: redbeard@redhat.com
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Bugfix

## Summary

**Symptom:** Five defects in the Responses API implementation:
1. Silent drop of unsupported content parts (fail-open instead of fail-closed)
2. JSONL store files created with 0644 permissions (conversation data readable by other users)
3. TTL not checked at runtime — expired responses remain chainable
4. Tool calls stored in map, emitted via range — non-deterministic ordering
5. Zero-value `Created` timestamp causes immediate TTL eviction on restart

**Trigger:** All five are latent — they exist in the code and will manifest under specific conditions (unsupported content types, multi-user system, long-running process, streaming with multiple tool calls, providers that don't set Created).

**Root Cause:** Five independent defects, each traced to specific file:line:

| # | Root Cause | File:Line |
|---|-----------|-----------|
| 1 | Content loop only matches `input_text`, silently skips all other types (e.g. `input_image`) | `pkg/aigateway/protocol/openai/responses.go:127-130` |
| 2 | `os.OpenFile` mode is `0644` — group/other-readable | `pkg/aigateway/protocol/openai/store.go:66` |
| 3 | `Get()` returns entries regardless of age — TTL only checked during `replayJSONL()` at startup | `pkg/aigateway/protocol/openai/store.go:133` |
| 4 | `toolCallsMap` is `map[string]*providers.ToolCall`, `range` at :398 emits undefined order | `internal/openaicompat/responses.go:227,398` |
| 5 | `Created: completion.Created` copies zero value when provider omits timestamp — zero < any TTL cutoff | `pkg/aigateway/protocol/openai/responses.go:192` |

## Investigation

- **Bug 1:** `responses.go:122-153` — the outer switch on `item.Type` correctly rejects unknown types with a default case at :151. But the inner loop at :127 over `item.Content` only matches `input_text` via `if c.Type == "input_text"` — any other content type (images, audio, etc.) is silently dropped. This is a security-relevant fail-open.
- **Bug 2:** `store.go:66` — `os.OpenFile(path, ..., 0644)`. The JSONL file contains full conversation data (user messages, assistant responses, tool call arguments). On shared systems, 0644 allows any local user to read this data.
- **Bug 3:** `store.go:88-128` (replayJSONL) checks TTL at :115. But `Get()` at :133-153 has no TTL check — once an entry survives startup replay, it remains accessible forever until the next restart. `Put()` at :156-180 also doesn't check, but that's correct since newly stored entries are fresh.
- **Bug 4:** `internal/openaicompat/responses.go:227` — `toolCallsMap := make(map[string]*providers.ToolCall)`. The map is used for streaming tool call assembly (arguments may span multiple chunks). At :398, `for _, tc := range toolCallsMap` iterates in undefined order. If a provider returns tool calls A, B, C in that order, the client may receive them in any permutation.
- **Bug 5:** `responses.go:186-193` — `FromChatCompletion` copies `completion.Created` directly. If a provider doesn't set `Created`, it's zero (Go default for int64). When stored via `Put()`, `CreatedAt` is 0. On restart, `replayJSONL` computes cutoff as `time.Now().Add(-ttl).Unix()` (~current time minus TTL). Since 0 < any reasonable cutoff, the entry is evicted.

## Fix Approach

All five are isolated, single-approach fixes with no alternative strategies:

1. **Fail-closed content validation:** Add rejection for non-`input_text` content types in the inner loop
2. **Restrictive permissions:** Change `0644` → `0600`
3. **Runtime TTL enforcement:** Add TTL check in `Get()` comparing `CreatedAt` against `time.Now().Add(-s.ttl)`
4. **Ordered tool call emission:** Replace `map[string]*providers.ToolCall` with `[]*providers.ToolCall` + index map for O(1) ID lookup during merge, preserving insertion order
5. **Zero-value timestamp fallback:** In `FromChatCompletion`, if `completion.Created == 0`, use `time.Now().Unix()`

**Files:**
- `pkg/aigateway/protocol/openai/responses.go` (bugs 1, 5)
- `pkg/aigateway/protocol/openai/store.go` (bugs 2, 3)
- `internal/openaicompat/responses.go` (bug 4)

**Tests:**
- `pkg/aigateway/protocol/openai/responses_test.go` (bugs 1, 5)
- `pkg/aigateway/protocol/openai/store_test.go` (bugs 2, 3)
- `internal/openaicompat/responses_test.go` (bug 4)

## Progress

- [x] Task 1: Write regression tests for all 5 bugs
- [x] Task 2: Implement fixes
- [x] Task 3: Verify
      **Tasks:** 3 | **Done:** 3

## Tasks

### Task 1: Write Regression Tests

**Objective:** Write one regression test per bug, verify each FAILS against current code.
**Files:**
- `pkg/aigateway/protocol/openai/responses_test.go`
- `pkg/aigateway/protocol/openai/store_test.go`
- `internal/openaicompat/responses_test.go`

**Tests:**
1. `TestToCompletionParams_UnsupportedContentType` — send `input_image` content part, expect error (currently passes silently)
2. `TestJSONLResponseStore_FilePermissions` — create store, stat file, assert mode is `0600` (currently `0644`)
3. `TestJSONLResponseStore_RuntimeTTLEviction` — put entry, advance clock past TTL, Get must return `ErrResponseNotFound` (currently returns stale entry)
4. Streaming tool call order test — verify tool calls emitted in provider order, not random map order (run N times to catch non-determinism)
5. `TestFromChatCompletion_ZeroCreatedFallback` — pass completion with `Created: 0`, assert `resp.Created > 0` (currently copies zero)

**TDD:** Write all tests → run → verify all FAIL → proceed to Task 2
**Verify:** `go test ./pkg/aigateway/protocol/openai/... ./internal/openaicompat/... -run "UnsupportedContent|FilePermissions|RuntimeTTL|ToolCallOrder|ZeroCreated" -v`

### Task 2: Implement Fixes

**Objective:** Minimal fix for each bug, one at a time.
**Files:**
- `pkg/aigateway/protocol/openai/responses.go` — bugs 1, 5
- `pkg/aigateway/protocol/openai/store.go` — bugs 2, 3
- `internal/openaicompat/responses.go` — bug 4

**Fixes:**
1. In `ToCompletionParams` content loop: after matching `input_text`, add `else` returning `fmt.Errorf("unsupported content type: %s", c.Type)`
2. Change `0644` → `0600` in `OpenFile` call
3. In `Get()`: after map lookup, check `time.Now().Add(-s.ttl).Unix()` against `resp.CreatedAt`, return `ErrResponseNotFound` if expired
4. Replace `toolCallsMap map[string]*providers.ToolCall` with `toolCalls []*providers.ToolCall` + `toolCallIndex map[string]int`. On merge, look up index from map, update slice entry. On emit, range over slice.
5. In `FromChatCompletion`: `created := completion.Created; if created == 0 { created = time.Now().Unix() }`; use `created` for `resp.Created`

**TDD:** Implement each fix → run regression test → verify PASS → next fix → run full suite
**Verify:** `go test ./pkg/aigateway/protocol/openai/... ./internal/openaicompat/... -v`

### Task 3: Verify

**Objective:** Full test suite, vet, lint
**Verify:** `go test ./... -count=1 && go vet ./...`
