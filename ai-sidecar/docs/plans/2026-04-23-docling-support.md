# Full Docling Support Implementation Plan

Created: 2026-04-23
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 3
Worktree: No
Type: Feature

## Summary

**Goal:** Replace the ai-sidecar's basic docling usage (unused `parse_document()` in `ingest.py` — never called from service.py or pipeline.py) with a fully integrated pipeline: docling parsing returns `DoclingDocument` objects, `HybridChunker` produces structure-aware chunks with metadata (headings, doc_items), metadata is stored in the existing JSONB column, and retrieval supports metadata filtering via updated proto messages. Add a `GetIngestionStatus` RPC for progress tracking on large documents.

**Architecture:** The pipeline owns the full flow: raw bytes → `parse_document()` returns `DoclingDocument` → `HybridChunker` produces `DocChunk` objects with `DocMeta` (headings, origin, doc_items) → embeddings → pgvector storage with metadata JSONB. The gRPC service passes bytes directly to the pipeline without pre-processing. Proto changes add metadata to `RetrievedChunk` and `metadata_filter` to `RetrieveRequest`, plus a new `GetIngestionStatus` RPC.

**Tech Stack:** Python 3.11+, docling 2.x, docling-core[chunking] (HybridChunker + semchunk), sentence-transformers, gRPC/protobuf, pgvector, asyncpg

## Scope

### In Scope

- Wire `parse_document()` into pipeline (`parse_document()` in ingest.py is never called — service.py decodes bytes to string and passes directly to pipeline, which calls `chunk_text()` in chunker.py)
- Replace word-based chunking with `HybridChunker` from docling-core
- Pass `DoclingDocument` through pipeline instead of markdown strings
- Store chunk metadata (headings, doc_items summary) in existing `metadata JSONB` column
- Add docling pipeline configuration (OCR, table mode, chunking strategy) to `SidecarConfig`
- Add MIME-type validation with supported formats registry
- Update proto: metadata in `RetrievedChunk`, `metadata_filter` in `RetrieveRequest`
- Add metadata-filtered retrieval to `Retriever`
- Add `GetIngestionStatus` RPC for progress polling
- Regenerate Python proto bindings
- Add `docling-core[chunking]` to dependencies

### Out of Scope

- Go client changes (rag_client.go, attachment_rag.go) — proto changes are backward-compatible
- Go proto regeneration — tracked separately
- Frontend document upload UI changes
- Re-indexing existing documents (operator migration, documented but not automated)
- VLM/ASR pipelines (advanced docling features)

## Approach

**Chosen:** Integrate into pipeline — pipeline owns parse → chunk → embed → store flow

**Why:** Clean layering. The gRPC service stays thin (request validation + delegation), and the pipeline is the single owner of the document processing flow. The `DoclingDocument` object flows naturally from `parse_document()` through `HybridChunker.chunk()`, avoiding serialization/deserialization between steps.

**Alternatives considered:**
- *Integrate into service.py* — Rejected: mixes gRPC concerns with parsing logic, harder to test
- *Separate microservice for parsing* — Rejected: over-engineering for current scale, adds network hop

## Context for Implementer

> Write for an implementer who has never seen the codebase.

- **Patterns to follow:**
  - Embedding providers: `src/embeddings/base.py` (abstract base), `src/embeddings/factory.py` (config-driven factory pattern) — use same pattern for chunker selection
  - Config: `src/config.py` uses `pydantic-settings` with `CHATPLATFORM_` env prefix
  - Error handling: `structlog` with structured key-value logging throughout

- **Conventions:**
  - All files use `structlog.get_logger()` at module level
  - Async throughout — pipeline methods are `async def`
  - Tests use `pytest` with `@pytest.mark.unit` / `@pytest.mark.integration` markers

