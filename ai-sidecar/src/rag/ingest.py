import structlog

logger = structlog.get_logger()


def parse_document(content: bytes, filename: str, mime_type: str) -> str:
    """Parse document content to plain text using docling or fallback.

    Supports: PDF, DOCX, HTML, EPUB, plain text.
    """
    # Plain text — no parsing needed
    if mime_type in ("text/plain", "text/markdown"):
        return content.decode("utf-8", errors="replace")

    # Try docling for structured document parsing
    try:
        return _parse_with_docling(content, filename)
    except ImportError:
        logger.warn("docling_not_installed", msg="falling back to basic text extraction")
        return content.decode("utf-8", errors="replace")
    except Exception as e:
        logger.error("docling_parse_failed", error=str(e), filename=filename)
        # Fallback to raw text extraction
        return content.decode("utf-8", errors="replace")


def _parse_with_docling(content: bytes, filename: str) -> str:
    """Parse document using docling library."""
    import tempfile
    from pathlib import Path

    from docling.document_converter import DocumentConverter

    # docling needs a file path
    suffix = Path(filename).suffix
    with tempfile.NamedTemporaryFile(suffix=suffix, delete=True) as tmp:
        tmp.write(content)
        tmp.flush()

        converter = DocumentConverter()
        result = converter.convert(tmp.name)
        return result.document.export_to_markdown()
