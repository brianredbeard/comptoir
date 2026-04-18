import asyncio
import sys
from pathlib import Path

import grpc
import structlog
from grpc_health.v1 import health, health_pb2, health_pb2_grpc

# Add proto to path
sys.path.insert(0, str(Path(__file__).parent.parent / "proto"))

from chatplatform.rag.v1 import rag_pb2_grpc  # noqa: E402

from .config import load_config  # noqa: E402
from .rag.service import RAGServicer  # noqa: E402
from .rag.pipeline import RAGPipeline  # noqa: E402
from .rag.retriever import Retriever  # noqa: E402

logger = structlog.get_logger()


async def serve():
    config = load_config()

    # Initialize RAG components (simplified — full init requires asyncpg pool)
    # For now, just serve the gRPC interface
    # TODO: Initialize asyncpg pool, embeddings provider
    embedding_provider = None
    db_pool = None
    pipeline = RAGPipeline(embedding_provider, db_pool)
    retriever = Retriever(embedding_provider, db_pool)

    server = grpc.aio.server()

    # Register RAG service only (chat providers moved to Go)
    rag_pb2_grpc.add_RAGServiceServicer_to_server(
        RAGServicer(pipeline, retriever, embedding_provider), server
    )

    # Register health service
    health_servicer = health.aio.HealthServicer()
    health_pb2_grpc.add_HealthServicer_to_server(health_servicer, server)
    await health_servicer.set(
        "chatplatform.rag.v1.RAGService",
        health_pb2.HealthCheckResponse.ServingStatus.Value("SERVING"),
    )

    addr = f"[::]:{config.sidecar_port}"
    server.add_insecure_port(addr)

    logger.info("rag_sidecar_starting", addr=addr)
    await server.start()
    logger.info("rag_sidecar_started", addr=addr, services=["RAGService"])

    try:
        await server.wait_for_termination()
    except KeyboardInterrupt:
        logger.info("rag_sidecar_shutting_down")
        await server.stop(5)


def main():
    structlog.configure(
        processors=[
            structlog.processors.TimeStamper(fmt="iso"),
            structlog.processors.JSONRenderer(),
        ],
    )
    asyncio.run(serve())


if __name__ == "__main__":
    main()
