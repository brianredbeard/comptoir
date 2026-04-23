import json
import structlog

from .chunker import Chunk, chunk_document, chunk_text_fallback
from .ingest import parse_document
from ..config import SidecarConfig

logger = structlog.get_logger()


class RAGPipeline:
    """Orchestrates document ingestion: parse → chunk → embed → store."""

    def __init__(self, embedding_provider, db_pool, config: SidecarConfig):
        self.embedding = embedding_provider
        self.db = db_pool
        self.config = config

    async def ingest(
        self, document_id: str, content: bytes, filename: str, mime_type: str
    ) -> int:
        """Ingest a document: parse → chunk → embed → store with metadata.

        Args:
            document_id: Document identifier
            content: Raw document bytes
            filename: Original filename
            mime_type: MIME type

        Returns:
            Number of chunks created
        """
        logger.info(
            "ingesting_document",
            document_id=document_id,
            filename=filename,
            mime_type=mime_type,
        )

        # Parse document to DoclingDocument (with OCR/table config)
        doc = await parse_document(
            content,
            filename,
            mime_type,
            ocr_enabled=self.config.rag_docling_ocr_enabled,
            table_mode=self.config.rag_docling_table_mode,
        )

        # Chunk the document using configured strategy
        strategy = self.config.rag_chunking_strategy
        if strategy == "word":
            chunks = chunk_text_fallback(
                doc.export_to_markdown(),
                chunk_size=self.config.rag_chunk_max_tokens,
                overlap=self.config.rag_chunk_overlap,
            )
        else:
            tokenizer_name = (
                self.config.rag_chunker_tokenizer or self.config.rag_embedding_model
            )
            chunks = chunk_document(
                doc,
                tokenizer_name=tokenizer_name,
                max_tokens=self.config.rag_chunk_max_tokens,
                strategy=strategy,
            )

        if not chunks:
            logger.warn("no_chunks_generated", document_id=document_id)
            return 0

        # Embed all chunks
        texts = [c.content for c in chunks]
        embeddings = await self.embedding.embed(texts)

        # Store in pgvector with metadata
        await self._store_chunks(document_id, chunks, embeddings)

        logger.info(
            "ingestion_complete", document_id=document_id, chunk_count=len(chunks)
        )
        return len(chunks)

    async def _store_chunks(
        self, document_id: str, chunks: list[Chunk], embeddings: list[list[float]]
    ):
        """Store chunks with embeddings and metadata in PostgreSQL pgvector."""
        if self.db is None:
            raise RuntimeError("Cannot store chunks: database connection not available")

        async with self.db.acquire() as conn:
            for chunk, embedding in zip(chunks, embeddings):
                # Convert metadata dict to JSONB (None → NULL)
                metadata_json = json.dumps(chunk.metadata) if chunk.metadata else None

                import numpy as np

                await conn.execute(
                    """
                    INSERT INTO document_chunks (document_id, chunk_index, content, embedding, token_count, metadata)
                    VALUES ($1, $2, $3, $4, $5, $6::jsonb)
                    """,
                    document_id,
                    chunk.index,
                    chunk.content,
                    np.array(embedding, dtype=np.float32),
                    chunk.token_count,
                    metadata_json,
                )
