from dataclasses import dataclass


@dataclass
class Chunk:
    content: str
    index: int
    token_count: int
    metadata: dict | None = None


def chunk_text(text: str, chunk_size: int = 512, overlap: int = 50) -> list[Chunk]:
    """Split text into fixed-size chunks with overlap.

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

        chunks.append(Chunk(
            content=content,
            index=index,
            token_count=len(chunk_words),
        ))

        if end >= len(words):
            break

        start = end - overlap
        index += 1

    return chunks
