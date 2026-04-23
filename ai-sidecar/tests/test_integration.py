"""Integration tests for RAG sidecar startup and pipeline flow."""

import pytest
from unittest.mock import AsyncMock, MagicMock, patch

from src.config import SidecarConfig
from src.embeddings.factory import create_embedding_provider
from src.db import validate_embedding_dimension
from src.rag.pipeline import RAGPipeline
from src.rag.retriever import Retriever
from src.rag.chunker import Chunk


@pytest.mark.unit
def test_factory_local_onnx():
    """Factory should create local ONNX provider."""
    config = SidecarConfig(
        rag_embedding_provider="local",
        rag_local_backend="onnx",
        rag_onnx_provider="cpu",
        rag_embedding_model="all-MiniLM-L6-v2",
    )

    provider = create_embedding_provider(config)

    assert provider._backend == "onnx"
    assert provider._onnx_provider == "cpu"


@pytest.mark.unit
def test_factory_local_torch():
    """Factory should create local torch provider."""
    config = SidecarConfig(
        rag_embedding_provider="local",
        rag_local_backend="torch",
        rag_embedding_model="all-MiniLM-L6-v2",
    )

    provider = create_embedding_provider(config)

    assert provider._backend == "torch"


@pytest.mark.unit
def test_factory_remote():
    """Factory should create remote provider."""
    config = SidecarConfig(
        rag_embedding_provider="remote",
        openai_api_key="sk-test",
        rag_embedding_remote_model="text-embedding-3-small",
    )

    provider = create_embedding_provider(config)

    assert provider._model == "text-embedding-3-small"
    assert provider.dimension == 1536


@pytest.mark.unit
def test_factory_invalid_provider():
    """Factory should raise ValueError for invalid provider."""
    config = SidecarConfig(rag_embedding_provider="invalid")

    with pytest.raises(ValueError, match="Invalid.*invalid"):
        create_embedding_provider(config)


@pytest.mark.unit
@pytest.mark.asyncio
async def test_dimension_validation_match():
    """Validation should pass when dimensions match."""
    mock_conn = AsyncMock()
    mock_conn.fetchval.return_value = 384  # pgvector stores dimension directly

    mock_pool = MagicMock()
    mock_acquire = MagicMock()
    mock_acquire.__aenter__ = AsyncMock(return_value=mock_conn)
    mock_acquire.__aexit__ = AsyncMock(return_value=None)
    mock_pool.acquire = MagicMock(return_value=mock_acquire)

    # Should not raise
    await validate_embedding_dimension(mock_pool, expected_dim=384)


@pytest.mark.unit
@pytest.mark.asyncio
async def test_dimension_validation_mismatch():
    """Validation should raise on mismatch."""
    mock_conn = AsyncMock()
    mock_conn.fetchval.return_value = 1536  # pgvector stores dimension directly

    mock_pool = MagicMock()
    mock_acquire = MagicMock()
    mock_acquire.__aenter__ = AsyncMock(return_value=mock_conn)
    mock_acquire.__aexit__ = AsyncMock(return_value=None)
    mock_pool.acquire = MagicMock(return_value=mock_acquire)

    with pytest.raises(RuntimeError, match="dimension mismatch.*384.*1536"):
        await validate_embedding_dimension(mock_pool, expected_dim=384)


@pytest.mark.unit
@pytest.mark.asyncio
async def test_pipeline_ingest_flow():
    """Pipeline should chunk, embed, and store in sequence."""
    mock_embedding = AsyncMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.1] * 384, [0.2] * 384])

    # Mock DB connection and pool
    mock_conn = AsyncMock()
    mock_conn.execute = AsyncMock(return_value=None)

    mock_pool = MagicMock()
    mock_acquire = MagicMock()
    mock_acquire.__aenter__ = AsyncMock(return_value=mock_conn)
    mock_acquire.__aexit__ = AsyncMock(return_value=None)
    mock_pool.acquire = MagicMock(return_value=mock_acquire)

    config = SidecarConfig()
    pipeline = RAGPipeline(
        embedding_provider=mock_embedding, db_pool=mock_pool, config=config
    )

    mock_doc = MagicMock()
    mock_chunks = [
        Chunk(content="chunk1", index=0, token_count=5, metadata={"heading": "test"}),
        Chunk(content="chunk2", index=1, token_count=5, metadata={"heading": "test"}),
    ]

    with patch("src.rag.pipeline.parse_document", new=AsyncMock(return_value=mock_doc)):
        with patch("src.rag.pipeline.chunk_document", return_value=mock_chunks):
            chunk_count = await pipeline.ingest(
                "doc-123", b"This is test content", "test.txt", "text/plain"
            )

    assert chunk_count > 0
    mock_embedding.embed.assert_called_once()
    assert mock_conn.execute.call_count > 0


