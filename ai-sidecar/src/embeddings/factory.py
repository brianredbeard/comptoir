"""Factory for creating embedding providers from configuration."""

from ..config import SidecarConfig
from .base import EmbeddingProvider
from .local import LocalEmbeddingProvider
from .remote import RemoteEmbeddingProvider


def create_embedding_provider(config: SidecarConfig) -> EmbeddingProvider:
    """Create an embedding provider based on configuration.

    Args:
        config: Sidecar configuration

    Returns:
        EmbeddingProvider instance (Local or Remote)

    Raises:
        ValueError: If rag_embedding_provider is invalid
    """
    if config.rag_embedding_provider == "local":
        return LocalEmbeddingProvider(
            model_name=config.rag_embedding_model,
            backend=config.rag_local_backend,
            onnx_provider=config.rag_onnx_provider,
        )
    elif config.rag_embedding_provider == "remote":
        return RemoteEmbeddingProvider(
            api_key=config.openai_api_key,
            model=config.rag_embedding_remote_model,
            base_url=config.rag_embedding_base_url or None,
            dimension=config.rag_embedding_remote_dimension
            if config.rag_embedding_remote_dimension > 0
            else None,
        )
    else:
        raise ValueError(
            f"Invalid rag_embedding_provider: '{config.rag_embedding_provider}'. "
            f"Valid options: 'local', 'remote'"
        )
