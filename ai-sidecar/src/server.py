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
from .db import create_db_pool, validate_embedding_dimension  # noqa: E402
from .embeddings.factory import create_embedding_provider  # noqa: E402

logger = structlog.get_logger()


async def serve():
    config = load_config()
    db_pool = None

    try:
        # Validate required config
        if not config.database_url:
            raise RuntimeError(
                "CHATPLATFORM_DATABASE_URL is required. "
                "The sidecar needs PostgreSQL with pgvector for vector storage."
            )

        # Create database pool
        db_pool = await create_db_pool(
            config.database_url, config.rag_db_pool_min, config.rag_db_pool_max
        )

        # Create embedding provider (no model load yet)
        embedding_provider = create_embedding_provider(config)

        # Provider-aware dimension validation
        # Remote: validate before warmup (avoids billable API call on mismatch)
        # Local: validate after warmup (dimension only reliable after model load)
        if config.rag_embedding_provider == "remote":
            await validate_embedding_dimension(db_pool, embedding_provider.dimension)
            await embedding_provider.embed(["warmup"])
        else:  # local
            await embedding_provider.embed(["warmup"])
            await validate_embedding_dimension(db_pool, embedding_provider.dimension)

        # Create RAG components
        pipeline = RAGPipeline(embedding_provider, db_pool, config)
        retriever = Retriever(embedding_provider, db_pool)

        server = grpc.aio.server()

        # Register RAG service only (chat providers moved to Go)
        rag_pb2_grpc.add_RAGServiceServicer_to_server(
            RAGServicer(
                pipeline, retriever, embedding_provider, db_pool=db_pool, config=config
            ),
            server,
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

        logger.info(
            "rag_sidecar_starting", addr=addr, provider=config.rag_embedding_provider
        )
        await server.start()
        logger.info("rag_sidecar_started", addr=addr, services=["RAGService"])

        try:
            await server.wait_for_termination()
        except KeyboardInterrupt:
            logger.info("rag_sidecar_shutting_down")
            await server.stop(5)
    finally:
        # Graceful shutdown - close DB pool
        if db_pool is not None:
            logger.info("closing_db_pool")
            await db_pool.close()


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
