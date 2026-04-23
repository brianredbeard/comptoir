import pytest
from unittest.mock import AsyncMock, MagicMock, patch

from src.rag.pipeline import RAGPipeline
from src.rag.chunker import Chunk
from src.config import SidecarConfig


@pytest.mark.unit
@pytest.mark.asyncio
async def test_pipeline_ingest_accepts_bytes():
    """Pipeline.ingest() accepts raw bytes, not pre-parsed text."""
    from docling_core.types.doc import DoclingDocument

    # Mock dependencies
    mock_embedding = MagicMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.1] * 384])
    mock_embedding.model_name = "all-MiniLM-L6-v2"

    mock_db = MagicMock()
    mock_conn = AsyncMock()
    mock_db.acquire.return_value.__aenter__.return_value = mock_conn

    config = SidecarConfig()
    pipeline = RAGPipeline(mock_embedding, mock_db, config)

    # Mock parse_document and chunk_document to avoid hitting network
    mock_doc = MagicMock(spec=DoclingDocument)
    mock_chunks = [
        Chunk(content="chunk1", index=0, token_count=5, metadata={"heading": "test"})
    ]

    with patch("src.rag.pipeline.parse_document", new=AsyncMock(return_value=mock_doc)):
        with patch("src.rag.pipeline.chunk_document", return_value=mock_chunks):
            # Call with bytes (not string)
            content = b"Test document content."
            chunk_count = await pipeline.ingest(
                document_id="test-doc",
                content=content,
                filename="test.txt",
                mime_type="text/plain",
            )

            assert chunk_count == 1
            # DB should have been called to store chunks
            assert mock_conn.execute.called


@pytest.mark.unit
@pytest.mark.asyncio
async def test_pipeline_stores_metadata():
    """Pipeline stores chunk metadata in JSONB column."""
    from docling_core.types.doc import DoclingDocument

    # Mock dependencies
    mock_embedding = AsyncMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.1] * 384])

    mock_db = MagicMock()
    mock_conn = AsyncMock()
    mock_db.acquire.return_value.__aenter__.return_value = mock_conn

    config = SidecarConfig()
    pipeline = RAGPipeline(mock_embedding, mock_db, config)

    # Mock with metadata
    mock_doc = MagicMock(spec=DoclingDocument)
    mock_chunks = [
        Chunk(
            content="chunk1",
            index=0,
            token_count=5,
            metadata={"heading": "Introduction", "doc_item_label": "text"},
        )
    ]

    with patch("src.rag.pipeline.parse_document", new=AsyncMock(return_value=mock_doc)):
        with patch("src.rag.pipeline.chunk_document", return_value=mock_chunks):
            content = b"Test content"
            await pipeline.ingest("test-doc", content, "test.txt", "text/plain")

            # Verify execute was called with metadata
            calls = mock_conn.execute.call_args_list
            assert len(calls) > 0

            # Check that the INSERT includes metadata parameter
            first_call = calls[0]
            sql = first_call[0][0]
            assert "metadata" in sql.lower()
            # 6 parameters total: document_id, chunk_index, content, embedding, token_count, metadata
            assert len(first_call[0]) == 7  # SQL + 6 params


@pytest.mark.unit
@pytest.mark.asyncio
async def test_pipeline_uses_config_tokenizer():
    """Pipeline passes config.rag_chunker_tokenizer to chunker."""
    from docling_core.types.doc import DoclingDocument

    mock_embedding = AsyncMock()
    mock_embedding.embed = AsyncMock(return_value=[[0.1] * 384])

    mock_db = MagicMock()
    mock_conn = AsyncMock()
    mock_db.acquire.return_value.__aenter__.return_value = mock_conn

    config = SidecarConfig()
    config.rag_chunker_tokenizer = "custom-tokenizer-name"

    pipeline = RAGPipeline(mock_embedding, mock_db, config)

    mock_doc = MagicMock(spec=DoclingDocument)
    mock_chunks = [Chunk(content="test", index=0, token_count=1, metadata={})]

    with patch("src.rag.pipeline.parse_document", new=AsyncMock(return_value=mock_doc)):
        with patch(
            "src.rag.pipeline.chunk_document", return_value=mock_chunks
        ) as mock_chunk:
            content = b"Test"
            await pipeline.ingest("test-doc", content, "test.txt", "text/plain")

            # Verify chunk_document was called with custom tokenizer
            assert mock_chunk.called
            call_args = mock_chunk.call_args
            # Second positional arg or tokenizer_name kwarg
            assert call_args[1]["tokenizer_name"] == "custom-tokenizer-name"
