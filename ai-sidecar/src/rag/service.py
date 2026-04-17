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

    def __init__(self, pipeline: RAGPipeline, retriever: Retriever, embedding_provider):
        self.pipeline = pipeline
        self.retriever = retriever
        self.embedding = embedding_provider

    async def IngestDocument(self, request, context):
        content = request.content.decode("utf-8", errors="replace")

        chunk_count = await self.pipeline.ingest(
            document_id=request.document_id,
            content=content,
            filename=request.filename,
        )

        return rag_pb2.IngestDocumentResponse(
            document_id=request.document_id,
            chunk_count=chunk_count,
            status="ready" if chunk_count > 0 else "error",
        )

    async def Retrieve(self, request, context):
        chunks = await self.retriever.retrieve(
            query=request.query,
            limit=request.limit if request.limit > 0 else 5,
            workspace_id=request.workspace_id if request.HasField("workspace_id") else None,
        )

        return rag_pb2.RetrieveResponse(
            chunks=[
                rag_pb2.RetrievedChunk(
                    document_id=c.document_id,
                    chunk_index=c.chunk_index,
                    content=c.content,
                    score=c.score,
                    filename=c.filename,
                )
                for c in chunks
            ]
        )

    async def Embed(self, request, context):
        embeddings = await self.embedding.embed(list(request.texts))

        return rag_pb2.EmbedResponse(
            embeddings=[
                rag_pb2.Embedding(values=emb) for emb in embeddings
            ]
        )
