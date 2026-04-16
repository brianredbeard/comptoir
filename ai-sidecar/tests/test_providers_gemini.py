import pytest

from src.providers.base import ChatMessage
from src.providers.gemini import GeminiProvider


@pytest.mark.asyncio
async def test_gemini_provider_type():
    provider = GeminiProvider(name="gemini", api_key="test-key")
    assert provider.provider_type == "gemini"


def test_gemini_build_contents():
    provider = GeminiProvider(name="gemini", api_key="test-key")

    messages = [
        ChatMessage(role="system", content="Be helpful"),  # should be skipped
        ChatMessage(role="user", content="Hello"),
        ChatMessage(role="assistant", content="Hi there"),
        ChatMessage(role="user", content="How are you?"),
    ]

    contents = provider._build_contents(messages)

    assert len(contents) == 3  # system skipped
    assert contents[0].role == "user"
    assert contents[0].parts[0].text == "Hello"
    assert contents[1].role == "model"  # assistant -> model
    assert contents[2].role == "user"


def test_gemini_build_contents_no_system():
    provider = GeminiProvider(name="gemini", api_key="test-key")

    messages = [
        ChatMessage(role="user", content="Hello"),
    ]

    contents = provider._build_contents(messages)
    assert len(contents) == 1
    assert contents[0].role == "user"
