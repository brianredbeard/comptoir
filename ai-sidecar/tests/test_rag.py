import pytest
from unittest.mock import AsyncMock, MagicMock, patch

from src.rag.chunker import chunk_text, Chunk
from src.rag.pipeline import RAGPipeline
from src.rag.retriever import Retriever
from src.config import SidecarConfig


def test_chunk_text_basic():
    text = " ".join(f"word{i}" for i in range(100))
    chunks = chunk_text(text, chunk_size=20, overlap=5)

    assert len(chunks) > 1
    assert chunks[0].index == 0
    assert chunks[0].token_count == 20
    assert all(c.content for c in chunks)


def test_chunk_text_small_doc():
    text = "This is a short document."
    chunks = chunk_text(text, chunk_size=512)

    assert len(chunks) == 1
    assert chunks[0].content == text


def test_chunk_text_empty():
    chunks = chunk_text("", chunk_size=512)
    assert len(chunks) == 0


def test_chunk_overlap():
    words = [f"w{i}" for i in range(30)]
    text = " ".join(words)
    chunks = chunk_text(text, chunk_size=10, overlap=3)

    # Check that chunks overlap
    assert len(chunks) >= 3
    # Second chunk should start 7 words in (10 - 3 overlap)
    second_words = chunks[1].content.split()
    assert second_words[0] == "w7"


@pytest.mark.unit
@pytest.mark.asyncio
async def test_pipeline_raises_without_db():
    """Pipeline should raise when DB pool is None, not silently skip storage."""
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
async def test_retriever_with_string_document_id():
    """Retriever should work with string document_id values like 'attachment:<uuid>'."""
    mock_embedding = AsyncMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.2] * 384])

    # Mock asyncpg pool with async context manager
    mock_conn = AsyncMock()
    mock_conn.fetch = AsyncMock(
        return_value=[
            {
                "document_id": "attachment:550e8400-e29b-41d4-a716-446655440000",
                "chunk_index": 0,
                "content": "test chunk",
                "score": 0.95,
                "filename": "",
                "metadata": None,
            }
        ]
    )

    mock_pool = MagicMock()
    # acquire() returns an async context manager
    mock_acquire = MagicMock()
    mock_acquire.__aenter__ = AsyncMock(return_value=mock_conn)
    mock_acquire.__aexit__ = AsyncMock(return_value=None)
    mock_pool.acquire = MagicMock(return_value=mock_acquire)

    retriever = Retriever(embedding_provider=mock_embedding, db_pool=mock_pool)
    chunks = await retriever.retrieve("test query", limit=5, workspace_id=None)

    assert len(chunks) == 1
    assert chunks[0].document_id == "attachment:550e8400-e29b-41d4-a716-446655440000"
    assert chunks[0].filename == ""
