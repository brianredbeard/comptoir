import pytest
from docling_core.types import DoclingDocument

from src.rag.ingest import parse_document


@pytest.mark.unit
@pytest.mark.asyncio
async def test_parse_document_plain_text():
    """Plain text produces a valid DoclingDocument."""
    content = b"This is plain text content."
    result = await parse_document(content, "test.txt", "text/plain")

    assert isinstance(result, DoclingDocument)
    # DoclingDocument should have been created from plain text
    markdown = result.export_to_markdown()
    assert "This is plain text content" in markdown


@pytest.mark.unit
@pytest.mark.asyncio
async def test_parse_document_markdown():
    """Markdown produces a valid DoclingDocument."""
    content = b"# Heading\n\nSome markdown content."
    result = await parse_document(content, "test.md", "text/markdown")

    assert isinstance(result, DoclingDocument)
    markdown = result.export_to_markdown()
    assert "Heading" in markdown


@pytest.mark.unit
@pytest.mark.asyncio
async def test_parse_document_unsupported_mime():
    """Unsupported MIME types raise ValueError."""
    content = b"Some binary content"

    with pytest.raises(ValueError, match="Unsupported MIME type"):
        await parse_document(content, "test.zip", "application/zip")


@pytest.mark.unit
@pytest.mark.asyncio
async def test_parse_document_pdf_with_mocked_converter():
    """PDF parsing uses DocumentConverter in a thread."""
    from unittest.mock import MagicMock, patch

    # Mock DocumentConverter
    mock_result = MagicMock()
    mock_doc = MagicMock(spec=DoclingDocument)
    mock_doc.export_to_markdown.return_value = "Parsed PDF content"
    mock_result.document = mock_doc

    mock_converter = MagicMock()
    mock_converter.convert.return_value = mock_result

    # Patch where it's imported (inside _sync_convert function)
    with patch(
        "docling.document_converter.DocumentConverter", return_value=mock_converter
    ):
        content = b"%PDF-1.4 fake pdf content"
        result = await parse_document(content, "test.pdf", "application/pdf")

        # Should have called converter
        assert mock_converter.convert.called
        assert result == mock_doc  # The document from the result


@pytest.mark.unit
@pytest.mark.asyncio
async def test_parse_document_binary_conversion_failure_raises():
    """Binary format conversion failures raise exceptions (no garbage-text fallback)."""
    from unittest.mock import MagicMock, patch

    # Mock DocumentConverter to raise
    mock_converter = MagicMock()
    mock_converter.convert.side_effect = Exception("Corrupted PDF")

    with patch(
        "docling.document_converter.DocumentConverter", return_value=mock_converter
    ):
        content = b"%PDF-1.4 corrupted"
        with pytest.raises(Exception, match="Corrupted PDF"):
            await parse_document(content, "corrupted.pdf", "application/pdf")


@pytest.mark.unit
@pytest.mark.asyncio
async def test_parse_document_textual_conversion_failure_fallback():
    """Textual format conversion failures fall back to plain text."""
    from unittest.mock import MagicMock, patch

    # Mock DocumentConverter to raise
    mock_converter = MagicMock()
    mock_converter.convert.side_effect = Exception("Parse error")

    # For HTML (textual MIME but still goes through docling)
    with patch(
        "docling.document_converter.DocumentConverter", return_value=mock_converter
    ):
        content = b"<html><body>Plain text fallback</body></html>"
        result = await parse_document(content, "file.html", "text/html")

        # Should fall back gracefully for textual MIME
        assert isinstance(result, DoclingDocument)
        markdown = result.export_to_markdown()
        assert "Plain text fallback" in markdown
