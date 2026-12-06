from pydantic import AliasChoices, Field, field_validator
from pydantic_settings import BaseSettings


class SidecarConfig(BaseSettings):
    """Configuration loaded from environment variables with CHATPLATFORM_ prefix."""

    sidecar_port: int = 50052
    sidecar_log_level: str = "info"

    # Service-to-service security (N1). In multi-pod/container deployments the
    # API reaches the sidecar over the pod network, so it must listen on a
    # routable interface; isolation is enforced by NetworkPolicy + not
    # host-publishing the port + mandatory auth (token/mTLS below). Set to
    # 127.0.0.1 only for same-host/same-pod deployments.
    sidecar_bind_addr: str = "0.0.0.0"
    # Shared-secret token required in gRPC metadata ("x-sidecar-token"). Empty
    # only permitted alongside mTLS; otherwise the server refuses to start.
    sidecar_auth_token: str = ""
    # mTLS: when cert+key are set the server serves TLS; when client CA is also
    # set it requires and verifies a client certificate (mutual TLS).
    # Accept both the documented historical *_PATH names and the coded *_FILE
    # names. Previously the docs used *_PATH while pydantic only read *_FILE,
    # silently disabling TLS.
    sidecar_tls_cert_file: str = Field(
        default="",
        validation_alias=AliasChoices(
            "CHATPLATFORM_SIDECAR_TLS_CERT_FILE",
            "CHATPLATFORM_SIDECAR_TLS_CERT_PATH",
        ),
    )
    sidecar_tls_key_file: str = Field(
        default="",
        validation_alias=AliasChoices(
            "CHATPLATFORM_SIDECAR_TLS_KEY_FILE",
            "CHATPLATFORM_SIDECAR_TLS_KEY_PATH",
        ),
    )
    sidecar_tls_client_ca_file: str = Field(
        default="",
        validation_alias=AliasChoices(
            "CHATPLATFORM_SIDECAR_TLS_CLIENT_CA_FILE",
            "CHATPLATFORM_SIDECAR_TLS_CLIENT_CA_PATH",
        ),
    )

    # Request caps (defense against resource exhaustion / quota abuse)
    rag_max_retrieve_limit: int = 50
    rag_max_embed_batch: int = 128

    # Provider config is loaded dynamically from model_providers table or env
    # Individual provider API keys
    openai_api_key: str = ""
    anthropic_api_key: str = ""
    google_api_key: str = ""

    # Database connection
    database_url: str = ""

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

    model_config = {"env_prefix": "CHATPLATFORM_", "populate_by_name": True}


def load_config() -> SidecarConfig:
    return SidecarConfig()


def validate_transport_security(config: SidecarConfig) -> tuple[bool, bool]:
    """Return (tls_enabled, mtls_enabled), refusing authless configurations.

    A server certificate/key pair provides confidentiality but not client
    authentication; without a token the sidecar must require a verified client
    certificate.
    """
    tls_enabled = bool(config.sidecar_tls_cert_file and config.sidecar_tls_key_file)
    mtls_enabled = tls_enabled and bool(config.sidecar_tls_client_ca_file)
    if not config.sidecar_auth_token and not mtls_enabled:
        raise RuntimeError(
            "sidecar refuses to start without authentication: set "
            "CHATPLATFORM_SIDECAR_AUTH_TOKEN or configure mTLS with "
            "CHATPLATFORM_SIDECAR_TLS_CLIENT_CA_FILE."
        )
    return tls_enabled, mtls_enabled
