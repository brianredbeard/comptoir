import structlog

from .chunker import Chunk, chunk_text

logger = structlog.get_logger()


class RAGPipeline:
    """Orchestrates document ingestion: parse → chunk → embed → store."""

    def __init__(self, embedding_provider, db_pool):
        self.embedding = embedding_provider
        self.db = db_pool

    async def ingest(self, document_id: str, content: str, filename: str) -> int:
        """Ingest a document: chunk, embed, store vectors."""
        logger.info("ingesting_document", document_id=document_id, filename=filename)

        # Chunk the text
        chunks = chunk_text(content)
        if not chunks:
            logger.warn("no_chunks_generated", document_id=document_id)
            return 0

        # Embed all chunks
        texts = [c.content for c in chunks]
        embeddings = await self.embedding.embed(texts)

        # Store in pgvector
        await self._store_chunks(document_id, chunks, embeddings)

        logger.info("ingestion_complete", document_id=document_id, chunk_count=len(chunks))
        return len(chunks)

    async def _store_chunks(self, document_id: str, chunks: list[Chunk], embeddings: list[list[float]]):
        """Store chunks with embeddings in PostgreSQL pgvector."""
        if self.db is None:
            logger.warn("no_db_connection", msg="skipping storage")
            return

        async with self.db.acquire() as conn:
            for chunk, embedding in zip(chunks, embeddings):
                await conn.execute(
                    """
                    INSERT INTO document_chunks (document_id, chunk_index, content, embedding, token_count)
                    VALUES ($1, $2, $3, $4::vector, $5)
                    """,
                    document_id, chunk.index, chunk.content, str(embedding), chunk.token_count,
                )
