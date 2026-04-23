from dataclasses import dataclass

import structlog
from docling_core.types import DoclingDocument
from docling_core.transforms.chunker import HybridChunker

logger = structlog.get_logger()


@dataclass
class Chunk:
    content: str
    index: int
    token_count: int
    metadata: dict | None = None


def chunk_document(
    doc: DoclingDocument,
    tokenizer_name: str,
    max_tokens: int = 512,
    strategy: str = "hybrid",
) -> list[Chunk]:
    """Split a DoclingDocument into structure-aware chunks.

    Args:
        doc: DoclingDocument to chunk
        tokenizer_name: HuggingFace tokenizer identifier
        max_tokens: Maximum tokens per chunk
        strategy: "hybrid" (default) or "hierarchical"

    Returns:
        List of chunks with populated flat scalar metadata
    """
    from docling_core.transforms.chunker import HierarchicalChunker

    if strategy == "hierarchical":
        chunker = HierarchicalChunker()
    else:
        chunker = HybridChunker(tokenizer=tokenizer_name, max_tokens=max_tokens)

    # Chunk the document - yields DocChunk objects
    doc_chunks = list(chunker.chunk(doc))

    # Convert DocChunk to our internal Chunk format with flat scalar metadata
    result = []
    for idx, doc_chunk in enumerate(doc_chunks):
        # Extract flat scalar metadata from DocChunk.meta
        metadata = _extract_flat_metadata(doc_chunk, doc)

        result.append(
            Chunk(
                content=doc_chunk.text,
                index=idx,
                token_count=len(doc_chunk.text.split()),  # Approx token count
                metadata=metadata,
            )
        )

    return result


def _extract_flat_metadata(doc_chunk, doc: DoclingDocument) -> dict[str, str]:
    """Extract flat scalar metadata from DocChunk.meta following the schema.

    Schema: {heading, headings_path, origin_filename, origin_mimetype, doc_item_label}
    All values are strings (no lists or nested objects).
    """
    meta = doc_chunk.meta
    result = {}

    # Heading: most specific (last) from headings list
    if meta.headings:
        result["heading"] = meta.headings[-1]
        result["headings_path"] = " > ".join(meta.headings)

    # Origin metadata
    if meta.origin:
        if hasattr(meta.origin, "filename") and meta.origin.filename:
            result["origin_filename"] = meta.origin.filename
        if hasattr(meta.origin, "mimetype") and meta.origin.mimetype:
            result["origin_mimetype"] = meta.origin.mimetype

    # Doc item label: primary label from first doc_item
    if meta.doc_items:
        first_item = meta.doc_items[0]
        if hasattr(first_item, "label"):
            result["doc_item_label"] = str(first_item.label)

    return result


def chunk_text_fallback(
    text: str, chunk_size: int = 512, overlap: int = 50
) -> list[Chunk]:
    """Split text into fixed-size chunks with overlap (word-based fallback).

    Args:
        text: Document text to chunk
        chunk_size: Target tokens per chunk (approximated as words)
        overlap: Number of overlapping tokens between chunks
    """
    words = text.split()
    if not words:
        return []

    chunks = []
    start = 0
    index = 0

    while start < len(words):
        end = min(start + chunk_size, len(words))
        chunk_words = words[start:end]
        content = " ".join(chunk_words)

        chunks.append(
            Chunk(
                content=content,
                index=index,
                token_count=len(chunk_words),
            )
        )

        if end >= len(words):
            break

        start = end - overlap
        index += 1

    return chunks


# Backward compatibility alias
chunk_text = chunk_text_fallback
