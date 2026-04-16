from .openai_compat import OpenAICompatibleProvider


class VLLMProvider(OpenAICompatibleProvider):
    """Provider for vLLM (OpenAI-compatible API)."""

    def __init__(self, name: str, base_url: str, api_key: str = ""):
        super().__init__(
            name=name,
            provider_type_str="vllm",
            base_url=base_url,
            api_key=api_key,
        )
