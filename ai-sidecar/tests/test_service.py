"""Tests for RAG gRPC service."""

import pytest
from unittest.mock import AsyncMock, MagicMock, patch

from src.rag.service import RAGServicer
from src.rag.pipeline import RAGPipeline
from src.rag.retriever import Retriever
from src.rag.chunker import Chunk
from src.config import SidecarConfig


@pytest.mark.unit
@pytest.mark.asyncio
async def test_service_ingest_success():
    """IngestDocument should return success response with chunk count."""
    mock_embedding = AsyncMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.1] * 384])

    mock_conn = AsyncMock()
    mock_conn.execute = AsyncMock()

    mock_pool = MagicMock()
    mock_acquire = MagicMock()
    mock_acquire.__aenter__ = AsyncMock(return_value=mock_conn)
    mock_acquire.__aexit__ = AsyncMock(return_value=None)
    mock_pool.acquire = MagicMock(return_value=mock_acquire)

    config = SidecarConfig()
    pipeline = RAGPipeline(
        embedding_provider=mock_embedding, db_pool=mock_pool, config=config
    )
    retriever = Retriever(embedding_provider=mock_embedding, db_pool=mock_pool)
    servicer = RAGServicer(pipeline, retriever, mock_embedding)

    # Mock request
    request = MagicMock()
    request.document_id = "doc-123"
    request.filename = "test.txt"
    request.content = b"This is test content with multiple words to chunk"

    mock_doc = MagicMock()
    mock_chunks = [Chunk(content="test chunk", index=0, token_count=5, metadata={})]

    with patch("src.rag.pipeline.parse_document", new=AsyncMock(return_value=mock_doc)):
        with patch("src.rag.pipeline.chunk_document", return_value=mock_chunks):
            response = await servicer.IngestDocument(request, context=None)

    assert response.document_id == "doc-123"
    assert response.chunk_count > 0
    assert response.status == "ready"


@pytest.mark.unit
@pytest.mark.asyncio
async def test_service_ingest_propagates_errors():
    """IngestDocument should let pipeline errors propagate as gRPC errors."""
    mock_embedding = AsyncMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.1] * 384])

    config = SidecarConfig()
    pipeline = RAGPipeline(
        embedding_provider=mock_embedding, db_pool=None, config=config
    )
    retriever = Retriever(embedding_provider=mock_embedding, db_pool=None)
    servicer = RAGServicer(pipeline, retriever, mock_embedding)

    request = MagicMock()
    request.document_id = "doc-123"
    request.filename = "test.txt"
    request.content = b"test content"

    mock_doc = MagicMock()
    mock_chunks = [Chunk(content="test", index=0, token_count=1, metadata={})]

    with patch("src.rag.pipeline.parse_document", new=AsyncMock(return_value=mock_doc)):
        with patch("src.rag.pipeline.chunk_document", return_value=mock_chunks):
            with pytest.raises(RuntimeError, match="database connection not available"):
                await servicer.IngestDocument(request, context=None)


@pytest.mark.unit
@pytest.mark.asyncio
async def test_service_retrieve():
    """Retrieve should return chunks from retriever."""
    mock_embedding = AsyncMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.2] * 384])

    mock_conn = AsyncMock()
    mock_conn.fetch = AsyncMock(
        return_value=[
            {
                "document_id": "doc-123",
                "chunk_index": 0,
                "content": "test chunk",
                "score": 0.95,
                "filename": "test.txt",
                "metadata": {"heading": "Test"},
            }
        ]
    )

    mock_pool = MagicMock()
    mock_acquire = MagicMock()
    mock_acquire.__aenter__ = AsyncMock(return_value=mock_conn)
    mock_acquire.__aexit__ = AsyncMock(return_value=None)
    mock_pool.acquire = MagicMock(return_value=mock_acquire)

    config = SidecarConfig()
    pipeline = RAGPipeline(
        embedding_provider=mock_embedding, db_pool=mock_pool, config=config
    )
    retriever = Retriever(embedding_provider=mock_embedding, db_pool=mock_pool)
    servicer = RAGServicer(pipeline, retriever, mock_embedding)

    request = MagicMock()
    request.query = "test query"
    request.limit = 5
    request.HasField = MagicMock(return_value=True)
    request.workspace_id = "ws-1"
    request.metadata_filter = {}  # Empty = no filter
    request.document_ids = []

    response = await servicer.Retrieve(request, context=None)

    assert len(response.chunks) == 1
    assert response.chunks[0].document_id == "doc-123"
    assert response.chunks[0].content == "test chunk"


@pytest.mark.unit
@pytest.mark.asyncio
async def test_service_retrieve_requires_workspace():
    """Retrieve must reject requests without a workspace_id (N1 tenant scoping)."""
    mock_embedding = AsyncMock()
    retriever = Retriever(embedding_provider=mock_embedding, db_pool=None)
    servicer = RAGServicer(None, retriever, mock_embedding)

    request = MagicMock()
    request.HasField = MagicMock(return_value=False)

    aborted = {}

    class FakeContext:
        async def abort(self, code, details):
            aborted["code"] = code
            aborted["details"] = details
            raise RuntimeError("aborted")

    with pytest.raises(RuntimeError):
        await servicer.Retrieve(request, context=FakeContext())
    assert "workspace_id" in aborted.get("details", "")


@pytest.mark.unit
@pytest.mark.asyncio
async def test_service_embed():
    """Embed should return embeddings from provider."""
    mock_embedding = AsyncMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.3] * 384, [0.4] * 384])

    servicer = RAGServicer(None, None, mock_embedding)

    request = MagicMock()
    request.texts = ["text1", "text2"]

    response = await servicer.Embed(request, context=None)

    assert len(response.embeddings) == 2
    assert len(response.embeddings[0].values) == 384
    mock_embedding.embed.assert_called_once_with(["text1", "text2"])
