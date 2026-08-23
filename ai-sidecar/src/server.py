import asyncio
import sys
from pathlib import Path

import grpc
import structlog
from grpc_health.v1 import health, health_pb2, health_pb2_grpc

# Add proto to path
sys.path.insert(0, str(Path(__file__).parent.parent / "proto"))

from chatplatform.rag.v1 import rag_pb2_grpc  # noqa: E402

from .auth import TokenAuthInterceptor  # noqa: E402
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

    # Fail fast on missing service-to-service auth (N1) — before loading the DB
    # pool or the embedding model, so misconfiguration is caught immediately.
    tls_enabled = bool(config.sidecar_tls_cert_file and config.sidecar_tls_key_file)
    if not config.sidecar_auth_token and not tls_enabled:
        raise RuntimeError(
            "sidecar refuses to start without authentication: set "
            "CHATPLATFORM_SIDECAR_AUTH_TOKEN and/or mTLS "
            "(CHATPLATFORM_SIDECAR_TLS_CERT_FILE/KEY_FILE)."
        )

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

        # Service-to-service security (N1): shared-secret token interceptor
        # (validated at startup above) and/or mTLS (configured on the port below).
        interceptors = []
        if config.sidecar_auth_token:
            interceptors.append(TokenAuthInterceptor(config.sidecar_auth_token))

        server = grpc.aio.server(interceptors=interceptors)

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

        # Bind to the configured (default loopback) interface, not all interfaces.
        addr = f"{config.sidecar_bind_addr}:{config.sidecar_port}"
        if tls_enabled:
            with open(config.sidecar_tls_cert_file, "rb") as f:
                cert_chain = f.read()
            with open(config.sidecar_tls_key_file, "rb") as f:
                private_key = f.read()
            root_ca = None
            require_client_auth = False
            if config.sidecar_tls_client_ca_file:
                with open(config.sidecar_tls_client_ca_file, "rb") as f:
                    root_ca = f.read()
                require_client_auth = True  # mutual TLS
            creds = grpc.ssl_server_credentials(
                [(private_key, cert_chain)],
                root_certificates=root_ca,
                require_client_auth=require_client_auth,
            )
            server.add_secure_port(addr, creds)
        else:
            server.add_insecure_port(addr)

        logger.info(
            "rag_sidecar_starting",
            addr=addr,
            provider=config.rag_embedding_provider,
            tls=tls_enabled,
            mtls=bool(config.sidecar_tls_client_ca_file),
            token_auth=bool(config.sidecar_auth_token),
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
