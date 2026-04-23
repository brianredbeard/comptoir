"""Database pool initialization and validation for pgvector."""

import asyncpg
import structlog
from pgvector.asyncpg import register_vector

logger = structlog.get_logger()


async def create_db_pool(database_url: str, min_size: int, max_size: int):
    """Create asyncpg connection pool with pgvector type registration.

    Args:
        database_url: PostgreSQL connection string
        min_size: Minimum pool size
        max_size: Maximum pool size

    Returns:
        asyncpg pool with pgvector registered on all connections
    """

    async def init_connection(conn):
        """Initialize pgvector on each connection."""
        await register_vector(conn)

    pool = await asyncpg.create_pool(
        dsn=database_url, min_size=min_size, max_size=max_size, init=init_connection
    )

    logger.info("db_pool_created", min_size=min_size, max_size=max_size)
    return pool


async def validate_embedding_dimension(pool, expected_dim: int):
    """Validate that the DB embedding column dimension matches the provider.

    Args:
        pool: asyncpg connection pool
        expected_dim: Expected embedding dimension from provider

    Raises:
        RuntimeError: If dimensions don't match
    """
    async with pool.acquire() as conn:
        # Query the vector column's dimension
        # pgvector stores dimension directly in atttypmod (no offset)
        atttypmod = await conn.fetchval(
            """
            SELECT atttypmod
            FROM pg_attribute
            WHERE attrelid = 'document_chunks'::regclass
              AND attname = 'embedding'
            """
        )

        if atttypmod is None or atttypmod < 0:
            raise RuntimeError("document_chunks.embedding column not found in database")

        db_dim = atttypmod

        if db_dim != expected_dim:
            raise RuntimeError(
                f"Embedding dimension mismatch: provider produces {expected_dim}-dim vectors "
                f"but DB column is vector({db_dim}). To fix: apply the dimension migration "
                f"with the target dimension, then reindex all documents."
            )

        logger.info("embedding_dimension_validated", expected=expected_dim, db=db_dim)
