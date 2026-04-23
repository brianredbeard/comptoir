import asyncio
import structlog
from docling_core.types import DoclingDocument

logger = structlog.get_logger()

# Supported MIME types mapped to docling InputFormat
SUPPORTED_FORMATS = {
    "application/pdf": "pdf",
    "application/vnd.openxmlformats-officedocument.wordprocessingml.document": "docx",
    "application/vnd.openxmlformats-officedocument.presentationml.presentation": "pptx",
    "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet": "xlsx",
    "text/html": "html",
    "text/csv": "csv",
    "text/plain": "text",
    "text/markdown": "text",
    "application/json": "text",
    "image/png": "image",
    "image/jpeg": "image",
    "image/jpg": "image",
    "image/tiff": "image",
    "image/bmp": "image",
    "image/webp": "image",
}

# Textual MIME types that can fall back to raw text on conversion failure
TEXTUAL_MIMES = {
    "text/plain",
    "text/markdown",
    "text/html",
    "text/csv",
    "application/json",
}

# Binary MIME types that should raise on conversion failure
BINARY_MIMES = {
    "application/pdf",
    "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
    "application/vnd.openxmlformats-officedocument.presentationml.presentation",
    "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
    "image/png",
    "image/jpeg",
    "image/jpg",
    "image/tiff",
    "image/bmp",
    "image/webp",
}


async def parse_document(
    content: bytes,
    filename: str,
    mime_type: str,
    ocr_enabled: bool = False,
    table_mode: str = "fast",
) -> DoclingDocument:
    """Parse document content to DoclingDocument using docling.

    Args:
        content: Raw document bytes
        filename: Original filename
        mime_type: MIME type
        ocr_enabled: Enable OCR for scanned PDFs/images
        table_mode: Table structure recognition mode ("fast" or "accurate")

    Returns:
        DoclingDocument with structured content

    Raises:
        ValueError: If MIME type is not supported
        Exception: If binary format conversion fails
    """
    # MIME type validation
    if mime_type not in SUPPORTED_FORMATS:
        supported_list = ", ".join(sorted(SUPPORTED_FORMATS.keys()))
        raise ValueError(
            f"Unsupported MIME type: {mime_type}. Supported formats: {supported_list}"
        )

    # Plain text/markdown — create minimal DoclingDocument manually
    if mime_type in ("text/plain", "text/markdown"):
        return _create_text_document(content, filename, mime_type)

    # Try docling for structured document parsing
    try:
        return await _parse_with_docling(
            content, filename, mime_type, ocr_enabled=ocr_enabled, table_mode=table_mode
        )
    except Exception as e:
        # Two-tier fallback strategy
        if mime_type in TEXTUAL_MIMES:
            # Textual: fall back gracefully
            logger.warning(
                "docling_conversion_failed_fallback",
                filename=filename,
                mime_type=mime_type,
                error=str(e),
            )
            return _create_text_document(content, filename, mime_type)
        else:
            # Binary: raise exception (no garbage-text fallback)
            logger.error(
                "docling_conversion_failed",
                filename=filename,
                mime_type=mime_type,
                error=str(e),
            )
            raise


def _create_text_document(
    content: bytes, filename: str, mime_type: str
) -> DoclingDocument:
    """Create a minimal DoclingDocument from plain text."""
    import hashlib

    text = content.decode("utf-8", errors="replace")

    # Create a minimal DoclingDocument programmatically
    from docling_core.types.doc import DoclingDocument as DLDoc, DocumentOrigin
    from docling_core.types.doc.labels import DocItemLabel

    doc = DLDoc(name=filename)

    # Add origin metadata (binary_hash required by DocumentOrigin)
    binary_hash = hashlib.sha256(content).hexdigest()
    doc.origin = DocumentOrigin(
        filename=filename, mimetype=mime_type, binary_hash=binary_hash
    )

    # Add text as a paragraph using add_text method
    doc.add_text(label=DocItemLabel.PARAGRAPH, text=text, parent=doc.body)

    return doc


async def _parse_with_docling(
    content: bytes,
    filename: str,
    mime_type: str,
    ocr_enabled: bool = False,
    table_mode: str = "fast",
) -> DoclingDocument:
    """Parse document using docling library in a thread (async-safe)."""
    import tempfile
    from pathlib import Path

    def _sync_convert():
        """Synchronous conversion — runs in thread pool."""
        from docling.document_converter import DocumentConverter, PdfFormatOption
        from docling.datamodel.base_models import InputFormat
        from docling.datamodel.pipeline_options import PdfPipelineOptions, TableStructureOptions

        # Configure pipeline based on settings
        pipeline_options = PdfPipelineOptions()
        pipeline_options.do_ocr = ocr_enabled
        if table_mode == "accurate":
            pipeline_options.table_structure_options = TableStructureOptions(do_cell_matching=True)

        # docling >=2.x: pipeline_options passed via format_options dict
        converter = DocumentConverter(
            format_options={
                InputFormat.PDF: PdfFormatOption(pipeline_options=pipeline_options),
            }
        )

        # docling needs a file path
        suffix = Path(filename).suffix
        with tempfile.NamedTemporaryFile(suffix=suffix, delete=True) as tmp:
            tmp.write(content)
            tmp.flush()

            result = converter.convert(tmp.name)
            return result.document

    # Run in thread pool to avoid blocking async event loop
    return await asyncio.to_thread(_sync_convert)
