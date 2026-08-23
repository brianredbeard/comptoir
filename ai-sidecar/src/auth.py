"""Service-to-service authentication for the RAG sidecar (N1).

Provides a gRPC server interceptor that requires a shared-secret token in the
``x-sidecar-token`` metadata header. Combined with mTLS (configured in
server.py), this gives defense-in-depth: transport identity + app-level secret.
"""

import hmac

import grpc
import structlog

logger = structlog.get_logger()

_TOKEN_KEY = "x-sidecar-token"

# Methods exempt from token auth (health checks used by orchestrators).
_EXEMPT_PREFIXES = ("/grpc.health.v1.Health/",)


class TokenAuthInterceptor(grpc.aio.ServerInterceptor):
    """Rejects RPCs whose metadata lacks a valid shared-secret token."""

    def __init__(self, expected_token: str):
        self._expected = expected_token

        async def _deny(ignored_request, context):
            await context.abort(
                grpc.StatusCode.UNAUTHENTICATED, "missing or invalid sidecar token"
            )

        self._deny = grpc.aio.unary_unary_rpc_method_handler(_deny)

    async def intercept_service(self, continuation, handler_call_details):
        method = handler_call_details.method or ""
        if method.startswith(_EXEMPT_PREFIXES):
            return await continuation(handler_call_details)

        metadata = dict(handler_call_details.invocation_metadata or [])
        provided = metadata.get(_TOKEN_KEY, "")
        # Constant-time comparison to avoid leaking the token via timing.
        if provided and hmac.compare_digest(provided, self._expected):
            return await continuation(handler_call_details)

        logger.warning("sidecar_auth_rejected", method=method)
        return self._deny
