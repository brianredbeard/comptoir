from typing import AsyncIterator

import structlog
from openai import AsyncOpenAI

from .base import ChatChunk, ChatMessage, ChatResponse, ModelInfo, Provider

logger = structlog.get_logger()


class OpenAICompatibleProvider(Provider):
    """Base provider for OpenAI-compatible APIs (OpenAI, vLLM)."""

    def __init__(self, name: str, provider_type_str: str, base_url: str | None = None, api_key: str = ""):
        self._name = name
        self._provider_type = provider_type_str
        self._client = AsyncOpenAI(
            base_url=base_url,
            api_key=api_key or "not-needed",
        )

    @property
    def provider_type(self) -> str:
        return self._provider_type

    async def chat(
        self,
        model: str,
        messages: list[ChatMessage],
        temperature: float | None = None,
        top_p: float | None = None,
        max_tokens: int | None = None,
        system_prompt: str | None = None,
    ) -> ChatResponse:
        oai_messages = self._build_messages(messages, system_prompt)
        kwargs = {"model": model, "messages": oai_messages}
        if temperature is not None:
            kwargs["temperature"] = temperature
        if top_p is not None:
            kwargs["top_p"] = top_p
        if max_tokens is not None:
            kwargs["max_tokens"] = max_tokens

        response = await self._client.chat.completions.create(**kwargs)

        return ChatResponse(
            content=response.choices[0].message.content or "",
            model=response.model,
            prompt_tokens=response.usage.prompt_tokens if response.usage else 0,
            completion_tokens=response.usage.completion_tokens if response.usage else 0,
            total_tokens=response.usage.total_tokens if response.usage else 0,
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
        oai_messages = self._build_messages(messages, system_prompt)
        kwargs = {"model": model, "messages": oai_messages, "stream": True}
        if temperature is not None:
            kwargs["temperature"] = temperature
        if top_p is not None:
            kwargs["top_p"] = top_p
        if max_tokens is not None:
            kwargs["max_tokens"] = max_tokens

        stream = await self._client.chat.completions.create(**kwargs)

        async for chunk in stream:
            if chunk.choices and chunk.choices[0].delta.content:
                yield ChatChunk(content=chunk.choices[0].delta.content)

            if chunk.choices and chunk.choices[0].finish_reason:
                yield ChatChunk(
                    content="",
                    done=True,
                    model=chunk.model or model,
                )

    async def list_models(self) -> list[ModelInfo]:
        try:
            response = await self._client.models.list()
            return [
                ModelInfo(
                    id=f"{self._name}/{m.id}",
                    name=m.id,
                    provider=self._provider_type,
                    provider_id=m.id,
                )
                for m in response.data
            ]
        except Exception as e:
            logger.error("list_models_failed", provider=self._name, error=str(e))
            return []

    def _build_messages(self, messages: list[ChatMessage], system_prompt: str | None) -> list[dict]:
        oai_messages = []
        if system_prompt:
            oai_messages.append({"role": "system", "content": system_prompt})
        for msg in messages:
            oai_messages.append({"role": msg.role, "content": msg.content})
        return oai_messages