@pytest.mark.unit
@pytest.mark.asyncio
async def test_pipeline_raises_without_db():
    """Pipeline should raise when DB is None."""
    mock_embedding = AsyncMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.1] * 384])

    config = SidecarConfig()
    pipeline = RAGPipeline(
        embedding_provider=mock_embedding, db_pool=None, config=config
    )

    mock_doc = MagicMock()
    mock_chunks = [Chunk(content="test", index=0, token_count=1, metadata={})]

    with patch("src.rag.pipeline.parse_document", new=AsyncMock(return_value=mock_doc)):
        with patch("src.rag.pipeline.chunk_document", return_value=mock_chunks):
            with pytest.raises(RuntimeError, match="database connection not available"):
                await pipeline.ingest(
                    "doc-123", b"test content", "test.txt", "text/plain"
                )


@pytest.mark.unit
@pytest.mark.asyncio
async def test_retrieval_flow_with_string_document_id():
    """Retriever should handle string document_id like 'attachment:<uuid>'."""
    mock_embedding = AsyncMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.3] * 384])

    # Mock DB connection
    mock_conn = AsyncMock()
    mock_conn.fetch = AsyncMock(
        return_value=[
            {
                "document_id": "attachment:550e8400-e29b-41d4-a716-446655440000",
                "chunk_index": 0,
                "content": "test chunk content",
                "score": 0.92,
                "filename": "",
                "metadata": None,
            },
            {
                "document_id": "workspace-doc-uuid",
                "chunk_index": 0,
                "content": "workspace doc chunk",
                "score": 0.88,
                "filename": "workspace.txt",
                "metadata": None,
            },
        ]
    )

    mock_pool = MagicMock()
    mock_acquire = MagicMock()
    mock_acquire.__aenter__ = AsyncMock(return_value=mock_conn)
    mock_acquire.__aexit__ = AsyncMock(return_value=None)
    mock_pool.acquire = MagicMock(return_value=mock_acquire)

    retriever = Retriever(embedding_provider=mock_embedding, db_pool=mock_pool)

    # Retrieve without workspace_id (includes attachments)
    chunks = await retriever.retrieve("test query", limit=5, workspace_id=None)

    assert len(chunks) == 2
    assert chunks[0].document_id == "attachment:550e8400-e29b-41d4-a716-446655440000"
    assert (
        chunks[0].filename == ""
    )  # Attachment chunks have no filename from documents table
    assert chunks[1].document_id == "workspace-doc-uuid"
    assert chunks[1].filename == "workspace.txt"


@pytest.mark.unit
@pytest.mark.asyncio
async def test_retrieval_with_workspace_scope():
    """Retrieval with workspace_id should exclude attachment chunks."""
    mock_embedding = AsyncMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.3] * 384])

    # Mock returns only workspace docs (attachment filtered by SQL WHERE clause)
    mock_conn = AsyncMock()
    mock_conn.fetch = AsyncMock(
        return_value=[
            {
                "document_id": "workspace-doc-uuid",
                "chunk_index": 0,
                "content": "workspace doc chunk",
                "score": 0.88,
                "filename": "workspace.txt",
                "metadata": None,
            }
        ]
    )

    mock_pool = MagicMock()
    mock_acquire = MagicMock()
    mock_acquire.__aenter__ = AsyncMock(return_value=mock_conn)
    mock_acquire.__aexit__ = AsyncMock(return_value=None)
    mock_pool.acquire = MagicMock(return_value=mock_acquire)

    retriever = Retriever(embedding_provider=mock_embedding, db_pool=mock_pool)

    # Retrieve with workspace_id
    chunks = await retriever.retrieve("test query", limit=5, workspace_id="ws-123")

    assert len(chunks) == 1
    assert chunks[0].document_id == "workspace-doc-uuid"


@pytest.mark.unit
@pytest.mark.asyncio
async def test_retrieval_with_document_id_filter():
    """Retrieval with document_ids should only return chunks from specified documents."""
    mock_embedding = AsyncMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.3] * 384])

    # Mock returns only chunks matching document_id IN filter
    mock_conn = AsyncMock()
    mock_conn.fetch = AsyncMock(
        return_value=[
            {
                "document_id": "attachment:550e8400-e29b-41d4-a716-446655440000",
                "chunk_index": 0,
                "content": "specific attachment chunk",
                "score": 0.92,
                "filename": "",
                "metadata": None,
            }
        ]
    )

    mock_pool = MagicMock()
    mock_acquire = MagicMock()
    mock_acquire.__aenter__ = AsyncMock(return_value=mock_conn)
    mock_acquire.__aexit__ = AsyncMock(return_value=None)
    mock_pool.acquire = MagicMock(return_value=mock_acquire)

    retriever = Retriever(embedding_provider=mock_embedding, db_pool=mock_pool)

    # Retrieve with document_ids filter
    chunks = await retriever.retrieve(
        "test query",
        limit=5,
        workspace_id=None,
        document_ids=["attachment:550e8400-e29b-41d4-a716-446655440000"],
    )

    assert len(chunks) == 1
    assert chunks[0].document_id == "attachment:550e8400-e29b-41d4-a716-446655440000"

    # Verify SQL included IN clause
    call_args = mock_conn.fetch.call_args[0]
    sql_executed = call_args[0]
    assert "dc.document_id IN" in sql_executed
