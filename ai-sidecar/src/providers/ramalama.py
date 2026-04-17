from .openai_compat import OpenAICompatibleProvider


class RamalamaProvider(OpenAICompatibleProvider):
    """Provider for ramalama (local models via OpenAI-compatible API)."""

    def __init__(self, name: str, base_url: str, api_key: str = ""):
        super().__init__(
            name=name,
            provider_type_str="ramalama",
            base_url=base_url,
            api_key=api_key,
        )
