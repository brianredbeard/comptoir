import json
import pytest
from unittest.mock import AsyncMock, MagicMock

from src.rag.retriever import Retriever


@pytest.mark.unit
@pytest.mark.asyncio
async def test_retrieve_returns_metadata():
    """Retriever returns chunk metadata from DB."""
    mock_embedding = AsyncMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.1] * 384])

    mock_db = MagicMock()
    mock_conn = AsyncMock()
    mock_conn.fetch = AsyncMock(
        return_value=[
            {
                "document_id": "doc1",
                "chunk_index": 0,
                "content": "test content",
                "score": 0.95,
                "filename": "test.pdf",
                "metadata": {"heading": "Introduction", "doc_item_label": "text"},
            }
        ]
    )
    mock_db.acquire.return_value.__aenter__.return_value = mock_conn

    retriever = Retriever(mock_embedding, mock_db)
    chunks = await retriever.retrieve(query="test query")

    assert len(chunks) == 1
    assert chunks[0].metadata == {"heading": "Introduction", "doc_item_label": "text"}


@pytest.mark.unit
@pytest.mark.asyncio
async def test_retrieve_without_metadata_filter_backward_compatible():
    """Retrieval without metadata_filter works identically to before."""
    mock_embedding = AsyncMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.1] * 384])

    mock_db = MagicMock()
    mock_conn = AsyncMock()
    mock_conn.fetch = AsyncMock(
        return_value=[
            {
                "document_id": "doc1",
                "chunk_index": 0,
                "content": "content",
                "score": 0.9,
                "filename": "test.txt",
                "metadata": None,
            }
        ]
    )
    mock_db.acquire.return_value.__aenter__.return_value = mock_conn

    retriever = Retriever(mock_embedding, mock_db)
    chunks = await retriever.retrieve(query="test")

    assert len(chunks) == 1
    assert chunks[0].metadata is None

    # Verify SQL does not include metadata filter
    sql = mock_conn.fetch.call_args[0][0]
    assert "@>" not in sql


@pytest.mark.unit
@pytest.mark.asyncio
async def test_retrieve_with_metadata_filter():
    """Metadata filter adds JSONB containment clause."""
    mock_embedding = AsyncMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.1] * 384])

    mock_db = MagicMock()
    mock_conn = AsyncMock()
    mock_conn.fetch = AsyncMock(return_value=[])
    mock_db.acquire.return_value.__aenter__.return_value = mock_conn

    retriever = Retriever(mock_embedding, mock_db)
    await retriever.retrieve(query="test", metadata_filter={"heading": "Introduction"})

    # Verify SQL includes @> containment
    sql = mock_conn.fetch.call_args[0][0]
    assert "@>" in sql

    # Verify the filter JSON was passed as an argument
    args = mock_conn.fetch.call_args[0]
    filter_json = json.dumps({"heading": "Introduction"})
    assert any(arg == filter_json for arg in args if isinstance(arg, str))


@pytest.mark.unit
@pytest.mark.asyncio
async def test_retrieve_null_db_returns_empty():
    """Retriever with no DB returns empty list."""
    mock_embedding = AsyncMock()
    retriever = Retriever(mock_embedding, None)

    chunks = await retriever.retrieve(query="test")
    assert chunks == []
