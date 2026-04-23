import structlog

from .base import EmbeddingProvider
from .onnx_providers import resolve_onnx_provider

logger = structlog.get_logger()


class LocalEmbeddingProvider(EmbeddingProvider):
    """Embedding via sentence-transformers with ONNX backend (hardware-agnostic)."""

    def __init__(
        self,
        model_name: str = "all-MiniLM-L6-v2",
        backend: str = "onnx",
        onnx_provider: str = "auto",
    ):
        self._model_name = model_name
        self._backend = backend
        self._onnx_provider = onnx_provider
        self._model = None
        self._dimension = 384  # default for all-MiniLM-L6-v2, updated after load

    def _load_model(self):
        if self._model is None:
            try:
                from sentence_transformers import SentenceTransformer

                if self._backend == "onnx":
                    provider = resolve_onnx_provider(self._onnx_provider)
                    try:
                        self._model = SentenceTransformer(
                            self._model_name,
                            backend="onnx",
                            model_kwargs={"provider": provider},
                        )
                        logger.info(
                            "loaded_local_embedding_model",
                            model=self._model_name,
                            backend="onnx",
                            provider=provider,
                        )
                    except Exception as e:
                        logger.error(
                            "onnx_backend_init_failed",
                            model=self._model_name,
                            error=str(e),
                        )
                        raise RuntimeError(
                            f"ONNX backend initialization failed for model {self._model_name}. "
                            f"Set CHATPLATFORM_RAG_LOCAL_BACKEND=torch to use PyTorch fallback "
                            f"(requires reindex if switching from ONNX)."
                        ) from e
                else:  # torch backend
                    self._model = SentenceTransformer(self._model_name)
                    logger.info(
                        "loaded_local_embedding_model",
                        model=self._model_name,
                        backend="torch",
                    )

                # Get actual dimension from loaded model
                self._dimension = self._model.get_sentence_embedding_dimension()
                logger.info("embedding_dimension_detected", dim=self._dimension)

            except ImportError:
                raise RuntimeError(
                    "sentence-transformers not installed. "
                    "Install with: pip install sentence-transformers"
                )

    @property
    def dimension(self) -> int:
        return self._dimension

    @property
    def model_name(self) -> str:
        return self._model_name

    async def embed(self, texts: list[str]) -> list[list[float]]:
        if not texts:
            return []

        self._load_model()
        embeddings = self._model.encode(texts, show_progress_bar=False)
        return [emb.tolist() for emb in embeddings]
