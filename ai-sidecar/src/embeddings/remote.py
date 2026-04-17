import structlog
from openai import AsyncOpenAI

from .base import EmbeddingProvider

logger = structlog.get_logger()


class RemoteEmbeddingProvider(EmbeddingProvider):
    """Embedding via OpenAI-compatible API (OpenAI, Azure, vLLM)."""

    def __init__(self, api_key: str, model: str = "text-embedding-3-small", base_url: str | None = None):
        self._model = model
        self._dimension = 1536  # default for text-embedding-3-small
        self._client = AsyncOpenAI(api_key=api_key, base_url=base_url)

    @property
    def dimension(self) -> int:
        return self._dimension

    async def embed(self, texts: list[str]) -> list[list[float]]:
        if not texts:
            return []

        response = await self._client.embeddings.create(
            model=self._model,
            input=texts,
        )

        return [item.embedding for item in response.data]
