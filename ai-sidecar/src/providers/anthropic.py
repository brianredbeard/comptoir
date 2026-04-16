from typing import AsyncIterator

import structlog
from anthropic import AsyncAnthropic

from .base import ChatChunk, ChatMessage, ChatResponse, ModelInfo, Provider

logger = structlog.get_logger()

# Known Anthropic models
ANTHROPIC_MODELS = [
    ("claude-sonnet-4-20250514", "Claude Sonnet 4"),
    ("claude-haiku-4-20250414", "Claude Haiku 4"),
    ("claude-opus-4-20250514", "Claude Opus 4"),
]


class AnthropicProvider(Provider):
    """Provider for Anthropic API. Maps between common format and Anthropic's message format."""

    def __init__(self, name: str, api_key: str):
        self._name = name
        self._client = AsyncAnthropic(api_key=api_key)

    @property
    def provider_type(self) -> str:
        return "anthropic"

    async def chat(
        self,
        model: str,
        messages: list[ChatMessage],
        temperature: float | None = None,
        top_p: float | None = None,
        max_tokens: int | None = None,
        system_prompt: str | None = None,
    ) -> ChatResponse:
        anthropic_messages, system = self._build_messages(messages, system_prompt)
        kwargs = {
            "model": model,
            "messages": anthropic_messages,
            "max_tokens": max_tokens or 4096,
        }
        if system:
            kwargs["system"] = system
        if temperature is not None:
            kwargs["temperature"] = temperature
        if top_p is not None:
            kwargs["top_p"] = top_p

        response = await self._client.messages.create(**kwargs)

        content = ""
        for block in response.content:
            if block.type == "text":
                content += block.text

        return ChatResponse(
            content=content,
            model=response.model,
            prompt_tokens=response.usage.input_tokens,
            completion_tokens=response.usage.output_tokens,
            total_tokens=response.usage.input_tokens + response.usage.output_tokens,
        )

    async def chat_stream(
        self,
        model: str,
        messages: list[ChatMessage],
        temperature: float | None = None,
        top_p: float | None = None,
        max_tokens: int | None = None,
        system_prompt: str | None = None,
    ) -> AsyncIterator[ChatChunk]:
        anthropic_messages, system = self._build_messages(messages, system_prompt)
        kwargs = {
            "model": model,
            "messages": anthropic_messages,
            "max_tokens": max_tokens or 4096,
        }
        if system:
            kwargs["system"] = system
        if temperature is not None:
            kwargs["temperature"] = temperature
        if top_p is not None:
            kwargs["top_p"] = top_p

        async with self._client.messages.stream(**kwargs) as stream:
            async for text in stream.text_stream:
                yield ChatChunk(content=text)

            # Final chunk with usage
            message = await stream.get_final_message()
            yield ChatChunk(
                content="",
                done=True,
                model=message.model,
                prompt_tokens=message.usage.input_tokens,
                completion_tokens=message.usage.output_tokens,
                total_tokens=message.usage.input_tokens + message.usage.output_tokens,
            )

    async def list_models(self) -> list[ModelInfo]:
        return [
            ModelInfo(
                id=f"{self._name}/{model_id}",
                name=display_name,
                provider="anthropic",
                provider_id=model_id,
            )
            for model_id, display_name in ANTHROPIC_MODELS
        ]

    def _build_messages(
        self, messages: list[ChatMessage], system_prompt: str | None
    ) -> tuple[list[dict], str | None]:
        """Convert to Anthropic format. System prompt is separate, not in messages."""
        system = system_prompt
        anthropic_messages = []

        for msg in messages:
            if msg.role == "system":
                system = msg.content
            else:
                anthropic_messages.append({"role": msg.role, "content": msg.content})

        return anthropic_messages, system
