from .openai_compat import OpenAICompatibleProvider


class OpenAIProvider(OpenAICompatibleProvider):
    """Provider for OpenAI API."""

    def __init__(self, name: str, api_key: str):
        super().__init__(
            name=name,
            provider_type_str="openai",
            api_key=api_key,
        )
