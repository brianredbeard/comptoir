# Sidecar Config, Dev-Up Idempotency & MCP Tools Endpoint Fix Plan

Created: 2026-04-23
Author: sovereign@local
Status: COMPLETE
Approved: Yes
Iterations: 0
Worktree: No
Type: Bugfix

## Summary

**Symptom:** (1) `make dev-up` silently reuses stale sidecar containers, ignoring Dockerfile/config changes. (2) Default model name `all-MiniLM-L6-v2` fails in non-dev deployments. (3) Tests bless the broken default. (4) Banner lies about backend/model. (5) `/mcp/tools` endpoint missing — frontend calls it, backend never wired it.

**Trigger:** (1) Run `make dev-up` after changing Dockerfile or env vars. (2) Deploy sidecar without `CHATPLATFORM_RAG_EMBEDDING_MODEL` override. (5) Any frontend component calling `mcpApi.listAvailableTools()`.

**Root Cause:**
1. `deploy/dev/scripts/dev-up.sh:202` — `container exists` path just starts, skips sync/rebuild/env entirely
2. `ai-sidecar/src/config.py:24` — `rag_embedding_model` defaults to `"all-MiniLM-L6-v2"` (short name), but HuggingFace resolution requires `"sentence-transformers/all-MiniLM-L6-v2"` (full repo path)
3. `ai-sidecar/tests/test_config.py:27`, `test_server_init.py:15,23` — assert the broken short name
4. `deploy/dev/scripts/dev-up.sh:253` — banner hardcodes `"all-MiniLM-L6-v2 (local ONNX)"` but container runs torch
5. `internal/mcpctrl/handler.go:337-345` — `RegisterRoutes` has no `GET /mcp/tools` route; `GetToolsForConversation` exists in store but no handler calls it

## Investigation

- **Bug 1:** The sidecar block follows the same pattern as postgres/keycloak/spicedb (`container exists → start`), but those are stateless infrastructure services. The sidecar is application code — it needs rebuild on source changes. Fix: always remove+recreate on `dev-up`, or detect image staleness.
- **Bug 2:** The short name `all-MiniLM-L6-v2` worked with the ONNX backend's `SentenceTransformer` resolver but fails with torch backend and `HybridChunker(tokenizer=...)` which passes it directly to HuggingFace hub. The `pipeline.py:58-59` falls through: `rag_chunker_tokenizer` is empty → uses `rag_embedding_model` → short name → `repository-not-found`.
- **Bug 5:** Frontend `web/src/api/mcp.ts:35` defines `listAvailableTools()` calling `GET /mcp/tools`. Backend `internal/mcpctrl/store.go:118` has `GetToolsForConversation()` with the query. But no handler was ever written to connect them. The handler needs to parse `?workspace_id=` param, call the store, and return the tool list.

## Fix Approach

**Chosen:** Fix at source — correct defaults, make dev-up idempotent, wire the missing endpoint.

**Files:**
- `ai-sidecar/src/config.py` — fix default model name
- `ai-sidecar/tests/test_config.py` — update assertion
- `ai-sidecar/tests/test_server_init.py` — update assertion
- `deploy/dev/scripts/dev-up.sh` — always recreate sidecar + fix banner
- `internal/mcpctrl/handler.go` — add `HandleListAvailableTools` + register route

**Strategy:**
1. Change default to `sentence-transformers/all-MiniLM-L6-v2` at the source (config.py), remove the dev-up override (no longer needed)
2. dev-up: always `rm -f` + rebuild + `run` for sidecar (it's app code, not infra)
3. Add handler that calls `GetToolsForConversation` and returns `{tools: [...]}` JSON
4. Fix banner text

## Progress

- [x] Task 1: Fix sidecar defaults + tests
- [x] Task 2: Fix dev-up idempotency + banner
- [x] Task 3: Wire /mcp/tools endpoint
- [x] Task 4: Verify

**Tasks:** 4 | **Done:** 4

## Tasks

### Task 1: Fix sidecar defaults + tests

**Objective:** Change default `rag_embedding_model` to full HF path, update all tests.
**Files:**
- `ai-sidecar/src/config.py:24` — `"all-MiniLM-L6-v2"` → `"sentence-transformers/all-MiniLM-L6-v2"`
- `ai-sidecar/tests/test_config.py:27` — update assertion
- `ai-sidecar/tests/test_server_init.py:15,23` — update fixture + assertion
**TDD:** Update tests first (RED — they'll fail against old default), then fix config (GREEN).
**Verify:** `cd ai-sidecar && uv run pytest tests/ -q`

### Task 2: Fix dev-up idempotency + banner

**Objective:** Make `make dev-up` always rebuild sidecar from source. Fix stale banner.
**Files:**
- `deploy/dev/scripts/dev-up.sh` — remove `container exists` early-return for sidecar, always `rm -f` + sync + build + run. Remove `CHATPLATFORM_RAG_EMBEDDING_MODEL` env override (default is now correct). Fix banner to say `sentence-transformers/all-MiniLM-L6-v2 (local torch)`.
**Acceptance:** With an existing `chatplatform-ai-sidecar` container present, `make dev-up` must: (1) remove the old container, (2) rsync source, (3) rebuild image, (4) run new container. Verify by reading the script — no `container exists` conditional bypass for sidecar.
**Separate commit:** Sidecar/dev-up fixes are independent of MCP endpoint work.

### Task 3: Wire /mcp/tools endpoint

**Objective:** Add `HandleListAvailableTools` handler and `GET /mcp/tools` route, mapping internal types to the frontend DTO shape.
**Files:**
- `internal/mcpctrl/handler.go` — update `StoreInterface` to include `GetToolsForConversation`. Add `HandleListAvailableTools` handler: parse `?workspace_id=` param, call `store.GetToolsForConversation()`, map `Tool` + `ToolRouting` → `{tools: [{name, description, server_name}]}` (matching `web/src/api/mcp.ts:28` `AvailableTool` shape). Register `r.Get("/mcp/tools", h.HandleListAvailableTools)` in `RegisterRoutes`.
- `internal/mcpctrl/store.go:155` — populate `ServerName` in `ToolRouting` from the query's `sd.name` column (already selected but not scanned into routing). Or construct the DTO in the handler by joining `serverName` from the scan.
- `internal/mcpctrl/handler_test.go` — update mock store with `GetToolsForConversation` stub.
**TDD:** Add test, then implement handler.
**Separate commit:** MCP endpoint work is independent of sidecar fixes.
**Verify:** `go test ./internal/mcpctrl/ -run TestHandler -v`

### Task 4: Verify

**Objective:** Full test suite + build.
**Verify:** `go test ./... -count=1 && cd ai-sidecar && uv run pytest tests/ -q && cd .. && go build ./...`
