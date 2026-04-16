from unittest.mock import AsyncMock, MagicMock, patch

import pytest

from src.providers.base import ChatMessage
from src.providers.openai import OpenAIProvider
from src.providers.vllm import VLLMProvider


def _mock_completion():
    """Create a mock chat completion response."""
    choice = MagicMock()
    choice.message.content = "Hello! I'm an AI assistant."
    choice.finish_reason = "stop"

    usage = MagicMock()
    usage.prompt_tokens = 10
    usage.completion_tokens = 8
    usage.total_tokens = 18

    response = MagicMock()
    response.choices = [choice]
    response.model = "gpt-4"
    response.usage = usage
    return response


def _mock_stream_chunks():
    """Create mock streaming chunks."""
    chunks = []

    chunk1 = MagicMock()
    chunk1.choices = [MagicMock()]
    chunk1.choices[0].delta.content = "Hello"
    chunk1.choices[0].finish_reason = None
    chunk1.model = "gpt-4"
    chunks.append(chunk1)

    chunk2 = MagicMock()
    chunk2.choices = [MagicMock()]
    chunk2.choices[0].delta.content = " world"
    chunk2.choices[0].finish_reason = None
    chunk2.model = "gpt-4"
    chunks.append(chunk2)

    chunk3 = MagicMock()
    chunk3.choices = [MagicMock()]
    chunk3.choices[0].delta.content = None
    chunk3.choices[0].finish_reason = "stop"
    chunk3.model = "gpt-4"
    chunks.append(chunk3)

    return chunks


def _mock_models_response():
    """Create mock models list response."""
    model = MagicMock()
    model.id = "gpt-4"

    response = MagicMock()
    response.data = [model]
    return response


@pytest.mark.asyncio
async def test_openai_chat():
    provider = OpenAIProvider(name="openai", api_key="test-key")
    provider._client = AsyncMock()
    provider._client.chat.completions.create = AsyncMock(return_value=_mock_completion())

    response = await provider.chat(
        model="gpt-4",
        messages=[ChatMessage(role="user", content="Hello")],
    )

    assert response.content == "Hello! I'm an AI assistant."
    assert response.model == "gpt-4"
    assert response.total_tokens == 18


@pytest.mark.asyncio
async def test_openai_chat_stream():
    provider = OpenAIProvider(name="openai", api_key="test-key")
    provider._client = AsyncMock()

    # Create async iterator from mock chunks
    async def mock_stream():
        for chunk in _mock_stream_chunks():
            yield chunk

    provider._client.chat.completions.create = AsyncMock(return_value=mock_stream())

    chunks = []
    async for chunk in provider.chat_stream(
        model="gpt-4",
        messages=[ChatMessage(role="user", content="Hello")],
    ):
        chunks.append(chunk)

    assert len(chunks) == 3  # "Hello", " world", done
    assert chunks[0].content == "Hello"
    assert chunks[1].content == " world"
    assert chunks[2].done is True


@pytest.mark.asyncio
async def test_openai_list_models():
    provider = OpenAIProvider(name="openai", api_key="test-key")
    provider._client = AsyncMock()
    provider._client.models.list = AsyncMock(return_value=_mock_models_response())

    models = await provider.list_models()
    assert len(models) == 1
    assert models[0].id == "openai/gpt-4"
    assert models[0].provider == "openai"


@pytest.mark.asyncio
async def test_vllm_provider_type():
    provider = VLLMProvider(name="vllm", base_url="http://vllm:8000/v1")
    assert provider.provider_type == "vllm"


@pytest.mark.asyncio
async def test_vllm_chat():
    provider = VLLMProvider(name="vllm", base_url="http://vllm:8000/v1")
    provider._client = AsyncMock()
    provider._client.chat.completions.create = AsyncMock(return_value=_mock_completion())

    response = await provider.chat(
        model="llama-3",
        messages=[ChatMessage(role="user", content="Hello")],
    )

    assert response.content == "Hello! I'm an AI assistant."


@pytest.mark.asyncio
async def test_system_prompt_prepended():
    provider = OpenAIProvider(name="openai", api_key="test-key")
    provider._client = AsyncMock()
    provider._client.chat.completions.create = AsyncMock(return_value=_mock_completion())

    await provider.chat(
        model="gpt-4",
        messages=[ChatMessage(role="user", content="Hello")],
        system_prompt="You are helpful.",
    )

    call_args = provider._client.chat.completions.create.call_args
    messages = call_args.kwargs["messages"]
    assert messages[0]["role"] == "system"
    assert messages[0]["content"] == "You are helpful."
    assert messages[1]["role"] == "user"
