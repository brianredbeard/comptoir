import pytest
from docling_core.types.doc import DoclingDocument
from docling_core.types.doc.labels import DocItemLabel

from src.rag.chunker import Chunk, chunk_document, chunk_text_fallback


@pytest.mark.unit
def test_chunk_document_produces_metadata():
    """chunk_document produces chunks with structured metadata."""
    # Create a minimal DoclingDocument
    doc = DoclingDocument(name="test.txt")
    doc.add_text(
        label=DocItemLabel.PARAGRAPH, text="First paragraph content.", parent=doc.body
    )

    chunks = chunk_document(
        doc, tokenizer_name="sentence-transformers/all-MiniLM-L6-v2", max_tokens=512
    )

    assert len(chunks) > 0
    chunk = chunks[0]
    assert isinstance(chunk, Chunk)
    assert chunk.metadata is not None
    # Flat scalar metadata schema
    assert isinstance(chunk.metadata, dict)
    assert all(
        isinstance(k, str) and isinstance(v, str) for k, v in chunk.metadata.items()
    )


@pytest.mark.unit
def test_chunk_document_respects_structure():
    """Chunks respect document structure (headings, sections)."""
    doc = DoclingDocument(name="test.txt")

    # Add heading + text (add_heading uses level, not label)
    doc.add_heading(level=1, text="Introduction", parent=doc.body)
    doc.add_text(
        label=DocItemLabel.PARAGRAPH,
        text="This is the introduction section" * 50,
        parent=doc.body,
    )

    chunks = chunk_document(
        doc, tokenizer_name="sentence-transformers/all-MiniLM-L6-v2", max_tokens=100
    )

    assert len(chunks) > 1  # Long text should produce multiple chunks
    # Check that metadata includes heading
    assert any("heading" in chunk.metadata for chunk in chunks)


@pytest.mark.unit
def test_chunk_document_metadata_schema():
    """Metadata follows the flat scalar schema."""
    doc = DoclingDocument(name="report.pdf")
    doc.add_heading(level=1, text="Chapter 1", parent=doc.body)
    doc.add_heading(level=2, text="Introduction", parent=doc.body)
    doc.add_text(label=DocItemLabel.PARAGRAPH, text="Content here.", parent=doc.body)

    chunks = chunk_document(
        doc, tokenizer_name="sentence-transformers/all-MiniLM-L6-v2", max_tokens=512
    )

    assert len(chunks) > 0
    meta = chunks[0].metadata

    # Expected keys from flat schema
    expected_keys = {"heading", "headings_path", "doc_item_label"}
    assert expected_keys.issubset(meta.keys())

    # All values are strings
    assert all(isinstance(v, str) for v in meta.values())


@pytest.mark.unit
def test_chunk_text_fallback_still_works():
    """Word-based fallback chunker still works for raw text."""
    text = "This is a test sentence. " * 100  # Long text

    chunks = chunk_text_fallback(text, chunk_size=50, overlap=5)

    assert len(chunks) > 1
    assert all(isinstance(c, Chunk) for c in chunks)
    assert all(
        c.metadata is None or c.metadata == {} for c in chunks
    )  # No metadata for fallback


@pytest.mark.unit
def test_chunk_document_token_alignment():
    """Token counts roughly align with max_tokens parameter."""
    doc = DoclingDocument(name="test.txt")
    long_text = "word " * 200  # ~200 tokens
    doc.add_text(label=DocItemLabel.PARAGRAPH, text=long_text, parent=doc.body)

    chunks = chunk_document(
        doc, tokenizer_name="sentence-transformers/all-MiniLM-L6-v2", max_tokens=100
    )

    # Should produce ~2 chunks given 200 tokens and max 100
    assert len(chunks) >= 2
    # Each chunk should be under or near max_tokens
    assert all(c.token_count <= 120 for c in chunks)  # Allow some margin
