import pytest
from unittest.mock import AsyncMock, MagicMock

from src.rag.service import RAGServicer


@pytest.mark.unit
@pytest.mark.asyncio
async def test_ingestion_status_workspace_document():
    """GetIngestionStatus returns status for workspace documents."""
    mock_db = MagicMock()
    mock_conn = AsyncMock()
    mock_conn.fetchrow = AsyncMock(return_value={"status": "ready", "chunk_count": 5})
    mock_db.acquire.return_value.__aenter__.return_value = mock_conn

    servicer = RAGServicer(
        pipeline=MagicMock(),
        retriever=MagicMock(),
        embedding_provider=MagicMock(),
        db_pool=mock_db,
    )

    request = MagicMock()
    request.document_id = "550e8400-e29b-41d4-a716-446655440000"
    context = MagicMock()

    response = await servicer.GetIngestionStatus(request, context)

    assert response.document_id == "550e8400-e29b-41d4-a716-446655440000"
    assert response.status == "ready"
    assert response.chunk_count == 5
    context.set_code.assert_not_called()


@pytest.mark.unit
@pytest.mark.asyncio
async def test_ingestion_status_attachment_returns_not_found():
    """GetIngestionStatus returns NOT_FOUND for attachment documents."""
    import grpc

    servicer = RAGServicer(
        pipeline=MagicMock(),
        retriever=MagicMock(),
        embedding_provider=MagicMock(),
        db_pool=MagicMock(),
    )

    request = MagicMock()
    request.document_id = "attachment:550e8400-e29b-41d4-a716-446655440000"
    context = MagicMock()

    await servicer.GetIngestionStatus(request, context)

    context.set_code.assert_called_once_with(grpc.StatusCode.NOT_FOUND)


@pytest.mark.unit
@pytest.mark.asyncio
async def test_ingestion_status_unknown_document_returns_not_found():
    """GetIngestionStatus returns NOT_FOUND for unknown document IDs."""
    import grpc

    mock_db = MagicMock()
    mock_conn = AsyncMock()
    mock_conn.fetchrow = AsyncMock(return_value=None)
    mock_db.acquire.return_value.__aenter__.return_value = mock_conn

    servicer = RAGServicer(
        pipeline=MagicMock(),
        retriever=MagicMock(),
        embedding_provider=MagicMock(),
        db_pool=mock_db,
    )

    request = MagicMock()
    request.document_id = "nonexistent-doc-id"
    context = MagicMock()

    await servicer.GetIngestionStatus(request, context)

    context.set_code.assert_called_once_with(grpc.StatusCode.NOT_FOUND)
