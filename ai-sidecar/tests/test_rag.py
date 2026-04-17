import pytest

from src.rag.chunker import chunk_text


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
