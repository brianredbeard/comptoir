from pydantic_settings import BaseSettings


class SidecarConfig(BaseSettings):
    """Configuration loaded from environment variables with CHATPLATFORM_ prefix."""

    sidecar_port: int = 50052
    sidecar_log_level: str = "info"

    # Provider config is loaded dynamically from model_providers table or env
    # Individual provider API keys
    openai_api_key: str = ""
    anthropic_api_key: str = ""
    google_api_key: str = ""

    model_config = {"env_prefix": "CHATPLATFORM_"}


def load_config() -> SidecarConfig:
    return SidecarConfig()
