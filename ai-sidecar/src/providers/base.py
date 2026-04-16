from abc import ABC, abstractmethod
from dataclasses import dataclass
from typing import AsyncIterator


@dataclass
class ChatMessage:
    role: str
    content: str


@dataclass
class ChatResponse:
    content: str
    model: str
    prompt_tokens: int = 0
    completion_tokens: int = 0
    total_tokens: int = 0


@dataclass
class ChatChunk:
    content: str
    done: bool = False
    model: str = ""
    prompt_tokens: int = 0
    completion_tokens: int = 0
    total_tokens: int = 0


@dataclass
class ModelInfo:
    id: str
    name: str
    provider: str
    provider_id: str


class Provider(ABC):
    """Abstract base class for AI model providers."""

    @property
    @abstractmethod
    def provider_type(self) -> str:
        """Return provider type identifier (vllm, openai, anthropic, gemini)."""

    @abstractmethod
    async def chat(
        self,
        model: str,
        messages: list[ChatMessage],
        temperature: float | None = None,
        top_p: float | None = None,
        max_tokens: int | None = None,
        system_prompt: str | None = None,
    ) -> ChatResponse:
        """Send a chat request and return complete response."""

    @abstractmethod
    async def chat_stream(
        self,
        model: str,
        messages: list[ChatMessage],
        temperature: float | None = None,
        top_p: float | None = None,
        max_tokens: int | None = None,
        system_prompt: str | None = None,
    ) -> AsyncIterator[ChatChunk]:
        """Send a chat request and stream response chunks."""

    @abstractmethod
    async def list_models(self) -> list[ModelInfo]:
        """Return available models from this provider."""

    async def health(self) -> bool:
        """Check if provider is healthy. Default: try list_models."""
        try:
            await self.list_models()
            return True
        except Exception:
            return False
