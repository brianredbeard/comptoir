# RAG Sidecar with ONNX Hardware Abstraction Implementation Plan

Created: 2026-04-23
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 4
Worktree: No
Type: Feature

## Summary

**Goal:** Complete the RAG sidecar by initializing the embedding provider (ONNX-first local inference via sentence-transformers, with explicit torch fallback and remote OpenAI option), the asyncpg connection pool for pgvector storage, startup dimension validation, and fixing the document_id type mismatch that blocks ingestion — replacing the TODOs in `server.py:28-29`.

**Architecture:** The sidecar uses sentence-transformers' native ONNX backend (`SentenceTransformer(model, backend="onnx", model_kwargs={"provider": ...})`) for local embeddings, avoiding reimplementation of tokenization/pooling/normalization. Hardware acceleration is configured via explicit ONNX Runtime execution providers (CoreML for Apple, CUDA for NVIDIA, ROCm for AMD, CPU as universal fallback), with `auto` resolving to the best available. One deployment uses one embedding space — the vector column dimension is not changed by default; startup validates provider dimension against the DB column and refuses to start on mismatch. Operators change the dimension via a provided migration when switching providers.

**Tech Stack:** Python 3.11+, sentence-transformers (ONNX backend), onnxruntime, asyncpg, pgvector, pydantic-settings, gRPC

## Scope

### In Scope

- Config expansion: `database_url`, `rag_embedding_provider` (local|remote), `rag_local_backend` (onnx|torch), `rag_onnx_provider` (auto|cpu|cuda|coreml|directml|rocm), `rag_embedding_model`
- ONNX execution provider resolution (auto-detect with explicit override)
- `LocalEmbeddingProvider` update to use ONNX backend via sentence-transformers
- `RemoteEmbeddingProvider` update to derive dimension from model name (not hardcoded 1536)
- asyncpg connection pool initialization with pgvector extension (DB is **required** for RAG mode)
- Startup dimension validation (provider.dimension vs DB column dimension)
- Server wiring replacing TODOs
- Fix `document_id` type mismatch: `document_chunks.document_id` is UUID FK but Go sends `"attachment:<uuid>"` strings — change column to `TEXT` and drop the FK
- Fix ingestion behavior when DB is unavailable: fail hard, do not report `status="ready"` for unstored chunks
- Migration for `document_id` type fix (separate from optional dimension migration)
- Optional operator-run migration template for changing vector dimension
- Dependencies update in pyproject.toml

### Out of Scope

- Multiple embedding spaces per deployment (future — separate `embedding_space` concept)
- Model download/caching management (sentence-transformers handles this)
- Document parsing improvements (ingest.py docling is separate)
- Go RAG client protocol changes (rag_client.go already works with the gRPC interface)
- Quantized ONNX model support (future optimization)
- Batch size tuning for embed calls
- Authentication/TLS on the gRPC server

## Approach

**Chosen:** ONNX-first via sentence-transformers native backend

**Why:** Sentence-transformers already supports `backend="onnx"` with configurable execution providers, so we get ONNX inference without reimplementing tokenization, pooling, or normalization. This is the lowest-risk path — the `LocalEmbeddingProvider` abstraction stays small, and we leverage a maintained upstream library for the hard parts.

**Alternatives considered:**
- **Raw ONNX Runtime + custom tokenizer:** More control but requires reimplementing tokenization/pooling/normalization per model. High maintenance burden for marginal benefit.
- **Replace sentence-transformers with optimum:** optimum's `ORTModelForFeatureExtraction` is what sentence-transformers uses internally for ONNX backend. Going direct adds complexity without benefit since ST wraps it cleanly.
- **Keep PyTorch as default, ONNX optional:** Misses the goal of hardware abstraction — PyTorch CUDA != ONNX CUDA != CoreML. ONNX Runtime is the unifying layer.

**Dimension strategy:** The existing `vector(1536)` column stays as the shipped default. If deploying with local embeddings (384-dim), the operator runs the dimension-change migration (provided as a template). Startup validation catches mismatches before any data flows. This avoids the plan shipping a migration that breaks remote-provider deployments.

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:**
  - `ai-sidecar/src/embeddings/base.py:4` — `EmbeddingProvider` ABC with `dimension` property and `embed()` method. All providers implement this.
  - `ai-sidecar/src/config.py:4` — `SidecarConfig` uses pydantic-settings with `CHATPLATFORM_` env prefix. All config is env-var-driven.
  - `ai-sidecar/src/rag/pipeline.py:8` — `RAGPipeline` expects `embedding_provider` (implements `EmbeddingProvider`) and `db_pool` (asyncpg pool).

- **Conventions:**
  - Structured logging via `structlog.get_logger()` — use key=value pairs, not format strings.
  - Async throughout — the gRPC server is `grpc.aio`, pool is asyncpg, embed is async.
  - Config values are lowercase with underscores, env vars are `CHATPLATFORM_` prefixed uppercase.

