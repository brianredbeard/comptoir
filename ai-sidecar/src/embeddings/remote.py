import structlog
from openai import AsyncOpenAI

from .base import EmbeddingProvider

logger = structlog.get_logger()

# Known OpenAI embedding model dimensions
KNOWN_DIMENSIONS = {
    "text-embedding-3-small": 1536,
    "text-embedding-3-large": 3072,
    "text-embedding-ada-002": 1536,
}


class RemoteEmbeddingProvider(EmbeddingProvider):
    """Embedding via OpenAI-compatible API (OpenAI, Azure, vLLM)."""

    def __init__(
        self,
        api_key: str,
        model: str = "text-embedding-3-small",
        base_url: str | None = None,
        dimension: int | None = None,
    ):
        self._model = model
        self._client = AsyncOpenAI(api_key=api_key, base_url=base_url)

        # Derive dimension from model name or explicit override
        if dimension is not None:
            self._dimension = dimension
        elif model in KNOWN_DIMENSIONS:
            self._dimension = KNOWN_DIMENSIONS[model]
        else:
            raise ValueError(
                f"Unknown remote model '{model}'. "
                f"Set dimension explicitly via CHATPLATFORM_RAG_EMBEDDING_REMOTE_DIMENSION."
            )

    @property
    def dimension(self) -> int:
        return self._dimension

    @property
    def model_name(self) -> str:
        return self._model

    async def embed(self, texts: list[str]) -> list[list[float]]:
        if not texts:
            return []

        response = await self._client.embeddings.create(
            model=self._model,
            input=texts,
        )

        return [item.embedding for item in response.data]