- **Key files:**
  - `src/rag/ingest.py` — document parsing (`parse_document()` is dead code — never called. Service.py decodes bytes to string and passes directly to pipeline, which calls `chunk_text()`. The pipeline and chunker are live code.)
  - `src/rag/chunker.py` — naive word-based chunker (being replaced)
  - `src/rag/pipeline.py` — orchestrator: chunk → embed → store
  - `src/rag/service.py` — gRPC servicer, delegates to pipeline
  - `src/rag/retriever.py` — pgvector cosine similarity search
  - `src/config.py` — pydantic-settings config with `CHATPLATFORM_` prefix
  - `src/db.py` — asyncpg pool with pgvector registration
  - `proto/chatplatform/rag/v1/rag.proto` — gRPC service definition

- **Gotchas:**
  - `service.py:26` currently does `request.content.decode("utf-8")` — this must be replaced with raw bytes passed to pipeline
  - `pipeline.py:15` takes `content: str` — must change to accept bytes + filename + mime_type
  - `document_chunks.metadata JSONB` column already exists (migration 000010) but is never populated
  - `HybridChunker` requires `docling-core[chunking]` extra which pulls in `semchunk` and `transformers`
  - `HybridChunker` accepts a `tokenizer` param — for local embeddings, the embedding model name (e.g., `all-MiniLM-L6-v2`) is a valid HuggingFace tokenizer. For remote embeddings (OpenAI IDs like `text-embedding-3-small`), those are NOT valid HuggingFace tokenizer identifiers. A separate `rag_chunker_tokenizer` config field solves this (defaults to `rag_embedding_model`, overridable for remote providers).
  - Docling needs a temp file for conversion (`DocumentConverter` takes file paths, not bytes)
  - Go server already runs ingestion async (handler.go:125-136 goroutine) — the GetIngestionStatus RPC complements this

- **Domain context:**
  - Two ingestion paths: workspace documents (via `documents/handler.go` POST /documents) and chat attachments (via `attachment_rag.go` with `attachment:<uuid>` prefix)
  - Both send raw bytes + mime_type to `IngestDocument` RPC — the sidecar must handle parsing for all document types
  - `document_chunks.document_id` is TEXT not UUID (migration 000032) to support the `attachment:` prefix pattern

## Runtime Environment

- **Start command:** `uv run python -m src.server` (from ai-sidecar/)
- **Port:** 50052 (configurable via `CHATPLATFORM_SIDECAR_PORT`)
- **Health check:** gRPC health service on same port, service name `chatplatform.rag.v1.RAGService`
- **Requires:** PostgreSQL with pgvector extension, `CHATPLATFORM_DATABASE_URL` env var

## Assumptions

- `docling-core[chunking]` is compatible with current `docling>=2.0.0` — supported by docling-core being a transitive dependency of docling — Tasks 1, 2 depend on this
- `HybridChunker` produces `DocChunk` objects with `.text` and `.meta` (DocMeta with headings, doc_items) — supported by reading the installed source at `.venv/lib/python3.13/site-packages/docling_core/transforms/chunker/` — Tasks 2, 3 depend on this
- `DocumentConverter().convert()` returns a result with `.document` as a `DoclingDocument` — supported by existing `ingest.py:41-42` — Task 1 depends on this
- Proto changes are backward-compatible (new optional fields, new RPC) — Go server continues to work without regeneration — Tasks 5, 7 depend on this
- The existing `metadata JSONB` column in `document_chunks` can store arbitrary JSON without schema migration — supported by migration 000010 line 26 — Task 3 depends on this

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| `HybridChunker` tokenizer mismatch with remote embeddings | Medium | Medium | Dedicated `rag_chunker_tokenizer` config (defaults to local embedding model name, overridable for remote providers that use non-HF IDs like `text-embedding-3-small`) |
| Large PDFs OOM during docling conversion | Low | High | Add configurable max file size in SidecarConfig, log document sizes |
| `docling-core[chunking]` pulls heavy transitive deps | Medium | Low | Already have `sentence-transformers` + `transformers` in deps; `semchunk` is lightweight |
| Proto changes break Go compilation | Low | High | New fields are optional, new RPC is additive — Go server compiles without regeneration |
| `DocumentConverter.convert()` is synchronous/CPU-bound | Medium | High | Wrap in `asyncio.to_thread()` to avoid blocking the async event loop during PDF parsing |
| Metadata JSONB containment queries without GIN index cause sequential scans | High | High | Add GIN index on `document_chunks.metadata` column (new migration 000034) |

