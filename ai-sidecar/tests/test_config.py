import os
import pytest
from pydantic import ValidationError

from src.config import load_config


@pytest.mark.unit
def test_load_config_defaults():
    """Test that config loads with default values when env vars not set."""
    # Clear relevant env vars
    for key in list(os.environ.keys()):
        if key.startswith("CHATPLATFORM_"):
            del os.environ[key]

    config = load_config()

    # Existing defaults
    assert config.sidecar_port == 50052
    assert config.sidecar_log_level == "info"

    # New RAG config defaults
    assert config.database_url == ""
    assert config.rag_embedding_provider == "local"
    assert config.rag_local_backend == "onnx"
    assert config.rag_onnx_provider == "auto"
    assert config.rag_embedding_model == "sentence-transformers/all-MiniLM-L6-v2"
    assert config.rag_embedding_base_url == ""
    assert config.rag_embedding_remote_model == "text-embedding-3-small"
    assert config.rag_db_pool_min == 2
    assert config.rag_db_pool_max == 10
    assert config.rag_embedding_remote_dimension == 0


@pytest.mark.unit
def test_load_config_from_env():
    """Test that config loads correctly from CHATPLATFORM_ prefixed env vars."""
    os.environ["CHATPLATFORM_DATABASE_URL"] = (
        "postgresql://test:test@localhost:5432/testdb"
    )
    os.environ["CHATPLATFORM_RAG_EMBEDDING_PROVIDER"] = "remote"
    os.environ["CHATPLATFORM_RAG_LOCAL_BACKEND"] = "torch"
    os.environ["CHATPLATFORM_RAG_ONNX_PROVIDER"] = "cuda"
    os.environ["CHATPLATFORM_RAG_EMBEDDING_MODEL"] = "custom-model"
    os.environ["CHATPLATFORM_RAG_EMBEDDING_REMOTE_MODEL"] = "text-embedding-3-large"
    os.environ["CHATPLATFORM_RAG_DB_POOL_MIN"] = "5"
    os.environ["CHATPLATFORM_RAG_DB_POOL_MAX"] = "20"
    os.environ["CHATPLATFORM_RAG_EMBEDDING_REMOTE_DIMENSION"] = "3072"

    config = load_config()

    assert config.database_url == "postgresql://test:test@localhost:5432/testdb"
    assert config.rag_embedding_provider == "remote"
    assert config.rag_local_backend == "torch"
    assert config.rag_onnx_provider == "cuda"
    assert config.rag_embedding_model == "custom-model"
    assert config.rag_embedding_remote_model == "text-embedding-3-large"
    assert config.rag_db_pool_min == 5
    assert config.rag_db_pool_max == 20
    assert config.rag_embedding_remote_dimension == 3072

    # Cleanup
    for key in [
        "CHATPLATFORM_DATABASE_URL",
        "CHATPLATFORM_RAG_EMBEDDING_PROVIDER",
        "CHATPLATFORM_RAG_LOCAL_BACKEND",
        "CHATPLATFORM_RAG_ONNX_PROVIDER",
        "CHATPLATFORM_RAG_EMBEDDING_MODEL",
        "CHATPLATFORM_RAG_EMBEDDING_REMOTE_MODEL",
        "CHATPLATFORM_RAG_DB_POOL_MIN",
        "CHATPLATFORM_RAG_DB_POOL_MAX",
        "CHATPLATFORM_RAG_EMBEDDING_REMOTE_DIMENSION",
    ]:
        os.environ.pop(key, None)


@pytest.mark.unit
def test_config_docling_options_defaults():
    """Docling config defaults are sensible for development."""
    config = load_config()

    assert config.rag_docling_ocr_enabled is False
    assert config.rag_docling_table_mode == "fast"
    assert config.rag_chunking_strategy == "hybrid"
    assert config.rag_chunk_max_tokens == 512
    assert config.rag_chunk_overlap == 50
    assert config.rag_max_file_size_mb == 100
    assert config.rag_chunker_tokenizer == ""


@pytest.mark.unit
def test_config_docling_options_from_env(monkeypatch):
    """Docling config options load from env vars."""
    monkeypatch.setenv("CHATPLATFORM_RAG_DOCLING_OCR_ENABLED", "true")
    monkeypatch.setenv("CHATPLATFORM_RAG_DOCLING_TABLE_MODE", "accurate")
    monkeypatch.setenv("CHATPLATFORM_RAG_CHUNKING_STRATEGY", "hierarchical")
    monkeypatch.setenv("CHATPLATFORM_RAG_CHUNK_MAX_TOKENS", "1024")
    monkeypatch.setenv("CHATPLATFORM_RAG_CHUNK_OVERLAP", "100")
    monkeypatch.setenv("CHATPLATFORM_RAG_MAX_FILE_SIZE_MB", "200")
    monkeypatch.setenv("CHATPLATFORM_RAG_CHUNKER_TOKENIZER", "custom-tokenizer")

    config = load_config()

    assert config.rag_docling_ocr_enabled is True
    assert config.rag_docling_table_mode == "accurate"
    assert config.rag_chunking_strategy == "hierarchical"
    assert config.rag_chunk_max_tokens == 1024
    assert config.rag_chunk_overlap == 100
    assert config.rag_max_file_size_mb == 200
    assert config.rag_chunker_tokenizer == "custom-tokenizer"


@pytest.mark.unit
def test_config_invalid_chunking_strategy_raises(monkeypatch):
    """Invalid chunking strategy raises validation error."""
    monkeypatch.setenv("CHATPLATFORM_RAG_CHUNKING_STRATEGY", "invalid_strategy")

    with pytest.raises(ValidationError, match="rag_chunking_strategy"):
        load_config()


@pytest.mark.unit
def test_database_url_from_shared_database_settings(monkeypatch):
    monkeypatch.delenv("CHATPLATFORM_DATABASE_URL", raising=False)
    monkeypatch.setenv("CHATPLATFORM_DB_HOST", "postgresql")
    monkeypatch.setenv("CHATPLATFORM_DB_PORT", "5432")
    monkeypatch.setenv("CHATPLATFORM_DB_NAME", "chatplatform")
    monkeypatch.setenv("CHATPLATFORM_DB_USER", "chatplatform")
    monkeypatch.setenv("CHATPLATFORM_DB_PASSWORD", "p@ss:/word")
    monkeypatch.setenv("CHATPLATFORM_DB_SSLMODE", "require")

    assert load_config().database_url == (
        "postgresql://chatplatform:p%40ss%3A%2Fword@postgresql:5432/chatplatform?sslmode=require"
    )


@pytest.mark.unit
def test_explicit_database_url_takes_precedence(monkeypatch):
    monkeypatch.setenv("CHATPLATFORM_DATABASE_URL", "postgresql://custom/db")
    monkeypatch.setenv("CHATPLATFORM_DB_HOST", "postgresql")
    assert load_config().database_url == "postgresql://custom/db"
