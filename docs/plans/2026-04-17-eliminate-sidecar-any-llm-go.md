# Eliminate Python Sidecar — Replace with any-llm-go

Created: 2026-04-17
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

## Summary

**Goal:** Replace the Python gRPC sidecar's chat provider functionality with mozilla-ai/any-llm-go, enabling the Go API server to call provider APIs directly via HTTP.

**Architecture:** New `internal/platform/llm` package with a `ProviderRegistry` that lazily creates any-llm-go provider instances from DB config (type + credentials). Chat streaming, provider testing, and model discovery all go through any-llm-go's unified `Completion`/`CompletionStream`/`ListModels` interface. The RAG subsystem stays in the sidecar as a separate gRPC service with its own client.

**Tech Stack:** Go + [mozilla-ai/any-llm-go](https://github.com/mozilla-ai/any-llm-go) (supports OpenAI, Anthropic, Gemini, Ollama/vLLM/ramalama via OpenAI-compat)

## Scope

### In Scope

- New Go provider registry wrapping any-llm-go (lazy init from DB config)
- Replace chat streaming: any-llm-go `CompletionStream` → existing SSEWriter
- Replace provider test endpoint: direct any-llm-go call instead of sidecar RPC
- Replace model discovery: any-llm-go `ListModels` instead of sidecar RPC
- Separate RAGClient with independent gRPC connection
- Delete sidecar chat provider code (Python classes, ProviderService gRPC)
- Remove ProviderService from proto (keep RAGService)
- Remove Go gRPC provider client, adapter, sidecar config

### Out of Scope

- RAG pipeline migration (stays in Python sidecar)
- SSEWriter refactoring (keep existing interface)
- Frontend changes (none needed — same API contract)
- any-llm-go gateway/platform features

## Approach

**Chosen:** Go ProviderRegistry with lazy any-llm-go initialization

**Why:** Providers created on-demand from DB config (no restart needed when wizard adds providers). any-llm-go handles all format differences (OpenAI, Anthropic, Gemini JSON shapes) behind one interface. Single binary deployment for chat.

**Alternatives considered:**
- *Startup registration* — load all providers at boot from DB. Simpler but requires restart for new providers. Rejected: conflicts with wizard workflow.
- *Keep sidecar, add Go fallback* — keep Python for complex providers, Go for simple. Rejected: maintains two systems with no benefit — any-llm-go handles all providers.

## Context for Implementer

- **any-llm-go API:** `provider.Completion(ctx, CompletionParams{Model, Messages})` for sync, `provider.CompletionStream(ctx, params)` for streaming (returns `chan CompletionResponse`), `provider.ListModels(ctx)` for discovery
- **Provider creation:** `openai.New(anyllm.WithAPIKey(key), anyllm.WithBaseURL(url))` — each provider type has its own constructor. Ollama provider works for vLLM/ramalama (OpenAI-compatible).
- **Error types:** `anyllm.ErrRateLimit`, `anyllm.ErrAuthentication`, `anyllm.ErrContextLength` — map to HTTP error responses
- **Current SSEWriter:** `internal/chat/stream.go` — `WriteToken(content)`, `WriteDone(DoneEvent)`, `WriteError(code, msg)`. Keep this interface, change the feeding loop.
- **Current message handler:** `internal/chat/message_handler.go:161-210` — gRPC stream loop that feeds SSEWriter. Replace with any-llm-go channel iteration.
- **Current provider client:** `internal/platform/provider/client.go` — gRPC wrapper. Delete entirely.
- **Current adapter:** `internal/admin/provider_client_adapter.go` — bridges gRPC client to admin.ProviderClient interface. Delete entirely.
- **RAG client:** `internal/platform/provider/rag_client.go` — separate gRPC client for RAGService. Stays, but needs its own connection (currently piggybacks on provider.Client's gRPC conn).
- **DB config:** `model_providers` table has `type`, `vault_path`, `encrypted_credentials`, `endpoint_url`, `auth_method`. Registry reads these to construct any-llm-go providers.

## Runtime Environment

- Go API: port 8080, `go run ./cmd/server`
- RAG sidecar: port 50052 (Python, only for RAG — rename config to `CHATPLATFORM_RAG_ADDR`)
- PostgreSQL: berstuk.lan:5432
- Provider APIs: direct HTTP from Go (no sidecar proxy)

## Feature Inventory

| File | Function/Feature | Task | Notes |
|------|-----------------|------|-------|
| `internal/platform/provider/client.go` | `NewClient` (gRPC conn) | Delete in T5 | Replaced by llm.Registry |
| `internal/platform/provider/client.go` | `ListModels` | T1 | `registry.ListModels()` via any-llm-go |
| `internal/platform/provider/client.go` | `Chat` | T3 | `registry.Completion()` |
| `internal/platform/provider/client.go` | `OpenChatStream` / `ChatStream` | T3 | `registry.CompletionStream()` |
| `internal/platform/provider/client.go` | `TestProvider` | T2 | Direct any-llm-go in wizard handler |
| `internal/platform/provider/client.go` | `Close` | Delete in T5 | No persistent connections needed |
| `internal/admin/provider_client_adapter.go` | `SidecarProviderClient` | Delete in T2 | Replaced by direct any-llm-go call |
| `internal/chat/message_handler.go` | gRPC stream → SSE loop | T3 | any-llm-go channel → SSE loop |
| `internal/chat/handler.go` | `HandleListModels` sidecar fallback | T3 | any-llm-go `ListModels` fallback |
| `ai-sidecar/src/server.py` | `ProviderServicer` (Chat, ChatStream, ListModels, TestProvider) | Delete in T5 | |
| `ai-sidecar/src/server.py` | `_create_temp_provider` factory | Delete in T5 | Registry does this now |
| `ai-sidecar/src/providers/*.py` | 7 provider classes | Delete in T5 | any-llm-go replaces |
| `ai-sidecar/src/providers/registry.py` | `ProviderRegistry` | Delete in T5 | Go registry replaces |
| `proto/.../provider.proto` | `ProviderService` RPCs | Delete in T5 | Keep RAGService |
| `internal/platform/provider/rag_client.go` | `RAGClient` | T4 | Stays — gets own gRPC connection |

## Assumptions

- any-llm-go's Ollama provider works for vLLM and ramalama endpoints (OpenAI-compatible) — Tasks 1, 2, 3 depend on this
- any-llm-go `CompletionStream` returns chunks with `Choices[0].Delta.Content` (same pattern as OpenAI SSE) — Task 3 depends on this
- any-llm-go `ListModels` returns model IDs that match what the sidecar currently returns — Task 1 depends on this
- RAGService proto can be compiled independently of ProviderService — Task 5 depends on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| any-llm-go Ollama provider doesn't support ramalama model IDs with colons | Medium | Low | Test with real ramalama endpoint; fall back to OpenAI provider with custom base URL |
| any-llm-go streaming format differs from current SSE expectations | Low | Medium | Verify chunk format in Task 3 test before wiring to SSEWriter |
| RAG proto compilation fails without ProviderService | Low | Low | Separate proto files if needed |
| Go 1.25 requirement for any-llm-go | Low | Medium | Check current Go version; upgrade if needed |

## Goal Verification

### Truths

1. Chat streaming works end-to-end: user sends message → Go API → any-llm-go → provider HTTP API → SSE tokens back to browser
2. Provider test endpoint validates credentials by calling any-llm-go `ListModels` directly (no sidecar)
3. Model picker returns enabled models using any-llm-go `ListModels` as fallback
4. New providers added via wizard are usable for chat without server restart (lazy registry)
5. RAG continues to work via its own gRPC client to the sidecar
6. The Go binary runs without the Python sidecar for chat functionality
7. No Python process needed to test provider credentials or stream chat responses

### Artifacts

1. `internal/platform/llm/registry.go` — ProviderRegistry
2. `internal/platform/llm/registry_test.go` — unit tests for registry
3. Updated `cmd/server/main.go` — no sidecar for chat, separate RAG client

## Progress Tracking

- [x] Task 1: Go provider registry with any-llm-go
- [x] Task 2: Replace provider test endpoint
- [x] Task 3: Replace chat streaming and model listing
- [x] Task 4: Update main.go wiring and RAG separation
- [x] Task 5: Delete sidecar chat code and ProviderService proto
- [x] Task 6: Update tests and final verification

**Total Tasks:** 6 | **Completed:** 6 | **Remaining:** 0

## Implementation Tasks

### Task 1: Go Provider Registry with any-llm-go

**Objective:** Create a provider registry that lazily creates any-llm-go provider instances from DB config.

**Dependencies:** None

**Files:**

- Create: `internal/platform/llm/registry.go`
- Create: `internal/platform/llm/registry_test.go`

**Key Decisions / Notes:**

- `go get github.com/mozilla-ai/any-llm-go` + provider sub-packages
- `ProviderRegistry` struct holds `*pgxpool.Pool` + `VaultReader` + a `sync.Map` cache of created providers
- `GetProvider(ctx, providerName)` → looks up DB config → creates any-llm-go provider → caches it
- Provider type mapping: `openai` → `openai.New()`, `anthropic` → `anthropic.New()`, `gemini` → Google provider, `vllm`/`ramalama`/`custom` → `openai.New(WithBaseURL(endpoint))` (OpenAI-compatible)
- `TestProviderCredentials(ctx, providerType, credentials)` → creates temp provider, calls `ListModels`, returns results
- `InvalidateProvider(providerName)` → removes cached provider (called when admin updates credentials)
- Credentials retrieved from Vault or encrypted DB using existing `ProviderStore.GetCredentials()`

**Definition of Done:**

- [ ] Registry creates correct any-llm-go provider for each type
- [ ] Providers cached after first creation
- [ ] TestProviderCredentials lists models without persisting
- [ ] Unit tests cover all 7 provider types
- [ ] `go test ./internal/platform/llm/...` passes

---

### Task 2: Replace Provider Test Endpoint

**Objective:** Update the wizard's test provider endpoint to use the registry directly instead of the sidecar RPC.

**Dependencies:** Task 1

**Files:**

- Modify: `internal/admin/provider_wizard.go` — update ProviderClient interface and implementation
- Delete: `internal/admin/provider_client_adapter.go`
- Modify: `internal/admin/handler.go` — pass registry instead of wizard's ProviderClient

**Key Decisions / Notes:**

- `ProviderClient` interface changes: `TestProvider(ctx, req)` now calls `registry.TestProviderCredentials()`
- The adapter (`SidecarProviderClient`) is deleted — no more gRPC hop
- `HandleRefreshModels` uses `registry.GetProvider(ctx, providerName)` then `provider.ListModels(ctx)`

**Definition of Done:**

- [ ] POST /admin/providers/test validates credentials via any-llm-go (no sidecar)
- [ ] Refresh models uses registry to call provider directly
- [ ] `provider_client_adapter.go` deleted
- [ ] Existing wizard tests pass with updated mocks

---

### Task 3: Replace Chat Streaming and Model Listing

**Objective:** Replace gRPC stream consumption in message_handler.go with any-llm-go `CompletionStream`. Replace `HandleListModels` sidecar fallback.

**Dependencies:** Task 1

**Files:**

- Modify: `internal/chat/message_handler.go` — replace gRPC stream loop with any-llm-go channel
- Modify: `internal/chat/handler.go` — replace `providerClient.ListModels` with registry
- Remove: `pb` import and all gRPC protobuf references from chat package

**Key Decisions / Notes:**

- Message handler changes from `*provider.Client` to `*llm.ProviderRegistry`
- Streaming loop: `for chunk := range chunks { sse.WriteToken(chunk.Choices[0].Delta.Content) }`
- Build `anyllm.CompletionParams` from `conv.ModelID`, history messages, system prompt
- Map `anyllm.ErrContextLength` to 400 response (supplements existing CheckContextLimit)
- `HandleListModels` fallback: `registry.GetProvider()` → `provider.ListModels()` instead of gRPC call
- SSEWriter interface unchanged — only the feeding loop changes

**Definition of Done:**

- [ ] Verify any-llm-go CompletionStream chunk format matches expected structure (unit test with mock provider)
- [ ] Chat streaming works: user message → any-llm-go → SSE tokens to browser
- [ ] Model listing falls back to any-llm-go when no provider_models configured
- [ ] No gRPC/protobuf imports in chat package
- [ ] All chat tests pass

---

### Task 4: Update main.go Wiring and RAG Separation

**Objective:** Remove sidecar connection for chat, create separate RAG gRPC client, wire registry into handlers.

**Dependencies:** Task 2, Task 3

**Files:**

- Modify: `cmd/server/main.go` — remove provider.NewClient, add llm.NewRegistry, separate RAG connection
- Modify: `internal/platform/config/config.go` — rename `SidecarConfig` to `RAGConfig` with `Addr` field
- Modify: `internal/platform/provider/rag_client.go` — create own gRPC connection (not from provider.Client)
- Modify: `deploy/quadlet/chatplatform-api.container` — rename CHATPLATFORM_SIDECAR_ADDR to CHATPLATFORM_RAG_ADDR
- Modify: `deploy/helm/chatplatform/templates/deployment-api.yaml` — rename CHATPLATFORM_SIDECAR_ADDR to CHATPLATFORM_RAG_ADDR

**Key Decisions / Notes:**

- Remove `provider.NewClient(cfg.Sidecar.Addr)` — no more sidecar for chat
- Add `registry := llm.NewRegistry(pool, vaultClient, providerStore)`
- RAG gets `cfg.RAG.Addr` (rename from `cfg.Sidecar.Addr`) and its own `grpc.Dial`
- `NewMessageHandler` takes `*llm.ProviderRegistry` instead of `*provider.Client`
- `NewHandler` (chat) takes `*llm.ProviderRegistry` instead of `*provider.Client`
- Environment variable: `CHATPLATFORM_RAG_ADDR` (rename from `CHATPLATFORM_SIDECAR_ADDR`)

**Definition of Done:**

- [ ] Server starts without sidecar for chat
- [ ] RAG works via separate gRPC connection (verified: `uv run pytest ai-sidecar/tests/test_rag.py`)
- [ ] `go build ./cmd/server` succeeds
- [ ] Config uses `RAGConfig` instead of `SidecarConfig`
- [ ] Deployment configs updated (Quadlet, Helm)

---

### Task 5: Delete Sidecar Chat Code and ProviderService Proto

**Objective:** Remove all sidecar chat provider code and ProviderService gRPC definitions. Keep RAG.

**Dependencies:** Task 4

**Files:**

- Delete: `internal/platform/provider/client.go` (entire file)
- Delete: `ai-sidecar/src/providers/openai.py`, `anthropic.py`, `gemini.py`, `openai_compat.py`, `vllm.py`, `ramalama.py`
- Delete: `ai-sidecar/src/providers/registry.py`
- Delete: `ai-sidecar/src/providers/base.py` (chat types — keep if RAG needs them)
- Modify: `ai-sidecar/src/server.py` — remove ProviderServicer, _create_temp_provider, provider imports
- Modify: `proto/chatplatform/provider/v1/provider.proto` — remove ProviderService RPCs, keep RAG
- Regenerate: Go and Python stubs (`make proto-gen` or manual)
- Delete: `ai-sidecar/tests/test_server.py` (TestProvider factory tests), `test_providers_*.py`

**Key Decisions / Notes:**

- The sidecar becomes a RAG-only service: `ai-sidecar/src/server.py` only registers RAGServicer
- RAG already separated in `proto/chatplatform/rag/v1/rag.proto` — only need to remove ProviderService from `proto/chatplatform/provider/v1/provider.proto` or delete the provider proto entirely if no other services remain.
- Keep `ai-sidecar/src/rag/` and `ai-sidecar/src/embeddings/` untouched
- Keep `ai-sidecar/tests/test_rag.py` and `test_registry.py` (if registry has RAG-only tests)
- Update `.env.dev`: rename `CHATPLATFORM_SIDECAR_ADDR` to `CHATPLATFORM_RAG_ADDR`

**Definition of Done:**

- [ ] `internal/platform/provider/client.go` deleted
- [ ] No ProviderService RPCs in proto
- [ ] Sidecar only serves RAGService
- [ ] `go build ./...` and `uv run pytest` pass
- [ ] No chat-related Python provider code remains

---

### Task 6: Update Tests and Final Verification

**Objective:** Ensure all tests pass, update documentation, verify end-to-end with real provider.

**Dependencies:** Task 5

**Files:**

- Modify: `internal/admin/model_store_test.go` — update mock types if changed
- Modify: `internal/chat/handler_test.go` — use registry instead of nil provider client
- Modify: `internal/chat/context_test.go` — verify unchanged
- Modify: `test/e2e/provider_wizard_test.go` — verify unchanged
- Modify: `docs/guides/ramalama-provider-setup.md` — remove sidecar from setup instructions
- Modify: `docs/guides/provider-setup.md` — remove sidecar section

**Key Decisions / Notes:**

- Run `go test ./...` — zero failures
- Run `go vet ./...` — clean
- Run `npm run build` — frontend unchanged but verify
- Run end-to-end: `ramalama serve -p 8888 tinyllama` + `./chatplatform-server` (two processes only)
- Verify streaming chat works without sidecar

**Definition of Done:**

- [ ] `go test ./...` passes
- [ ] `go vet ./...` clean
- [ ] `npm run build` succeeds
- [ ] End-to-end: start ramalama + server (2 processes only), POST chat message, receive SSE stream with tokens, GET /models returns ramalama models
- [ ] Documentation updated — no sidecar references for chat
- [ ] Guides show simplified setup (ramalama serve + chatplatform-server)

## Deferred Ideas

- **JSON-LD for audit events** — store audit fields as append-only JSON-LD with `@context`/`@type` for self-describing, linked audit trail. Current `audit.Event` is simple structs; JSON-LD would add semantic richness and portability. Separate plan.

## Open Questions

- Does any-llm-go require Go 1.25? Current project may use an older version — check `go.mod` and upgrade if needed.
- Does any-llm-go's Ollama/OpenAI provider handle model IDs with colons (e.g., `tinyllama:latest`)? Needs testing with real ramalama endpoint.
