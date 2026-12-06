from urllib.parse import quote, urlencode

from pydantic import field_validator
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

    # Database connection
    database_url: str = ""
    db_host: str = ""
    db_port: int = 5432
    db_name: str = ""
    db_user: str = ""
    db_password: str = ""
    db_sslmode: str = "require"

    # RAG embedding provider configuration
    rag_embedding_provider: str = "local"  # local or remote
    rag_local_backend: str = "onnx"  # onnx or torch
    rag_onnx_provider: str = "auto"  # auto|cpu|cuda|coreml|directml|rocm
    rag_embedding_model: str = "sentence-transformers/all-MiniLM-L6-v2"  # HuggingFace model name for local
    rag_embedding_base_url: str = ""  # Optional base URL for remote provider
    rag_embedding_remote_model: str = "text-embedding-3-small"  # Model name for remote
    rag_embedding_remote_dimension: int = 0  # 0 = derive from model name

    # Database pool configuration
    rag_db_pool_min: int = 2
    rag_db_pool_max: int = 10

    # Docling pipeline configuration
    rag_docling_ocr_enabled: bool = False
    rag_docling_table_mode: str = "fast"  # fast or accurate

    # Chunking configuration
    rag_chunking_strategy: str = "hybrid"  # hybrid, hierarchical, or word
    rag_chunk_max_tokens: int = 512
    rag_chunk_overlap: int = 50

    # Ingestion limits
    rag_max_file_size_mb: int = 100

    # Chunker tokenizer (defaults to embedding model for local, must be set for remote)
    rag_chunker_tokenizer: str = ""  # Empty = use rag_embedding_model

    @field_validator("rag_chunking_strategy")
    @classmethod
    def validate_chunking_strategy(cls, v: str) -> str:
        allowed = {"hybrid", "hierarchical", "word"}
        if v not in allowed:
            raise ValueError(
                f"rag_chunking_strategy must be one of {allowed}, got '{v}'"
            )
        return v

    model_config = {"env_prefix": "CHATPLATFORM_"}


def load_config() -> SidecarConfig:
    config = SidecarConfig()
    if not config.database_url and all(
        (config.db_host, config.db_name, config.db_user, config.db_password)
    ):
        url = (
            f"postgresql://{quote(config.db_user, safe='')}:"
            f"{quote(config.db_password, safe='')}@"
            f"{config.db_host}:{config.db_port}/"
            f"{quote(config.db_name, safe='')}?"
            f"{urlencode({'sslmode': config.db_sslmode})}"
        )
        return config.model_copy(update={"database_url": url})
    return config