- **Key files:**
  - `ai-sidecar/src/server.py` — gRPC server entry point. Lines 28-29 have the TODOs to replace.
  - `ai-sidecar/src/embeddings/local.py` — `LocalEmbeddingProvider`, currently uses raw sentence-transformers. Needs ONNX backend.
  - `ai-sidecar/src/embeddings/remote.py` — `RemoteEmbeddingProvider`, uses OpenAI API. Needs dynamic dimension.
  - `ai-sidecar/src/rag/pipeline.py` — Ingestion pipeline, calls `self.embedding.embed()` and `self.db.acquire()`. Currently silently succeeds without DB — must be fixed.
  - `ai-sidecar/src/rag/retriever.py` — Retrieval, calls `self.embedding.embed()` for query and `self.db.acquire()` for pgvector search.
  - `internal/platform/db/migrations/000010_create_documents.up.sql` — Current migration with `vector(1536)` and UUID FK on `document_chunks.document_id`.

- **Gotchas:**
  - **document_id type mismatch (blocker):** `document_chunks.document_id` is `UUID NOT NULL REFERENCES documents(id)`, but Go's `attachment_rag.go:24` sends `"attachment:<uuid>"` as `document_id`. This will cause a PostgreSQL type error on INSERT. Must change column to `TEXT` and drop the FK constraint. The sidecar's `pipeline.py:44` passes `document_id` as a string — it was never UUID-safe.
  - `SentenceTransformer(model, backend="onnx")` auto-exports to ONNX if not already available. First load may be slow.
  - ONNX execution providers must be installed separately: `onnxruntime` for CPU, `onnxruntime-gpu` for CUDA, `onnxruntime-silicon` for CoreML. The base `onnxruntime` package always provides `CPUExecutionProvider`.
  - `model_kwargs={"provider": "CoreMLExecutionProvider"}` is how you select Apple hardware — not "Metal".
  - asyncpg requires the `pgvector` Python package's `register_vector()` to handle vector types.

- **Domain context:**
  - The sidecar is a Python gRPC service that the Go server (`chatplatform-server`) calls via `rag_client.go`. The Go server owns the PostgreSQL database and runs migrations. The sidecar connects to the same database for vector operations only.
  - One deployment = one embedding model = one vector dimension. Switching models requires reindexing all documents.

## Runtime Environment

- **Start command:** `uv run python -m src.server` (from `ai-sidecar/` directory)
- **Port:** `CHATPLATFORM_SIDECAR_PORT` (default 50052)
- **Health check:** gRPC Health v1 on service name `chatplatform.rag.v1.RAGService`
- **Dependencies:** PostgreSQL with pgvector extension (required), embedding model (downloaded on first use)

## Assumptions

