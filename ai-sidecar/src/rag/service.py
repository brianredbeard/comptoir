import sys
from pathlib import Path

import grpc
import structlog

sys.path.insert(0, str(Path(__file__).parent.parent.parent / "proto"))

from chatplatform.rag.v1 import rag_pb2, rag_pb2_grpc  # noqa: E402

from .pipeline import RAGPipeline  # noqa: E402
from .retriever import Retriever  # noqa: E402

logger = structlog.get_logger()


class RAGServicer(rag_pb2_grpc.RAGServiceServicer):
    """gRPC servicer for RAGService."""

    def __init__(
        self,
        pipeline: RAGPipeline,
        retriever: Retriever,
        embedding_provider,
        db_pool=None,
        config=None,
    ):
        self.pipeline = pipeline
        self.retriever = retriever
        self.embedding = embedding_provider
        self.db = db_pool
        self.config = config

    async def IngestDocument(self, request, context):
        try:
            # File size validation
            if self.config and self.config.rag_max_file_size_mb > 0:
                max_bytes = self.config.rag_max_file_size_mb * 1024 * 1024
                if len(request.content) > max_bytes:
                    context.set_code(grpc.StatusCode.INVALID_ARGUMENT)
                    context.set_details(
                        f"File exceeds maximum size of {self.config.rag_max_file_size_mb}MB"
                    )
                    return rag_pb2.IngestDocumentResponse()

            # Pass raw bytes to pipeline (no UTF-8 decode)
            chunk_count = await self.pipeline.ingest(
                document_id=request.document_id,
                content=request.content,
                filename=request.filename,
                mime_type=request.mime_type,
            )

            return rag_pb2.IngestDocumentResponse(
                document_id=request.document_id,
                chunk_count=chunk_count,
                status="ready" if chunk_count > 0 else "error",
            )
        except Exception:
            logger.exception("ingest_failed", document_id=request.document_id)
            raise

    async def Retrieve(self, request, context):
        # N1: workspace scoping is mandatory — a caller must not search across all
        # tenants' chunks.
        if not request.HasField("workspace_id") or not request.workspace_id:
            await context.abort(
                grpc.StatusCode.INVALID_ARGUMENT, "workspace_id is required"
            )

        # Cap the retrieval limit to bound work per request.
        max_limit = self.config.rag_max_retrieve_limit if self.config else 50
        limit = request.limit if request.limit > 0 else 5
        if limit > max_limit:
            limit = max_limit

        # Extract metadata_filter if provided
        metadata_filter = (
            dict(request.metadata_filter) if request.metadata_filter else None
        )

        chunks = await self.retriever.retrieve(
            query=request.query,
            limit=limit,
            workspace_id=request.workspace_id,
            document_ids=list(request.document_ids) if request.document_ids else None,
            metadata_filter=metadata_filter,
        )

        return rag_pb2.RetrieveResponse(
            chunks=[
                rag_pb2.RetrievedChunk(
                    document_id=c.document_id,
                    chunk_index=c.chunk_index,
                    content=c.content,
                    score=c.score,
                    filename=c.filename,
                    metadata=c.metadata or {},
                )
                for c in chunks
            ]
        )

    async def Embed(self, request, context):
        # Cap batch size to bound compute / remote-embedding quota use.
        max_batch = self.config.rag_max_embed_batch if self.config else 128
        if len(request.texts) > max_batch:
            await context.abort(
                grpc.StatusCode.INVALID_ARGUMENT,
                f"embed batch exceeds maximum of {max_batch}",
            )
        embeddings = await self.embedding.embed(list(request.texts))

        return rag_pb2.EmbedResponse(
            embeddings=[rag_pb2.Embedding(values=emb) for emb in embeddings]
        )

    async def GetIngestionStatus(self, request, context):
        """Return processing state for workspace documents. NOT_FOUND for attachments/unknown."""
        doc_id = request.document_id

        # Attachment documents don't persist ingestion state
        if doc_id.startswith("attachment:"):
            context.set_code(grpc.StatusCode.NOT_FOUND)
            context.set_details(
                f"Attachment documents do not track ingestion status: {doc_id}"
            )
            return rag_pb2.GetIngestionStatusResponse()

        if self.db is None:
            context.set_code(grpc.StatusCode.INTERNAL)
            context.set_details("Database connection not available")
            return rag_pb2.GetIngestionStatusResponse()

        # Validate UUID format before querying
        import uuid as uuid_mod

        try:
            uuid_mod.UUID(doc_id)
        except ValueError:
            context.set_code(grpc.StatusCode.NOT_FOUND)
            context.set_details(f"Document not found: {doc_id}")
            return rag_pb2.GetIngestionStatusResponse()

        async with self.db.acquire() as conn:
            row = await conn.fetchrow(
                "SELECT status::text, chunk_count FROM documents WHERE id = $1::uuid",
                doc_id,
            )

        if row is None:
            context.set_code(grpc.StatusCode.NOT_FOUND)
            context.set_details(f"Document not found: {doc_id}")
            return rag_pb2.GetIngestionStatusResponse()

        return rag_pb2.GetIngestionStatusResponse(
            document_id=doc_id,
            status=row["status"],
            chunk_count=row["chunk_count"] or 0,
        )
