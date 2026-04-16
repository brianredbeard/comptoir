import structlog

from .base import ModelInfo, Provider

logger = structlog.get_logger()


class ProviderRegistry:
    """Registry of configured AI providers."""

    def __init__(self):
        self._providers: dict[str, Provider] = {}

    def register(self, name: str, provider: Provider) -> None:
        self._providers[name] = provider
        logger.info("provider_registered", name=name, type=provider.provider_type)

    def get(self, name: str) -> Provider | None:
        return self._providers.get(name)

    def get_for_model(self, model_id: str) -> Provider | None:
        """Find provider that serves the given model ID."""
        # model_id format: "provider/model" or just "model"
        if "/" in model_id:
            provider_name = model_id.split("/")[0]
            return self._providers.get(provider_name)

        # Search all providers
        for provider in self._providers.values():
            return provider  # First registered provider as default

        return None

    async def list_all_models(self) -> list[ModelInfo]:
        """Aggregate models from all registered providers."""
        models = []
        for name, provider in self._providers.items():
            try:
                provider_models = await provider.list_models()
                models.extend(provider_models)
            except Exception as e:
                logger.error("list_models_failed", provider=name, error=str(e))
        return models

    async def health_check(self) -> dict[str, bool]:
        """Check health of all providers."""
        results = {}
        for name, provider in self._providers.items():
            results[name] = await provider.health()
        return results

    @property
    def providers(self) -> dict[str, Provider]:
        return dict(self._providers)
