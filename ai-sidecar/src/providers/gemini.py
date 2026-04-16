from typing import AsyncIterator

import structlog
from google import genai
from google.genai.types import Content, GenerateContentConfig, Part

from .base import ChatChunk, ChatMessage, ChatResponse, ModelInfo, Provider

logger = structlog.get_logger()


class GeminiProvider(Provider):
    """Provider for Google Gemini API using google-genai SDK."""

    def __init__(self, name: str, api_key: str):
        self._name = name
        self._client = genai.Client(api_key=api_key)

    @property
    def provider_type(self) -> str:
        return "gemini"

    async def chat(
        self,
        model: str,
        messages: list[ChatMessage],
        temperature: float | None = None,
        top_p: float | None = None,
        max_tokens: int | None = None,
        system_prompt: str | None = None,
    ) -> ChatResponse:
        contents = self._build_contents(messages)
        config = GenerateContentConfig()
        if temperature is not None:
            config.temperature = temperature
        if top_p is not None:
            config.top_p = top_p
        if max_tokens is not None:
            config.max_output_tokens = max_tokens
        if system_prompt:
            config.system_instruction = system_prompt

        response = await self._client.aio.models.generate_content(
            model=model,
            contents=contents,
            config=config,
        )

        text = response.text or ""
        usage = response.usage_metadata

        return ChatResponse(
            content=text,
            model=model,
            prompt_tokens=usage.prompt_token_count if usage else 0,
            completion_tokens=usage.candidates_token_count if usage else 0,
            total_tokens=usage.total_token_count if usage else 0,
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
        contents = self._build_contents(messages)
        config = GenerateContentConfig()
        if temperature is not None:
            config.temperature = temperature
        if top_p is not None:
            config.top_p = top_p
        if max_tokens is not None:
            config.max_output_tokens = max_tokens
        if system_prompt:
            config.system_instruction = system_prompt

        async for chunk in self._client.aio.models.generate_content_stream(
            model=model,
            contents=contents,
            config=config,
        ):
            if chunk.text:
                yield ChatChunk(content=chunk.text)

        yield ChatChunk(content="", done=True, model=model)

    async def list_models(self) -> list[ModelInfo]:
        models = []
        async for m in self._client.aio.models.list():
            models.append(ModelInfo(
                id=f"{self._name}/{m.name}",
                name=m.display_name or m.name,
                provider="gemini",
                provider_id=m.name,
            ))
        return models

    def _build_contents(self, messages: list[ChatMessage]) -> list[Content]:
        """Convert messages to Gemini format. Skip system messages."""
        contents = []
        for msg in messages:
            if msg.role == "system":
                continue
            role = "user" if msg.role == "user" else "model"
            contents.append(Content(role=role, parts=[Part(text=msg.content)]))
        return contents
