from unittest.mock import AsyncMock, MagicMock

import pytest

from src.providers.anthropic import AnthropicProvider
from src.providers.base import ChatMessage


def _mock_anthropic_response():
    text_block = MagicMock()
    text_block.type = "text"
    text_block.text = "I'm Claude."

    usage = MagicMock()
    usage.input_tokens = 12
    usage.output_tokens = 5

    response = MagicMock()
    response.content = [text_block]
    response.model = "claude-sonnet-4-20250514"
    response.usage = usage
    return response


@pytest.mark.asyncio
async def test_anthropic_chat():
    provider = AnthropicProvider(name="anthropic", api_key="test-key")
    provider._client = AsyncMock()
    provider._client.messages.create = AsyncMock(return_value=_mock_anthropic_response())

    response = await provider.chat(
        model="claude-sonnet-4-20250514",
        messages=[ChatMessage(role="user", content="Hello")],
    )

    assert response.content == "I'm Claude."
    assert response.model == "claude-sonnet-4-20250514"
    assert response.total_tokens == 17


@pytest.mark.asyncio
async def test_anthropic_system_prompt_separated():
    provider = AnthropicProvider(name="anthropic", api_key="test-key")
    provider._client = AsyncMock()
    provider._client.messages.create = AsyncMock(return_value=_mock_anthropic_response())

    await provider.chat(
        model="claude-sonnet-4-20250514",
        messages=[ChatMessage(role="user", content="Hello")],
        system_prompt="You are helpful.",
    )

    call_kwargs = provider._client.messages.create.call_args.kwargs
    assert call_kwargs["system"] == "You are helpful."
    # System prompt should NOT be in messages
    assert all(m["role"] != "system" for m in call_kwargs["messages"])


@pytest.mark.asyncio
async def test_anthropic_list_models():
    provider = AnthropicProvider(name="anthropic", api_key="test-key")
    models = await provider.list_models()
    assert len(models) >= 3
    assert any("claude" in m.provider_id for m in models)
    assert all(m.provider == "anthropic" for m in models)


@pytest.mark.asyncio
async def test_anthropic_message_format_conversion():
    """System messages in the message list are extracted to the system parameter."""
    provider = AnthropicProvider(name="anthropic", api_key="test-key")

    messages = [
        ChatMessage(role="system", content="Be brief."),
        ChatMessage(role="user", content="Hello"),
    ]
    anthropic_msgs, system = provider._build_messages(messages, None)

    assert system == "Be brief."
    assert len(anthropic_msgs) == 1
    assert anthropic_msgs[0]["role"] == "user"
