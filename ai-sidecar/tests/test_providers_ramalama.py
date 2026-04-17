import pytest

from src.providers.ramalama import RamalamaProvider


@pytest.mark.asyncio
async def test_ramalama_provider_type():
    provider = RamalamaProvider(name="ramalama", base_url="http://ramalama:8080/v1")
    assert provider.provider_type == "ramalama"


@pytest.mark.asyncio
async def test_ramalama_inherits_openai_compat():
    """ramalama extends OpenAICompatibleProvider — should have all methods."""
    provider = RamalamaProvider(name="ramalama", base_url="http://ramalama:8080/v1")
    assert hasattr(provider, "chat")
    assert hasattr(provider, "chat_stream")
    assert hasattr(provider, "list_models")
    assert hasattr(provider, "health")
