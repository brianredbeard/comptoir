import pytest

from src.providers.base import ChatChunk, ChatMessage, ChatResponse, ModelInfo, Provider
from src.providers.registry import ProviderRegistry


class MockProvider(Provider):
    """Mock provider for testing."""

    @property
    def provider_type(self) -> str:
        return "mock"

    async def chat(self, model, messages, **kwargs) -> ChatResponse:
        return ChatResponse(content="mock response", model=model)

    async def chat_stream(self, model, messages, **kwargs):
        yield ChatChunk(content="hello ", done=False)
        yield ChatChunk(content="world", done=True, model=model)

    async def list_models(self) -> list[ModelInfo]:
        return [ModelInfo(id="mock-1", name="Mock Model", provider="mock", provider_id="mock-1")]


class FailingProvider(Provider):
    @property
    def provider_type(self) -> str:
        return "failing"

    async def chat(self, model, messages, **kwargs):
        raise RuntimeError("provider error")

    async def chat_stream(self, model, messages, **kwargs):
        raise RuntimeError("provider error")

    async def list_models(self):
        raise RuntimeError("provider error")


@pytest.mark.asyncio
async def test_register_and_get_provider():
    registry = ProviderRegistry()
    provider = MockProvider()
    registry.register("test", provider)

    assert registry.get("test") is provider
    assert registry.get("nonexistent") is None


@pytest.mark.asyncio
async def test_list_all_models():
    registry = ProviderRegistry()
    registry.register("test", MockProvider())

    models = await registry.list_all_models()
    assert len(models) == 1
    assert models[0].id == "mock-1"
    assert models[0].provider == "mock"


@pytest.mark.asyncio
async def test_list_all_models_with_failing_provider():
    registry = ProviderRegistry()
    registry.register("good", MockProvider())
    registry.register("bad", FailingProvider())

    models = await registry.list_all_models()
    # Should return models from good provider, skip failing one
    assert len(models) == 1


@pytest.mark.asyncio
async def test_health_check():
    registry = ProviderRegistry()
    registry.register("good", MockProvider())
    registry.register("bad", FailingProvider())

    health = await registry.health_check()
    assert health["good"] is True
    assert health["bad"] is False


@pytest.mark.asyncio
async def test_config_loads():
    from src.config import load_config

    config = load_config()
    assert config.sidecar_port == 50052