## Goal Verification

### Truths

1. A PDF document ingested via `IngestDocument` RPC produces chunks with populated metadata JSONB (`heading`, `headings_path`, `origin_filename`, `origin_mimetype`, `doc_item_label` — all scalar strings)
2. The chunker respects document structure — a PDF with 3 sections produces chunks aligned to section boundaries, not arbitrary word splits
3. Unsupported MIME types are rejected with a clear error message
4. Retrieval with `metadata_filter` returns only chunks matching the filter criteria
5. `GetIngestionStatus` returns current processing state for workspace document IDs; returns `NOT_FOUND` for attachment IDs and unknown IDs
6. Configuration changes (OCR enabled, chunking strategy) are picked up from environment variables with `CHATPLATFORM_` prefix

### Artifacts

1. `src/rag/ingest.py` — docling parsing with MIME validation, format registry, async conversion
2. `src/rag/chunker.py` — HybridChunker integration replacing word-based chunking
3. `src/embeddings/base.py`, `local.py`, `remote.py` — `model_name` property for tokenizer alignment
4. `src/rag/pipeline.py` — accepts bytes, orchestrates parse → chunk → embed → store with metadata
5. `src/config.py` — docling config options (OCR, table mode, chunking strategy, max file size)
6. `proto/chatplatform/rag/v1/rag.proto` — updated with metadata fields and GetIngestionStatus RPC
7. `internal/platform/db/migrations/000034_*` — GIN index on metadata JSONB column
8. `src/rag/retriever.py` — metadata-filtered retrieval
9. `src/rag/service.py` — updated to pass bytes to pipeline, implements GetIngestionStatus

## Progress Tracking

- [x] Task 1: Docling parsing integration + MIME validation
- [x] Task 2: HybridChunker integration + model_name property
- [x] Task 3: Pipeline restructuring (bytes → DoclingDocument → chunks with metadata)
- [x] Task 4: Configuration expansion
- [x] Task 5: Proto updates + metadata-filtered retrieval + GetIngestionStatus
- [x] Task 6: gRPC service wiring + existing test updates

**Total Tasks:** 6 | **Completed:** 6 | **Remaining:** 0

## Implementation Tasks

### Task 1: Docling Parsing Integration + MIME Validation

**Objective:** Rewrite `ingest.py` to return `DoclingDocument` objects instead of plain text strings. Add a supported formats registry with MIME-type validation so unsupported formats are rejected early with clear errors.

**Dependencies:** None

**Files:**

- Modify: `src/rag/ingest.py`
- Create: `tests/test_ingest.py`

**Key Decisions / Notes:**

