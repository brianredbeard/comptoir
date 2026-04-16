import asyncio
import sys
from pathlib import Path

import grpc
import structlog
from grpc_health.v1 import health, health_pb2, health_pb2_grpc

# Add proto to path
sys.path.insert(0, str(Path(__file__).parent.parent / "proto"))

from chatplatform.provider.v1 import provider_pb2, provider_pb2_grpc  # noqa: E402

from .config import load_config  # noqa: E402
from .providers.base import ChatMessage  # noqa: E402
from .providers.registry import ProviderRegistry  # noqa: E402

logger = structlog.get_logger()


class ProviderServicer(provider_pb2_grpc.ProviderServiceServicer):
    """gRPC servicer for ProviderService."""

    def __init__(self, registry: ProviderRegistry):
        self.registry = registry

    async def Chat(self, request, context):
        provider = self.registry.get_for_model(request.model)
        if provider is None:
            context.set_code(grpc.StatusCode.NOT_FOUND)
            context.set_details(f"No provider found for model: {request.model}")
            return provider_pb2.ChatResponse()

        messages = [ChatMessage(role=m.role, content=m.content) for m in request.messages]

        response = await provider.chat(
            model=request.model,
            messages=messages,
            temperature=request.temperature if request.HasField("temperature") else None,
            top_p=request.top_p if request.HasField("top_p") else None,
            max_tokens=request.max_tokens if request.HasField("max_tokens") else None,
            system_prompt=request.system_prompt if request.HasField("system_prompt") else None,
        )

        return provider_pb2.ChatResponse(
            model=response.model,
            message=provider_pb2.Message(role="assistant", content=response.content),
            usage=provider_pb2.Usage(
                prompt_tokens=response.prompt_tokens,
                completion_tokens=response.completion_tokens,
                total_tokens=response.total_tokens,
            ),
        )

    async def ChatStream(self, request, context):
        provider = self.registry.get_for_model(request.model)
        if provider is None:
            context.set_code(grpc.StatusCode.NOT_FOUND)
            context.set_details(f"No provider found for model: {request.model}")
            return

        messages = [ChatMessage(role=m.role, content=m.content) for m in request.messages]

        async for chunk in provider.chat_stream(
            model=request.model,
            messages=messages,
            temperature=request.temperature if request.HasField("temperature") else None,
            top_p=request.top_p if request.HasField("top_p") else None,
            max_tokens=request.max_tokens if request.HasField("max_tokens") else None,
            system_prompt=request.system_prompt if request.HasField("system_prompt") else None,
        ):
            resp = provider_pb2.ChatStreamResponse(
                content=chunk.content,
                done=chunk.done,
            )
            if chunk.done:
                resp.model = chunk.model
                resp.usage.CopyFrom(provider_pb2.Usage(
                    prompt_tokens=chunk.prompt_tokens,
                    completion_tokens=chunk.completion_tokens,
                    total_tokens=chunk.total_tokens,
                ))
            yield resp

    async def ListModels(self, request, context):
        models = await self.registry.list_all_models()
        return provider_pb2.ListModelsResponse(
            models=[
                provider_pb2.Model(
                    id=m.id,
                    name=m.name,
                    provider=m.provider,
                    provider_id=m.provider_id,
                )
                for m in models
            ]
        )

    async def ProviderStatus(self, request, context):
        health_results = await self.registry.health_check()
        providers = []
        for name, healthy in health_results.items():
            provider = self.registry.get(name)
            providers.append(provider_pb2.ProviderHealth(
                name=name,
                type=provider.provider_type if provider else "unknown",
                healthy=healthy,
            ))
        return provider_pb2.ProviderStatusResponse(providers=providers)


async def serve():
    config = load_config()
    registry = ProviderRegistry()

    # Providers will be registered here by Tasks 7-8

    server = grpc.aio.server()

    # Register provider service
    provider_pb2_grpc.add_ProviderServiceServicer_to_server(
        ProviderServicer(registry), server
    )

    # Register health service
    health_servicer = health.aio.HealthServicer()
    health_pb2_grpc.add_HealthServicer_to_server(health_servicer, server)
    await health_servicer.set(
        health_pb2.HealthCheckResponse.ServingStatus.Value("SERVING"),
        health_pb2.HealthCheckResponse.ServingStatus.Value("SERVING"),
    )

    addr = f"[::]:{config.sidecar_port}"
    server.add_insecure_port(addr)

    logger.info("sidecar_starting", addr=addr)
    await server.start()
    logger.info("sidecar_started", addr=addr)

    try:
        await server.wait_for_termination()
    except KeyboardInterrupt:
        logger.info("sidecar_shutting_down")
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
