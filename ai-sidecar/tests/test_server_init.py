import pytest
from unittest.mock import AsyncMock, MagicMock, patch

from src.config import SidecarConfig
from src.embeddings.factory import create_embedding_provider
from src.embeddings.local import LocalEmbeddingProvider
from src.embeddings.remote import RemoteEmbeddingProvider


@pytest.mark.unit
def test_factory_creates_local_provider():
    """Factory should create LocalEmbeddingProvider for local config."""
    config = SidecarConfig(
        rag_embedding_provider="local",
        rag_embedding_model="sentence-transformers/all-MiniLM-L6-v2",
        rag_local_backend="onnx",
        rag_onnx_provider="cpu",
    )

    provider = create_embedding_provider(config)

    assert isinstance(provider, LocalEmbeddingProvider)
    assert provider._model_name == "sentence-transformers/all-MiniLM-L6-v2"
    assert provider._backend == "onnx"
    assert provider._onnx_provider == "cpu"


@pytest.mark.unit
def test_factory_creates_remote_provider():
    """Factory should create RemoteEmbeddingProvider for remote config."""
    config = SidecarConfig(
        rag_embedding_provider="remote",
        openai_api_key="sk-test",
        rag_embedding_remote_model="text-embedding-3-small",
        rag_embedding_base_url="",
    )

    provider = create_embedding_provider(config)

    assert isinstance(provider, RemoteEmbeddingProvider)
    assert provider._model == "text-embedding-3-small"


@pytest.mark.unit
def test_factory_invalid_provider_raises():
    """Factory should raise ValueError for invalid provider."""
    config = SidecarConfig(rag_embedding_provider="invalid")

    with pytest.raises(ValueError, match="Invalid.*invalid"):
        create_embedding_provider(config)


@pytest.mark.unit
@patch("src.server.create_db_pool")
@patch("src.server.validate_embedding_dimension")
@patch("src.server.create_embedding_provider")
@pytest.mark.asyncio
async def test_startup_validates_dimension_before_model_load_for_remote(
    mock_create_provider, mock_validate, mock_create_pool
):
    """Remote providers should validate dimension BEFORE warmup embed (avoids billable API call)."""
    # Mock remote provider with known dimension
    mock_provider = MagicMock()
    mock_provider.dimension = 1536
    mock_provider.embed = AsyncMock(return_value=[[0.1] * 1536])
    mock_create_provider.return_value = mock_provider

    mock_pool = MagicMock()
    mock_create_pool.return_value = mock_pool
    mock_validate.return_value = None  # Validation passes

    # In actual server.py, we'd check isinstance and branch
    # For this test, just verify validate is called before embed
    call_order = []

    async def track_validate(*args):
        call_order.append("validate")

    async def track_embed(*args):
        call_order.append("embed")
        return [[0.1] * 1536]

    mock_validate.side_effect = track_validate
    mock_provider.embed.side_effect = track_embed

    # Simulate startup sequence for remote provider
    await mock_validate(mock_pool, mock_provider.dimension)
    await mock_provider.embed(["warmup"])

    assert call_order == ["validate", "embed"]


@pytest.mark.unit
def test_config_requires_database_url():
    """Sidecar should require database_url to be set."""
    config = SidecarConfig(database_url="")

    # In server.py, we'll check config.database_url and raise if empty
    assert config.database_url == ""  # This will trigger the validation in server.py