- sentence-transformers `backend="onnx"` with `model_kwargs={"provider": ...}` is the stable API for ONNX execution provider selection — supported by [sbert.net docs](https://www.sbert.net/docs/sentence_transformer/usage/efficiency) — Tasks 3, 4 depend on this
- `onnxruntime.get_available_providers()` returns a list of installed execution provider names — supported by [ONNX Runtime docs](https://onnxruntime.ai/docs/api/python/) — Task 3 depends on this
- The Go server runs migrations before the sidecar starts, so the DB schema is always up-to-date when the sidecar connects — supported by existing migration setup in `internal/platform/db/` — Tasks 5, 6 depend on this
- asyncpg `create_pool()` with pgvector's `register_vector()` correctly handles vector type serialization — supported by [pgvector Python docs](https://github.com/pgvector/pgvector-python) — Task 5 depends on this
- The `all-MiniLM-L6-v2` model is available on HuggingFace Hub and auto-exports to ONNX via sentence-transformers — supported by model availability and ST docs — Task 4 depends on this
- `document_chunks.document_id` was always intended to be a generic string key, not a UUID FK — the FK to `documents.id` was an early schema mistake. Changing to TEXT + dropping FK requires an explicit cascade replacement (trigger on `documents` DELETE). — Task 2 depends on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| ONNX auto-export on first load takes 30+ seconds, blocking startup | Medium | Medium | Log clearly during export; health check stays NOT_SERVING until ready; document in ops guide |
| `onnxruntime-silicon` (CoreML) not available via pip on all macOS versions | Low | Low | Fall back to CPU if CoreML provider not available; log warning with install instructions |
| Dimension mismatch between provider and DB causes silent data corruption | High | Critical | Validate at startup — refuse to start if dimension mismatch, log exact values and required action |
| asyncpg pool exhaustion under high ingestion load | Low | Medium | Default pool min=2, max=10; configurable; log pool stats at startup |
| Dropping FK on document_chunks.document_id loses cascade delete | Medium | Medium | Replace FK cascade with a PostgreSQL trigger: `AFTER DELETE ON documents` → `DELETE FROM document_chunks WHERE document_id = OLD.id::text`. Trigger is created in the same migration that drops the FK. Attachment-sourced chunks (no `documents` row) are cleaned up by the Go server calling `DELETE FROM document_chunks WHERE document_id = $1` when an attachment is deleted. |

## Goal Verification

### Truths

1. The sidecar starts successfully with `rag_embedding_provider=local`, loads the ONNX model, and reports SERVING health
2. The sidecar starts successfully with `rag_embedding_provider=remote` and a valid OpenAI API key
3. `IngestDocument` RPC with `document_id="attachment:<uuid>"` stores chunks successfully (no UUID type error)
4. `IngestDocument` RPC returns a gRPC INTERNAL error (not `status="ready"`) when DB storage fails — Go client sees `err != nil`
5. `Retrieve` RPC with `workspace_id` returns only workspace-document chunks (status=ready), excludes attachment chunks; `Retrieve` RPC without `workspace_id` returns both workspace and attachment chunks
6. `Embed` RPC returns embeddings with the correct dimension matching the configured model
7. Startup fails with a clear error when provider dimension doesn't match DB column dimension
8. `CHATPLATFORM_RAG_ONNX_PROVIDER=auto` selects the best available execution provider (not just CPU)

### Artifacts

- `ai-sidecar/src/config.py` — all new config fields present
- `ai-sidecar/src/embeddings/local.py` — ONNX backend with provider selection
- `ai-sidecar/src/embeddings/remote.py` — dynamic dimension from model name
- `ai-sidecar/src/embeddings/onnx_providers.py` — execution provider resolution logic
- `ai-sidecar/src/server.py` — TODOs replaced with real initialization
- `ai-sidecar/src/rag/pipeline.py` — ingestion fails hard without DB
- `internal/platform/db/migrations/000032_fix_document_chunks_id_type.up.sql` — document_id TEXT migration
- `internal/platform/db/migrations/000033_rag_change_embedding_dimension.up.sql` — operator-run dimension template
- `ai-sidecar/tests/test_embeddings.py` — unit tests for provider resolution and local provider
- `ai-sidecar/tests/test_server_init.py` — unit tests for startup wiring and dimension validation

## Progress Tracking

- [x] Task 1: Config expansion and dependencies
- [x] Task 2: Fix document_id type, retrieval model, and ingestion error handling
- [x] Task 3: ONNX execution provider resolution
- [x] Task 4: LocalEmbeddingProvider ONNX backend
- [x] Task 5: Database pool initialization and dimension validation
- [x] Task 6: Server wiring and startup orchestration
- [x] Task 7: RemoteEmbeddingProvider dynamic dimension
- [x] Task 8: Attachment chunk cleanup in Go
- [x] Task 9: Operator migration template for vector dimension
- [x] Task 10: Integration tests

**Total Tasks:** 10 | **Completed:** 10 | **Remaining:** 0

## Implementation Tasks

### Task 1: Config Expansion and Dependencies

**Objective:** Add all new configuration fields to `SidecarConfig` and update `pyproject.toml` dependencies.

**Dependencies:** None

**Files:**

- Modify: `ai-sidecar/src/config.py`
- Modify: `ai-sidecar/pyproject.toml`
- Test: `ai-sidecar/tests/test_config.py`

**Key Decisions / Notes:**

- New config fields (all `CHATPLATFORM_` prefixed):
  - `database_url: str = ""` — PostgreSQL connection string (e.g., `postgresql://user:pass@host:5432/db`)
  - `rag_embedding_provider: str = "local"` — `local` or `remote`
  - `rag_local_backend: str = "onnx"` — `onnx` or `torch`
  - `rag_onnx_provider: str = "auto"` — `auto|cpu|cuda|coreml|directml|rocm`
  - `rag_embedding_model: str = "all-MiniLM-L6-v2"` — HuggingFace model name
  - `rag_embedding_base_url: str = ""` — optional base URL for remote provider (vLLM, Azure)
  - `rag_embedding_remote_model: str = "text-embedding-3-small"` — model name for remote API
  - `rag_db_pool_min: int = 2` — asyncpg pool minimum connections
  - `rag_db_pool_max: int = 10` — asyncpg pool maximum connections
- Add `onnxruntime>=1.18.0` to main dependencies (CPU provider always available)
- Add `optimum[onnxruntime]>=1.19.0` to main dependencies (needed for ST ONNX backend)
- Move `sentence-transformers>=3.0.0` from optional `[local-embeddings]` to main dependencies
- Add optional extras: `[cuda]` for `onnxruntime-gpu`, `[apple]` for `onnxruntime-silicon`
- Add comments in `pyproject.toml` documenting which extra to install per target environment:
  - Base install (`uv pip install .`): CPU-only, works everywhere
  - NVIDIA GPU (`uv pip install ".[cuda]"`): installs `onnxruntime-gpu`
  - Apple Silicon (`uv pip install ".[apple]"`): installs `onnxruntime-silicon`
  - AMD GPU: install `onnxruntime-rocm` manually (not on PyPI as extra)

**Definition of Done:**

- [ ] All config fields load correctly from environment variables with `CHATPLATFORM_` prefix
- [ ] `load_config()` returns a `SidecarConfig` with all new fields and correct defaults
- [ ] `pyproject.toml` has updated dependencies with installation comments
- [ ] All tests pass
- [ ] No diagnostics errors

**Verify:**

- `cd ai-sidecar && uv run pytest tests/test_config.py -q`

---

### Task 2: Fix document_id Type Mismatch, Retrieval Model, and Ingestion Error Handling

**Objective:** Fix three correctness blockers: (1) `document_chunks.document_id` is UUID FK but the Go caller sends string values like `"attachment:<uuid>"`, (2) the retriever's `INNER JOIN documents` filters out attachment-sourced chunks that have no `documents` row, and (3) `pipeline.py` silently reports success when DB is unavailable while `service.py` doesn't catch pipeline errors.

**Dependencies:** None (independent — migration and Python fixes)

**Files:**

- Create: `internal/platform/db/migrations/000032_fix_document_chunks_id_type.up.sql`
- Create: `internal/platform/db/migrations/000032_fix_document_chunks_id_type.down.sql`
- Modify: `ai-sidecar/src/rag/pipeline.py`
- Modify: `ai-sidecar/src/rag/service.py`
- Modify: `ai-sidecar/src/rag/retriever.py`
- Modify: `ai-sidecar/tests/test_rag.py`

**Key Decisions / Notes:**

- **Migration (000032):**
  - Drop FK constraint on `document_chunks.document_id`
  - `ALTER TABLE document_chunks ALTER COLUMN document_id TYPE TEXT`
  - Create cascade-replacement trigger:
    ```sql
    CREATE OR REPLACE FUNCTION delete_document_chunks_on_doc_delete()
    RETURNS trigger AS $$
    BEGIN
        DELETE FROM document_chunks WHERE document_id = OLD.id::text;
        RETURN OLD;
    END;
    $$ LANGUAGE plpgsql;

    CREATE TRIGGER trg_cascade_document_chunks
        AFTER DELETE ON documents
        FOR EACH ROW
        EXECUTE FUNCTION delete_document_chunks_on_doc_delete();
    ```
  - This preserves cascade behavior for document-backed chunks. Attachment-backed chunks (`"attachment:<uuid>"`) have no `documents` row, so the trigger doesn't apply — those are cleaned up by the Go server when the attachment is deleted.
  - Down migration: drop trigger + function, reverse to UUID (will fail if non-UUID values exist — acceptable for rollback before data is inserted)

- **Retriever fix — two-path retrieval model (`retriever.py`):**
  The current query (`INNER JOIN documents`) filters out attachment chunks. The fix: use `LEFT JOIN` and conditional filtering:
  ```sql
  SELECT dc.document_id, dc.chunk_index, dc.content,
         1 - (dc.embedding <=> $1::vector) AS score,
         COALESCE(d.filename, '') AS filename
  FROM document_chunks dc
  LEFT JOIN documents d ON d.id::text = dc.document_id
  WHERE (d.status = 'ready' OR d.id IS NULL)
  ```
  - When `workspace_id` is provided: add `AND d.workspace_id = $N::uuid` — this naturally excludes attachment chunks (no `d` row → `d.workspace_id IS NULL` → excluded). This is correct: attachments are per-conversation, not per-workspace.
  - When `workspace_id` is NOT provided (attachment retrieval path via Go's `attachment_rag.go:42`): the `OR d.id IS NULL` clause includes attachment chunks. Go-side filtering by `document_id` prefix then narrows to the relevant attachments.
  - `COALESCE(d.filename, '')` handles NULL filename for attachment chunks.
  - This satisfies both Truth 3 (attachment ingestion) and Truth 5 (retrieval returns attachment chunks).

- **Pipeline fix (`pipeline.py`):**
  - `_store_chunks()` currently returns silently when `self.db is None` (line 38-39). Change to raise `RuntimeError("Cannot store chunks: database connection not available")`
  - Remove the `if self.db is None` early return — DB is now required, so this state should never occur silently

- **Service error handling — keep gRPC transport-level errors (`service.py`):**
  - Do NOT catch pipeline exceptions in `service.py`. Let `RuntimeError` from `_store_chunks()` propagate as a gRPC `StatusCode.INTERNAL` error. This is the correct contract because the Go client (`rag_client.go:60-70`) returns `(ChunkCount, error)` and only checks `err != nil` — it ignores `resp.Status`. If we caught the error and returned `IngestDocumentResponse(status="error")` with nil gRPC error, the Go client would treat it as success.
  - Add a structured log before re-raising for observability:
    ```python
    async def IngestDocument(self, request, context):
        try:
            content = request.content.decode("utf-8", errors="replace")
            chunk_count = await self.pipeline.ingest(...)
            return rag_pb2.IngestDocumentResponse(...)
        except Exception:
            logger.exception("ingest_failed", document_id=request.document_id)
            raise  # let gRPC convert to StatusCode.INTERNAL
    ```
  - The Go client sees `err != nil` and returns the error to the caller. No Go changes needed for this path.

**Definition of Done:**

- [ ] Migration applies cleanly, changes `document_id` to TEXT, creates cascade trigger
- [ ] `pipeline.py` raises when DB is None, does not silently skip storage
- [ ] `service.py` `IngestDocument` lets pipeline errors propagate as gRPC INTERNAL errors (logs before re-raise)
- [ ] `retriever.py` uses LEFT JOIN — workspace queries exclude attachments, unscoped queries include them
- [ ] Retrieval works for both workspace documents (status-filtered) and attachment chunks (no documents row)
- [ ] All tests pass
- [ ] No diagnostics errors

**Verify:**

- `cd ai-sidecar && uv run pytest tests/test_rag.py -q`

---

### Task 3: ONNX Execution Provider Resolution

**Objective:** Create a module that resolves the user's `rag_onnx_provider` config value to the correct ONNX Runtime execution provider(s), with auto-detection of the best available backend.

**Dependencies:** Task 1 (config fields)

**Files:**

- Create: `ai-sidecar/src/embeddings/onnx_providers.py`
- Test: `ai-sidecar/tests/test_onnx_providers.py`

**Key Decisions / Notes:**

- Map user-facing names to ONNX RT provider strings:
  - `cpu` → `CPUExecutionProvider`
  - `cuda` → `CUDAExecutionProvider`
  - `coreml` → `CoreMLExecutionProvider`
  - `directml` → `DmlExecutionProvider`
  - `rocm` → `ROCMExecutionProvider`
  - `auto` → probe `onnxruntime.get_available_providers()`, return the first match from priority order: `CoreMLExecutionProvider` > `CUDAExecutionProvider` > `ROCMExecutionProvider` > `DmlExecutionProvider` > `CPUExecutionProvider`
- If explicit provider requested but not available, raise `RuntimeError` with clear message listing available providers
- If `auto` resolves to only `CPUExecutionProvider` on a machine that appears to have a GPU (check for CUDA/CoreML in platform info), log a warning: "Only CPU provider available. For hardware acceleration, install the appropriate package: `pip install onnxruntime-gpu` (NVIDIA) or `pip install onnxruntime-silicon` (Apple Silicon)."
- Return a single provider string (sentence-transformers `model_kwargs={"provider": ...}` takes a single string)
- Log which provider was selected and why (auto-detected vs explicit)

**Definition of Done:**

- [ ] `resolve_onnx_provider("auto")` returns the best available provider
- [ ] `resolve_onnx_provider("cuda")` returns `CUDAExecutionProvider` or raises if unavailable
- [ ] Each explicit name maps correctly
- [ ] All tests pass (mock `onnxruntime.get_available_providers()`)
- [ ] No diagnostics errors

**Verify:**

- `cd ai-sidecar && uv run pytest tests/test_onnx_providers.py -q`

---

### Task 4: LocalEmbeddingProvider ONNX Backend

**Objective:** Update `LocalEmbeddingProvider` to use sentence-transformers' ONNX backend by default, with explicit torch fallback mode.

**Dependencies:** Task 3 (ONNX provider resolution)

**Files:**

- Modify: `ai-sidecar/src/embeddings/local.py`
- Test: `ai-sidecar/tests/test_embeddings.py`

**Key Decisions / Notes:**

- Constructor signature changes: `__init__(self, model_name, backend="onnx", onnx_provider="auto")`
- When `backend="onnx"`:
  ```python
  provider = resolve_onnx_provider(onnx_provider)
  self._model = SentenceTransformer(model_name, backend="onnx", model_kwargs={"provider": provider})
  ```
- When `backend="torch"`: current behavior (no `backend` kwarg to ST)
- Do NOT silently fall back from ONNX to torch — if user requests ONNX and it fails, raise. Backend switching changes the vector space, so silent failover is dangerous.
- Wrap `SentenceTransformer(backend="onnx", ...)` in try/except. On failure, log the full exception and re-raise with context: `"ONNX backend initialization failed for model {model_name}. Set CHATPLATFORM_RAG_LOCAL_BACKEND=torch to use PyTorch fallback (requires reindex if switching from ONNX)."` Do NOT catch and auto-switch backends.
- `self._dimension` should be set from `self._model.get_sentence_embedding_dimension()` after load, not hardcoded
- Lazy loading pattern stays (load on first `embed()` call) — but log backend and provider on load

**Definition of Done:**

- [ ] `LocalEmbeddingProvider(backend="onnx")` loads model with ONNX backend
- [ ] `LocalEmbeddingProvider(backend="torch")` loads model with PyTorch backend
- [ ] `dimension` property returns correct value after model load
- [ ] `embed()` returns correct shape embeddings
- [ ] ONNX initialization failure raises clear error, does not fall back to torch
- [ ] All tests pass (mock `SentenceTransformer`)
- [ ] No diagnostics errors

**Verify:**

- `cd ai-sidecar && uv run pytest tests/test_embeddings.py -q`

---

### Task 5: Database Pool Initialization and Dimension Validation

**Objective:** Create asyncpg pool initialization with pgvector type registration and startup validation that the embedding provider's dimension matches the DB column dimension.

**Dependencies:** Task 1 (config fields)

**Files:**

- Create: `ai-sidecar/src/db.py`
- Test: `ai-sidecar/tests/test_db.py`

**Key Decisions / Notes:**

- `create_db_pool(database_url, min_size, max_size)` → asyncpg pool
  - After pool creation, register pgvector type on each connection via pool's `init` callback:
    ```python
    async def init_connection(conn):
        await register_vector(conn)
    pool = await asyncpg.create_pool(dsn=database_url, min_size=min, max_size=max, init=init_connection)
    ```
- `validate_embedding_dimension(pool, expected_dim)` → bool or raises
  - Query: `SELECT atttypmod FROM pg_attribute WHERE attrelid = 'document_chunks'::regclass AND attname = 'embedding'`
  - `atttypmod` for `vector(N)` encodes the dimension. Parse it to get the actual DB dimension.
  - If DB dimension != expected: raise `RuntimeError(f"Embedding dimension mismatch: provider produces {expected_dim}-dim vectors but DB column is vector({db_dim}). To fix: apply the dimension migration with the target dimension, then reindex all documents.")`
- `database_url` is **required** when `rag_embedding_provider` is set. If empty, the sidecar should refuse to start (not silently run without storage). Validation in server wiring, not in `db.py`.

**Definition of Done:**

- [ ] `create_db_pool()` returns a working asyncpg pool with pgvector registered
- [ ] `validate_embedding_dimension()` detects dimension mismatch and raises clear error
- [ ] `validate_embedding_dimension()` passes when dimensions match
- [ ] All tests pass (mock asyncpg)
- [ ] No diagnostics errors

**Verify:**

- `cd ai-sidecar && uv run pytest tests/test_db.py -q`

---

### Task 6: Server Wiring and Startup Orchestration

**Objective:** Replace the TODO placeholders in `server.py` with real initialization: create embedding provider from config, create DB pool, validate dimension, wire into pipeline/retriever/servicer, handle graceful shutdown.

**Dependencies:** Task 4 (LocalEmbeddingProvider), Task 5 (DB pool)

**Files:**

- Modify: `ai-sidecar/src/server.py`
- Create: `ai-sidecar/src/embeddings/factory.py`
- Modify: `ai-sidecar/src/embeddings/__init__.py`
- Test: `ai-sidecar/tests/test_server_init.py`

**Key Decisions / Notes:**

- `create_embedding_provider(config) -> EmbeddingProvider` factory function in `factory.py`:
  - `config.rag_embedding_provider == "local"` → `LocalEmbeddingProvider(config.rag_embedding_model, backend=config.rag_local_backend, onnx_provider=config.rag_onnx_provider)`
  - `config.rag_embedding_provider == "remote"` → `RemoteEmbeddingProvider(api_key=config.openai_api_key, model=config.rag_embedding_remote_model, base_url=config.rag_embedding_base_url or None)`
  - Invalid value → raise `ValueError`
- **Startup sequence in `serve()` — order matters, provider-dependent validation:**
  1. `config = load_config()`
  2. Validate `database_url` is set — refuse to start if empty: `"CHATPLATFORM_DATABASE_URL is required. The sidecar needs PostgreSQL with pgvector for vector storage."`
  3. `db_pool = await create_db_pool(config.database_url, config.rag_db_pool_min, config.rag_db_pool_max)`
  4. `embedding_provider = create_embedding_provider(config)` — constructs provider (no model load yet)
  5. **Provider-aware dimension validation:**
     - **Remote providers:** Dimension is known at construction (from `KNOWN_DIMENSIONS` or explicit config). Validate against DB BEFORE warmup embed — avoids billable API call if dimension mismatches.
       ```python
       await validate_embedding_dimension(db_pool, embedding_provider.dimension)
       await embedding_provider.embed(["warmup"])
       ```
     - **Local providers:** Dimension is only reliable AFTER model load (pre-load `_dimension = 384` is a default for the shipped model, not a guarantee for custom models). Load model FIRST, then validate.
       ```python
       await embedding_provider.embed(["warmup"])  # triggers download + ONNX export
       await validate_embedding_dimension(db_pool, embedding_provider.dimension)
       ```
     - This means a local custom model may download before discovering a dimension mismatch. That is acceptable — the alternative (guessing the dimension from the model name) is unreliable and would cause false startup failures. The model download is a one-time cost cached by sentence-transformers.
  6. Create pipeline, retriever, servicer (existing code, now with real values)
  7. Start gRPC server
  8. Set health to SERVING only after all init succeeds
- Graceful shutdown: close DB pool in finally block
- Update `__init__.py` exports for clean imports

**Definition of Done:**

- [ ] `server.py` has no TODO comments
- [ ] Sidecar starts with `rag_embedding_provider=local` and loads ONNX model
- [ ] Sidecar starts with `rag_embedding_provider=remote` and valid API key
- [ ] Sidecar refuses to start without `database_url`
- [ ] Remote: dimension validated BEFORE warmup embed (avoids billable API call on mismatch)
- [ ] Local: dimension validated AFTER model load (pre-load default unreliable for custom models)
- [ ] DB pool is closed on shutdown
- [ ] Health check reports SERVING only after successful init
- [ ] All tests pass
- [ ] No diagnostics errors

**Verify:**

- `cd ai-sidecar && uv run pytest tests/test_server_init.py -q`

---

### Task 7: RemoteEmbeddingProvider Dynamic Dimension

**Objective:** Update `RemoteEmbeddingProvider` to derive its dimension from the configured model name instead of hardcoding 1536.

**Dependencies:** None

**Files:**

- Modify: `ai-sidecar/src/embeddings/remote.py`
- Test: `ai-sidecar/tests/test_embeddings.py`

**Key Decisions / Notes:**

- Known OpenAI embedding model dimensions:
  - `text-embedding-3-small` → 1536
  - `text-embedding-3-large` → 3072
  - `text-embedding-ada-002` → 1536
- Add a `KNOWN_DIMENSIONS` dict mapping model names to dimensions
- If model is not in the dict, accept an optional `dimension` parameter (for vLLM/custom endpoints)
- If model is unknown and no explicit dimension: raise `ValueError("Unknown remote model '{model}'. Set dimension explicitly via config.")`
- Add `rag_embedding_remote_dimension: int = 0` config field — 0 means "derive from model name"
- This ensures startup dimension validation works correctly for both local and remote providers

**Definition of Done:**

- [ ] `RemoteEmbeddingProvider("text-embedding-3-small")` has `dimension == 1536`
- [ ] `RemoteEmbeddingProvider("text-embedding-3-large")` has `dimension == 3072`
- [ ] Unknown model without explicit dimension raises `ValueError`
- [ ] Unknown model with explicit dimension works
- [ ] All tests pass
- [ ] No diagnostics errors

**Verify:**

- `cd ai-sidecar && uv run pytest tests/test_embeddings.py -q`

---

### Task 8: Attachment Chunk Cleanup in Go

**Objective:** When an attachment is deleted, delete its corresponding document_chunks rows. Without this, attachment-sourced chunks become orphans since the FK cascade was replaced by a trigger that only fires on `documents` table deletes, not attachment deletes.

**Dependencies:** Task 2 (document_id is now TEXT)

**Files:**

- Modify: `internal/chat/attachment_store.go`
- Test: `internal/chat/attachment_store_test.go`

**Key Decisions / Notes:**

- `AttachmentStore.Delete()` must use a DB transaction to atomically delete both the attachment row and its RAG chunks. Current implementation is a single `Exec` (`attachment_store.go:109`). Wrap in a transaction:
  ```go
  func (s *AttachmentStore) Delete(ctx context.Context, id uuid.UUID) error {
      tx, err := s.pool.Begin(ctx)
      if err != nil {
          return fmt.Errorf("begin tx: %w", err)
      }
      defer tx.Rollback(ctx)

      // Delete RAG chunks first (child data)
      docID := "attachment:" + id.String()
      _, err = tx.Exec(ctx, "DELETE FROM document_chunks WHERE document_id = $1", docID)
      if err != nil {
          return fmt.Errorf("delete attachment chunks: %w", err)
      }

      // Delete the attachment row
      _, err = tx.Exec(ctx, "DELETE FROM message_attachments WHERE id = $1", id)
      if err != nil {
          return fmt.Errorf("delete attachment: %w", err)
      }

      return tx.Commit(ctx)
  }
  ```
- Both deletes succeed or both roll back — no orphan chunks possible
- This mirrors the `document_id` construction in `attachment_rag.go:24`: `"attachment:" + attachmentID.String()`
- The chunk DELETE is a no-op when the attachment was never ingested (no RAG chunks exist)
- Tests belong in `attachment_store_test.go` (not `attachment_handler_test.go`), because the transactional cleanup is store-layer behavior. The handler test's mock store can't verify that real SQL executed.

**Definition of Done:**

- [ ] `AttachmentStore.Delete()` wraps both deletes in a transaction
- [ ] Deleting an attachment also deletes its document_chunks rows atomically
- [ ] Delete is a no-op for chunks when attachment was never ingested
- [ ] Test in `attachment_store_test.go` verifies both rows are deleted
- [ ] All tests pass
- [ ] No diagnostics errors

**Verify:**

- `go test ./internal/chat/ -run TestAttachmentStore -v`

---

### Task 9: Operator Migration Template for Vector Dimension

**Objective:** Provide a migration that operators can apply when changing embedding providers (and thus vector dimensions). This is NOT auto-applied — it's a conscious operator action.

**Dependencies:** None (independent of Python tasks)

**Files:**

- Create: `internal/platform/db/migrations/000033_rag_change_embedding_dimension.up.sql`
- Create: `internal/platform/db/migrations/000033_rag_change_embedding_dimension.down.sql`

**Key Decisions / Notes:**

- **This migration ships with a default target dimension of 384** (local all-MiniLM-L6-v2). Operators deploying with local embeddings apply it. Operators deploying with remote (1536) skip it.
- Up migration:
  1. Comment block documenting: this is destructive, drops all embeddings, requires reindex
  2. Drop the HNSW index on embedding column (can't ALTER type with index)
  3. `TRUNCATE document_chunks` — existing embeddings are wrong dimension, must reindex
  4. `ALTER TABLE document_chunks ALTER COLUMN embedding TYPE vector(384)`
  5. Recreate HNSW index with same parameters (`m = 16, ef_construction = 64`)
  6. Update `documents` table: `UPDATE documents SET status = 'pending', chunk_count = 0` — mark all docs for reindex
  7. Comment: monitor reindex: `SELECT status, COUNT(*) FROM documents GROUP BY status`
- Down migration:
  1. Drop HNSW index
  2. TRUNCATE document_chunks
  3. ALTER back to `vector(1536)`
  4. Recreate HNSW index
  5. Reset document status

**Definition of Done:**

- [ ] Migration SQL is valid and applies cleanly on a fresh database (after 000032)
- [ ] Down migration reverses the change
- [ ] Migration file includes recovery procedure comment block
- [ ] No diagnostics errors

**Verify:**

- Review SQL syntax manually; migration runs as part of Go server startup when applied

---

### Task 10: Integration Tests

**Objective:** Add integration tests that verify the full startup flow and embedding pipeline with mocked external dependencies.

**Dependencies:** Task 6 (server wiring)

**Files:**

- Create: `ai-sidecar/tests/test_integration.py`
- Modify: `ai-sidecar/tests/test_rag.py` (add embedding provider mock tests)

**Key Decisions / Notes:**

- Test `create_embedding_provider()` factory with various config combinations
- Test startup sequence with mocked asyncpg pool and mocked SentenceTransformer
- Test dimension validation: matching (passes), mismatching (raises)
- Test ingestion fails when DB pool is None (not silently succeeds)
- Test ingestion with string document_id (like `"attachment:<uuid>"`) works
- Test the full pipeline flow: `ingest()` → chunks created → `embed()` called → stored
- Test the full retrieval flow: `retrieve()` → query embedded → pgvector search → results returned
- All external deps mocked: SentenceTransformer, asyncpg, OpenAI client, onnxruntime
- Use `@pytest.mark.unit` for mocked tests

**Definition of Done:**

- [ ] Factory tests cover local/onnx, local/torch, remote, invalid config
- [ ] Dimension validation tests cover match and mismatch
- [ ] Pipeline flow test verifies chunk → embed → store sequence
- [ ] Pipeline test verifies error when DB is None
- [ ] Retrieval flow test verifies embed query → search → return with string document_id
- [ ] All tests pass
- [ ] No diagnostics errors
- [ ] Coverage ≥ 80% for new code

**Verify:**

- `cd ai-sidecar && uv run pytest tests/ -q --cov=src --cov-fail-under=80`

## Open Questions

None — all design decisions resolved in user clarification and review feedback.

### Deferred Ideas

- **Multiple embedding spaces:** If different workspaces need different models, add an `embedding_space` concept with per-space vector columns. Not needed for v1 — one deployment, one model.
- **Quantized ONNX models:** sentence-transformers supports `export_dynamic_quantized_onnx_model()` for INT8 quantization. Could reduce model size 4x with ~1% quality loss. Add as a "quality profile" later.
- **Batch size configuration:** For large document ingestion, configurable batch sizes for `embed()` calls could improve throughput. Currently processes all chunks at once.
- **Model pre-download:** A CLI command or init container to download and export the ONNX model before first request, avoiding cold-start latency.
- **Attachment document registration:** Currently attachments bypass the `documents` table entirely — `attachment_rag.go` sends `"attachment:<uuid>"` as `document_id` but never creates a row in `documents`. The retriever's LEFT JOIN handles this, but a cleaner design would register attachment-sourced documents in the `documents` table. Task 8 handles chunk cleanup; full registration is a future improvement.
