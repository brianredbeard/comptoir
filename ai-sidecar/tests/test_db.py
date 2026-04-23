import pytest
from unittest.mock import AsyncMock, MagicMock, patch

from src.db import create_db_pool, validate_embedding_dimension


@pytest.mark.unit
@patch("src.db.asyncpg.create_pool")
@patch("src.db.register_vector")
@pytest.mark.asyncio
async def test_create_db_pool_success(mock_register, mock_create_pool):
    """create_db_pool should return an asyncpg pool with pgvector registered."""
    mock_pool = MagicMock()

    # create_pool is an async function
    async def _mock_create_pool(*args, **kwargs):
        return mock_pool

    mock_create_pool.side_effect = _mock_create_pool

    pool = await create_db_pool(
        "postgresql://user:pass@localhost/db", min_size=2, max_size=10
    )

    assert pool == mock_pool
    mock_create_pool.assert_called_once()
    call_kwargs = mock_create_pool.call_args.kwargs
    assert call_kwargs["dsn"] == "postgresql://user:pass@localhost/db"
    assert call_kwargs["min_size"] == 2
    assert call_kwargs["max_size"] == 10
    assert "init" in call_kwargs


@pytest.mark.unit
@pytest.mark.asyncio
async def test_validate_embedding_dimension_match():
    """Validation should pass when provider dimension matches DB column."""
    mock_conn = AsyncMock()
    # pgvector stores dimension directly in atttypmod
    mock_conn.fetchval.return_value = 384

    mock_pool = MagicMock()
    mock_acquire = MagicMock()
    mock_acquire.__aenter__ = AsyncMock(return_value=mock_conn)
    mock_acquire.__aexit__ = AsyncMock(return_value=None)
    mock_pool.acquire = MagicMock(return_value=mock_acquire)

    # Should not raise
    await validate_embedding_dimension(mock_pool, expected_dim=384)


@pytest.mark.unit
@pytest.mark.asyncio
async def test_validate_embedding_dimension_mismatch():
    """Validation should raise RuntimeError when dimensions don't match."""
    mock_conn = AsyncMock()
    # pgvector stores dimension directly in atttypmod
    mock_conn.fetchval.return_value = 1536

    mock_pool = MagicMock()
    mock_acquire = MagicMock()
    mock_acquire.__aenter__ = AsyncMock(return_value=mock_conn)
    mock_acquire.__aexit__ = AsyncMock(return_value=None)
    mock_pool.acquire = MagicMock(return_value=mock_acquire)

    with pytest.raises(RuntimeError, match="Embedding dimension mismatch.*384.*1536"):
        await validate_embedding_dimension(mock_pool, expected_dim=384)


@pytest.mark.unit
@pytest.mark.asyncio
async def test_validate_embedding_dimension_1536():
    """Validation should pass for remote provider (1536 dims)."""
    mock_conn = AsyncMock()
    mock_conn.fetchval.return_value = 1536  # pgvector stores dimension directly

    mock_pool = MagicMock()
    mock_acquire = MagicMock()
    mock_acquire.__aenter__ = AsyncMock(return_value=mock_conn)
    mock_acquire.__aexit__ = AsyncMock(return_value=None)
    mock_pool.acquire = MagicMock(return_value=mock_acquire)

    # Should not raise
    await validate_embedding_dimension(mock_pool, expected_dim=1536)


@pytest.mark.unit
@pytest.mark.asyncio
async def test_validate_embedding_dimension_missing_column():
    """Validation should raise if embedding column not found."""
    mock_conn = AsyncMock()
    mock_conn.fetchval.return_value = None  # Column not found

    mock_pool = MagicMock()
    mock_acquire = MagicMock()
    mock_acquire.__aenter__ = AsyncMock(return_value=mock_conn)
    mock_acquire.__aexit__ = AsyncMock(return_value=None)
    mock_pool.acquire = MagicMock(return_value=mock_acquire)

    with pytest.raises(RuntimeError, match="embedding column not found"):
        await validate_embedding_dimension(mock_pool, expected_dim=384)
