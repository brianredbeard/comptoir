import pytest
from unittest.mock import AsyncMock, MagicMock, patch

from src.embeddings.local import LocalEmbeddingProvider


@pytest.mark.unit
@patch("src.embeddings.onnx_providers.resolve_onnx_provider")
@patch("sentence_transformers.SentenceTransformer")
@pytest.mark.asyncio
async def test_local_provider_onnx_backend(mock_st_class, mock_resolve):
    """LocalEmbeddingProvider should use ONNX backend by default."""
    mock_resolve.return_value = "CoreMLExecutionProvider"

    # Mock numpy arrays with tolist() method
    mock_emb1 = MagicMock()
    mock_emb1.tolist.return_value = [0.1] * 384
    mock_emb2 = MagicMock()
    mock_emb2.tolist.return_value = [0.2] * 384

    mock_model = MagicMock()
    mock_model.get_sentence_embedding_dimension.return_value = 384
    mock_model.encode.return_value = [mock_emb1, mock_emb2]
    mock_st_class.return_value = mock_model

    provider = LocalEmbeddingProvider(
        model_name="all-MiniLM-L6-v2", backend="onnx", onnx_provider="auto"
    )
    embeddings = await provider.embed(["text1", "text2"])

    # Verify SentenceTransformer called with ONNX backend
    mock_st_class.assert_called_once_with(
        "all-MiniLM-L6-v2",
        backend="onnx",
        model_kwargs={"provider": "CoreMLExecutionProvider"},
    )

    # Verify embeddings returned
    assert len(embeddings) == 2
    assert len(embeddings[0]) == 384

    # Verify dimension is dynamically retrieved
    assert provider.dimension == 384


@pytest.mark.unit
@patch("sentence_transformers.SentenceTransformer")
@pytest.mark.asyncio
async def test_local_provider_torch_backend(mock_st_class):
    """LocalEmbeddingProvider should support torch backend fallback."""
    # Mock numpy array with tolist() method
    mock_emb = MagicMock()
    mock_emb.tolist.return_value = [0.3] * 384

    mock_model = MagicMock()
    mock_model.get_sentence_embedding_dimension.return_value = 384
    mock_model.encode.return_value = [mock_emb]
    mock_st_class.return_value = mock_model

    provider = LocalEmbeddingProvider(model_name="all-MiniLM-L6-v2", backend="torch")
    embeddings = await provider.embed(["text"])

    # Verify SentenceTransformer called WITHOUT backend kwarg for torch
    mock_st_class.assert_called_once_with("all-MiniLM-L6-v2")

    assert len(embeddings) == 1
    assert provider.dimension == 384


@pytest.mark.unit
@patch("src.embeddings.onnx_providers.resolve_onnx_provider")
@patch("sentence_transformers.SentenceTransformer")
@pytest.mark.asyncio
async def test_local_provider_onnx_init_failure_raises(mock_st_class, mock_resolve):
    """ONNX initialization failure should raise, not fall back to torch."""
    mock_resolve.return_value = "CUDAExecutionProvider"
    mock_st_class.side_effect = RuntimeError("ONNX export failed")

    provider = LocalEmbeddingProvider(model_name="custom-model", backend="onnx")

    with pytest.raises(RuntimeError, match="ONNX backend initialization failed"):
        await provider.embed(["test"])


@pytest.mark.unit
@pytest.mark.asyncio
async def test_local_provider_empty_input():
    """Empty input should return empty list."""
    provider = LocalEmbeddingProvider(model_name="all-MiniLM-L6-v2")
    embeddings = await provider.embed([])

    assert embeddings == []


@pytest.mark.unit
def test_remote_provider_known_model_dimension():
    """RemoteEmbeddingProvider should derive dimension from known model names."""
    from src.embeddings.remote import RemoteEmbeddingProvider

    provider_small = RemoteEmbeddingProvider(
        api_key="sk-test", model="text-embedding-3-small"
    )
    assert provider_small.dimension == 1536

    provider_large = RemoteEmbeddingProvider(
        api_key="sk-test", model="text-embedding-3-large"
    )
    assert provider_large.dimension == 3072

    provider_ada = RemoteEmbeddingProvider(
        api_key="sk-test", model="text-embedding-ada-002"
    )
    assert provider_ada.dimension == 1536


@pytest.mark.unit
def test_remote_provider_unknown_model_with_explicit_dimension():
    """Unknown model with explicit dimension should work."""
    from src.embeddings.remote import RemoteEmbeddingProvider

    provider = RemoteEmbeddingProvider(
        api_key="sk-test", model="custom-model", dimension=768
    )
    assert provider.dimension == 768


@pytest.mark.unit
def test_remote_provider_unknown_model_without_dimension_raises():
    """Unknown model without explicit dimension should raise ValueError."""
    from src.embeddings.remote import RemoteEmbeddingProvider

    with pytest.raises(ValueError, match="Unknown remote model.*custom-model"):
        RemoteEmbeddingProvider(api_key="sk-test", model="custom-model")


@pytest.mark.unit
@patch("src.embeddings.remote.AsyncOpenAI")
@pytest.mark.asyncio
async def test_remote_provider_embed(mock_openai_class):
    """RemoteEmbeddingProvider should call OpenAI API and return embeddings."""
    from src.embeddings.remote import RemoteEmbeddingProvider

    # Mock OpenAI client response
    mock_client = AsyncMock()
    mock_response = MagicMock()
    mock_response.data = [
        MagicMock(embedding=[0.1] * 1536),
        MagicMock(embedding=[0.2] * 1536),
    ]
    mock_client.embeddings.create = AsyncMock(return_value=mock_response)
    mock_openai_class.return_value = mock_client

    provider = RemoteEmbeddingProvider(
        api_key="sk-test", model="text-embedding-3-small"
    )
    embeddings = await provider.embed(["text1", "text2"])

    assert len(embeddings) == 2
    assert len(embeddings[0]) == 1536
    mock_client.embeddings.create.assert_called_once_with(
        model="text-embedding-3-small",
        input=["text1", "text2"],
    )


@pytest.mark.unit
@pytest.mark.asyncio
async def test_remote_provider_empty_input():
    """RemoteEmbeddingProvider should handle empty input."""
    from src.embeddings.remote import RemoteEmbeddingProvider

    provider = RemoteEmbeddingProvider(
        api_key="sk-test", model="text-embedding-3-small"
    )
    embeddings = await provider.embed([])

    assert embeddings == []