- `parse_document()` signature changes: `(content: bytes, filename: str, mime_type: str) -> DoclingDocument`
- For plain text/markdown, create a minimal `DoclingDocument` manually (docling's `DoclingDocument` class supports programmatic construction)
- Build a `SUPPORTED_FORMATS` dict mapping MIME types to docling `InputFormat` values (reference: docling's `FormatToExtensions` in `datamodel/base_models.py`)
- Reject unsupported MIME types by raising `ValueError` with a message listing supported formats
- Keep temp file pattern from existing code — docling `DocumentConverter` requires file paths
- Import `DocumentConverter` lazily (inside function) to keep the import-time cost low — match existing pattern at `ingest.py:32`
- **Conversion failure handling — two-tier strategy:**
  - **Textual MIME types** (`text/*`, `application/json`, `text/csv`, `text/markdown`): On conversion failure, create a minimal `DoclingDocument` from raw text fallback (`content.decode("utf-8", errors="replace")`). Graceful degradation — the content is still meaningful as text. Log at `warning` level.
  - **Binary MIME types** (`application/pdf`, `application/vnd.openxmlformats-*`, images, etc.): On conversion failure, **raise an exception** (surface as gRPC error). Decoding corrupted binary as UTF-8 produces garbage text and false-positive ingestion success. Log at `error` level with filename and MIME type.
- **Async safety:** Wrap `DocumentConverter.convert()` in `asyncio.to_thread()` since it's CPU-bound and synchronous — prevents blocking the event loop during large PDF processing. The `parse_document()` function becomes `async def`.
- **Temp file handling:** Use `tempfile.NamedTemporaryFile` with `delete=True` — acceptable for containerized deployment. The file contains user-uploaded content but lives only for the duration of conversion.

**Definition of Done:**

- [ ] `parse_document()` returns a `DoclingDocument` for PDF, DOCX, HTML, PPTX, XLSX, CSV, image, markdown, plain text
- [ ] `parse_document()` raises `ValueError` for unsupported MIME types (e.g., `application/zip`)
- [ ] Plain text and markdown inputs produce a valid `DoclingDocument` (not raw string)
- [ ] Conversion failures for **textual** MIME types produce a valid `DoclingDocument` from fallback text extraction
- [ ] Conversion failures for **binary** MIME types (PDF, DOCX, PPTX, etc.) raise an exception (no garbage-text fallback)
- [ ] `DocumentConverter.convert()` runs in a thread pool via `asyncio.to_thread()` (non-blocking)
- [ ] All tests pass, no diagnostics errors

**Verify:**

- `cd ai-sidecar && uv run pytest tests/test_ingest.py -q`

---

### Task 2: HybridChunker Integration

**Objective:** Replace the naive word-based `chunk_text()` in `chunker.py` with docling's `HybridChunker`. The chunker accepts a `DoclingDocument` and produces chunks with structural metadata (headings, doc_items).

**Dependencies:** Task 1

**Files:**

- Modify: `src/rag/chunker.py`
- Modify: `pyproject.toml` (add `docling-core[chunking]` dependency)
- Modify: `src/embeddings/base.py` (add abstract `model_name` property)
- Modify: `src/embeddings/local.py` (expose `_model_name` as `model_name` property)
- Modify: `src/embeddings/remote.py` (expose `_model` as `model_name` property)
- Create: `tests/test_chunker.py`

**Key Decisions / Notes:**

- Keep the existing `Chunk` dataclass as the internal representation but populate its `metadata` field from `DocChunk.meta`
- `HybridChunker` takes `tokenizer` param — this must be a valid HuggingFace tokenizer identifier. For local embedding models (e.g., `all-MiniLM-L6-v2`), the model name IS a valid tokenizer. For remote providers (e.g., OpenAI's `text-embedding-3-small`), the model ID is NOT a valid HF tokenizer. Solution: `chunk_document()` accepts a `tokenizer_name: str` param, and the pipeline passes `config.rag_chunker_tokenizer` (added in Task 4), which defaults to `config.rag_embedding_model`.
- **model_name property:** Still add `model_name: str` abstract property to `EmbeddingProvider` base class here (useful for logging/diagnostics), but the chunker tokenizer comes from config, not the embedding provider. `LocalEmbeddingProvider` exposes `self._model_name`, `RemoteEmbeddingProvider` exposes `self._model`.
- Add a `chunk_document(doc: DoclingDocument, tokenizer_name: str, max_tokens: int = 512) -> list[Chunk]` function
- Keep `chunk_text()` as a fallback for raw text (renamed to `chunk_text_fallback()`)
- **Metadata schema (shared across storage, proto, and filtering):** Extract from `DocChunk.meta` into a **flat scalar-only dict** that round-trips cleanly through `map<string, string>` proto transport and supports `@>` JSONB containment filtering:
  ```json
  {
    "heading": "Introduction",
    "headings_path": "Chapter 1 > Introduction > Background",
    "origin_filename": "report.pdf",
    "origin_mimetype": "application/pdf",
    "doc_item_label": "text"
  }
  ```
  - `heading`: the **closest/primary** heading from `DocMeta.headings[-1]` (last = most specific). Scalar string, not a list.
  - `headings_path`: full heading hierarchy joined with ` > ` separator. Useful for display context.
  - `origin_filename` / `origin_mimetype`: from `DocMeta.origin` if present.
  - `doc_item_label`: primary doc item type label (e.g., `"text"`, `"table"`, `"picture"`). Scalar, not a list.
  - **No lists or nested objects** — all values are strings. This schema is the single source of truth shared by DB JSONB, proto `map<string, string>`, and `@>` containment filtering.
- `HybridChunker` is a Pydantic model — instantiate once per call, not globally (it's lightweight)

**Definition of Done:**

- [ ] `chunk_document()` produces chunks with populated metadata (headings, origin)
- [ ] Chunks respect document structure (sections, tables, paragraphs)
- [ ] Token count per chunk roughly aligns with `max_tokens` parameter
- [ ] `chunk_text_fallback()` still works for raw text
- [ ] `docling-core[chunking]` added to pyproject.toml dependencies
- [ ] All tests pass, no diagnostics errors

**Verify:**

- `cd ai-sidecar && uv run pytest tests/test_chunker.py -q`

---

### Task 3: Pipeline Restructuring

**Objective:** Restructure `RAGPipeline.ingest()` to accept raw bytes instead of pre-parsed text. The pipeline orchestrates: parse (via `ingest.py`) → chunk (via `chunker.py` with `HybridChunker`) → embed → store with metadata.

**Dependencies:** Task 1, Task 2

**Files:**

- Modify: `src/rag/pipeline.py`
- Create: `tests/test_pipeline.py`

**Key Decisions / Notes:**

- Change `ingest()` signature: `(document_id: str, content: bytes, filename: str, mime_type: str) -> int`
- Pipeline calls `parse_document(content, filename, mime_type)` → gets `DoclingDocument`
- Pipeline calls `chunk_document(docling_doc, tokenizer_name, max_tokens)` → gets `list[Chunk]` with metadata
- `_store_chunks()` writes `chunk.metadata` (flat scalar dict from Task 2's schema) to the `metadata` JSONB column: `INSERT INTO document_chunks (..., metadata) VALUES (..., $6::jsonb)`. All values are strings — no lists or nested objects.
- Pass tokenizer name to chunker — pipeline gets this from `config.rag_chunker_tokenizer` (added in Task 4), NOT from the embedding provider's model name (which may be a non-HF identifier like `text-embedding-3-small` for remote providers)

**Definition of Done:**

- [ ] `pipeline.ingest()` accepts bytes, filename, mime_type (not pre-parsed text)
- [ ] Chunks stored in DB have non-null metadata JSONB with headings and origin
- [ ] End-to-end flow: bytes → DoclingDocument → HybridChunker → embeddings → pgvector
- [ ] All tests pass, no diagnostics errors

**Verify:**

- `cd ai-sidecar && uv run pytest tests/test_pipeline.py -q`

---

### Task 4: Configuration Expansion

**Objective:** Add docling pipeline configuration options to `SidecarConfig` so operators can tune OCR, table extraction, chunking strategy, and file size limits via environment variables.

**Dependencies:** None (can be done in parallel with Tasks 1-3)

**Files:**

- Modify: `src/config.py`
- Create: `tests/test_config.py`

**Key Decisions / Notes:**

- New config fields (all with `CHATPLATFORM_` prefix):
  - `rag_docling_ocr_enabled: bool = False` — enable OCR for scanned PDFs/images
  - `rag_docling_table_mode: str = "fast"` — table structure recognition: `fast` or `accurate`
  - `rag_chunking_strategy: str = "hybrid"` — chunking strategy: `hybrid`, `hierarchical`, or `word`
  - `rag_chunk_max_tokens: int = 512` — max tokens per chunk
  - `rag_chunk_overlap: int = 50` — overlap tokens for word-based fallback chunker
  - `rag_max_file_size_mb: int = 100` — max file size in MB for ingestion
  - `rag_chunker_tokenizer: str = ""` — HuggingFace tokenizer for HybridChunker. Defaults to `rag_embedding_model` when empty. Must be set explicitly when using remote embedding providers (OpenAI model IDs like `text-embedding-3-small` are not valid HF tokenizer identifiers).
- These get consumed by `pipeline.py` (chunking config) and `ingest.py` (docling pipeline config)
- Validate `rag_chunking_strategy` against allowed values in a pydantic validator

**Definition of Done:**

- [ ] All new config fields load from env vars with `CHATPLATFORM_` prefix
- [ ] Invalid `rag_chunking_strategy` raises validation error
- [ ] Default values are sensible for development (OCR off, fast tables, hybrid chunking)
- [ ] All tests pass, no diagnostics errors

**Verify:**

- `cd ai-sidecar && uv run pytest tests/test_config.py -q`

---

### Task 5: Proto Updates + Metadata-Filtered Retrieval + GetIngestionStatus

**Objective:** Update the proto definition with all changes in a single pass: chunk metadata in retrieval, metadata-based filtering, and GetIngestionStatus RPC. Update retriever for filtering. Add GIN index on metadata column. Regenerate Python proto bindings once.

**Dependencies:** Task 3 (metadata must be stored before it can be retrieved)

**Files:**

- Modify: `proto/chatplatform/rag/v1/rag.proto`
- Modify: `src/rag/retriever.py`
- Modify: `src/rag/service.py` (implement GetIngestionStatus)
- Create: `internal/platform/db/migrations/000034_add_document_chunks_metadata_gin_index.up.sql`
- Create: `internal/platform/db/migrations/000034_add_document_chunks_metadata_gin_index.down.sql`
- Regenerate: `ai-sidecar/proto/chatplatform/rag/v1/rag_pb2.py`, `rag_pb2_grpc.py`, `rag_pb2.pyi`
- Create: `tests/test_retriever.py`

**Key Decisions / Notes:**

- Proto changes (all additive/optional — backward compatible):
  - `RetrievedChunk`: add `map<string, string> metadata = 6;`
  - `RetrieveRequest`: add `map<string, string> metadata_filter = 5;` (e.g., `{"heading": "Introduction"}`)
  - New RPC + messages:
    ```protobuf
    rpc GetIngestionStatus(GetIngestionStatusRequest) returns (GetIngestionStatusResponse);

    message GetIngestionStatusRequest {
      string document_id = 1;
    }

    message GetIngestionStatusResponse {
      string document_id = 1;
      string status = 2;        // queued, processing, ready, failed, unavailable (matches DB enum after migrations 000029+000030)
      int32 chunk_count = 3;
    }
    ```
  - **Status vocabulary matches current DB enum:** `queued` (not `pending`), `processing`, `ready`, `failed` (not `error`), `unavailable`. Migrations 000029+000030 added these values and migrated existing rows.
  - **No `error_message` field** — the `documents` table has no error text column (`status` + `chunk_count` only in `internal/documents/store.go`). Adding error persistence is out of scope. If error details are needed later, add an `error_text` column to `documents` and a corresponding proto field.
- **GIN index migration** (000034): `CREATE INDEX idx_document_chunks_metadata ON document_chunks USING gin (metadata jsonb_path_ops);` — required for `@>` containment queries to avoid sequential scans. Down migration: `DROP INDEX IF EXISTS idx_document_chunks_metadata;`
- **Metadata contract is flat scalars end-to-end:** DB JSONB stores `{"heading": "...", "headings_path": "...", ...}` (all string values). Proto `map<string, string>` maps 1:1 to the DB JSONB — no lossy conversion. Filter `{"heading": "Introduction"}` maps directly to `@>` containment on the flat JSONB.
- Retriever: when `metadata_filter` is provided, add `AND metadata @> $N::jsonb` to the SQL WHERE clause. This works correctly because both the stored JSONB and the filter are flat scalar dicts.
- Retriever: read `metadata` JSONB from DB row, convert to `dict[str, str]`, populate proto `metadata` field directly.
- **GetIngestionStatus:** Scoped to **workspace documents only** — these have persisted status in the `documents` table (`queued`, `processing`, `ready`, `failed`, `unavailable` — per migrations 000029+000030). For attachment documents (`attachment:*` prefix), return gRPC `NOT_FOUND` — attachments are ingested synchronously by the Go server and don't persist processing/error state, so inferring status from `document_chunks` count cannot distinguish "processing", "failed", and "not found". Unknown document IDs also return gRPC `NOT_FOUND`.
- Regenerate Python proto: `uv run python -m grpc_tools.protoc -I../../proto --python_out=. --grpc_python_out=. --pyi_out=. chatplatform/rag/v1/rag.proto` (from `ai-sidecar/proto/`)
- Do NOT regenerate Go proto — that's out of scope

**Definition of Done:**

- [ ] Proto has `metadata` on `RetrievedChunk`, `metadata_filter` on `RetrieveRequest`, and `GetIngestionStatus` RPC
- [ ] Python proto bindings regenerated and import cleanly
- [ ] GIN index migration 000034 created (up + down)
- [ ] Retriever applies JSONB containment filter when `metadata_filter` is provided
- [ ] Retriever returns chunk metadata in response
- [ ] Retrieval without `metadata_filter` works identically to before (backward compatible)
- [ ] `GetIngestionStatus` returns status for workspace documents (from `documents` table)
- [ ] `GetIngestionStatus` returns gRPC `NOT_FOUND` for attachment document IDs (`attachment:*` prefix) — attachments don't persist ingestion state
- [ ] Unknown document IDs return gRPC `NOT_FOUND`
- [ ] All tests pass, no diagnostics errors

**Verify:**

- `cd ai-sidecar && uv run pytest tests/test_retriever.py -q`
- `cd ai-sidecar && uv run pytest tests/ -q -k "ingestion_status"`

---

### Task 6: gRPC Service Wiring

**Objective:** Update `service.py` to pass raw bytes to the pipeline (instead of UTF-8 decoding), wire up config for docling options, and register `GetIngestionStatus`. Update `server.py` to pass config to pipeline.

**Dependencies:** Task 3, Task 4, Task 5

**Files:**

- Modify: `src/rag/service.py`
- Modify: `src/server.py`
- Modify: `src/rag/pipeline.py` (accept config for docling options)
- Modify: `tests/test_service.py` (update existing tests for new signatures)
- Modify: `tests/test_rag.py` (update existing tests for new pipeline interface)

**Key Decisions / Notes:**

- `service.py:IngestDocument` changes from:
  ```python
  content = request.content.decode("utf-8", errors="replace")
  await self.pipeline.ingest(document_id=..., content=content, filename=...)
  ```
  to:
  ```python
  await self.pipeline.ingest(document_id=..., content=request.content, filename=..., mime_type=request.mime_type)
  ```
- `RAGPipeline.__init__` takes config object for chunking/docling settings
- `server.py` passes config to `RAGPipeline` constructor
- Wire `GetIngestionStatus` servicer method — needs DB pool access (already available via pipeline.db)
- File size validation: check `len(request.content)` against `config.rag_max_file_size_mb` in service before calling pipeline
- **Existing tests:** `tests/test_service.py` and `tests/test_rag.py` will break due to changed signatures — update mocks and assertions

**Definition of Done:**

- [ ] `IngestDocument` passes raw bytes to pipeline (no UTF-8 decode in service)
- [ ] MIME type is forwarded from request to pipeline
- [ ] File size exceeding `rag_max_file_size_mb` returns `INVALID_ARGUMENT` gRPC error
- [ ] Config for docling options flows from env → config → pipeline
- [ ] `GetIngestionStatus` is registered and functional
- [ ] Full end-to-end: upload → parse → chunk → embed → store → retrieve with metadata
- [ ] All tests pass: `cd ai-sidecar && uv run pytest tests/ -q`

**Verify:**

- `cd ai-sidecar && uv run pytest tests/ -q`

---

## Open Questions

1. Should we add a re-indexing CLI command or script for existing documents after upgrading? (deferred — operator docs sufficient for now)
2. Should `HybridChunker` tokenizer be cached globally or instantiated per-call? (start per-call, optimize later if profiling shows overhead)

## Deferred Ideas

- **VLM pipeline** — use docling's VLM pipeline for image-heavy documents (requires GPU)
- **ASR pipeline** — audio/video transcription support via docling's ASR pipeline
- **Re-ranking** — add a re-ranker step between retrieval and response (OpenRAG uses this)
- **Bulk re-indexing** — CLI tool to re-ingest all documents after embedding model or chunking strategy change
- **Streaming ingestion** — convert `IngestDocument` to server-streaming for real-time progress (current status-polling approach is sufficient)
