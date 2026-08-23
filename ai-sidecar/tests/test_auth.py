import pytest

from src.auth import TokenAuthInterceptor


class FakeDetails:
    def __init__(self, method, metadata):
        self.method = method
        self.invocation_metadata = metadata


async def _cont(details):
    return "ALLOWED"


@pytest.mark.unit
@pytest.mark.asyncio
async def test_allows_valid_token():
    ic = TokenAuthInterceptor("secret")
    h = await ic.intercept_service(_cont, FakeDetails("/chatplatform.rag.v1.RAGService/Retrieve",
                                                      [("x-sidecar-token", "secret")]))
    assert h == "ALLOWED"


@pytest.mark.unit
@pytest.mark.asyncio
async def test_rejects_missing_token():
    ic = TokenAuthInterceptor("secret")
    h = await ic.intercept_service(_cont, FakeDetails("/chatplatform.rag.v1.RAGService/Retrieve", []))
    assert h != "ALLOWED"  # returns the deny handler, not the real RPC


@pytest.mark.unit
@pytest.mark.asyncio
async def test_rejects_wrong_token():
    ic = TokenAuthInterceptor("secret")
    h = await ic.intercept_service(_cont, FakeDetails("/chatplatform.rag.v1.RAGService/Retrieve",
                                                      [("x-sidecar-token", "wrong")]))
    assert h != "ALLOWED"


@pytest.mark.unit
@pytest.mark.asyncio
async def test_health_is_exempt():
    ic = TokenAuthInterceptor("secret")
    h = await ic.intercept_service(_cont, FakeDetails("/grpc.health.v1.Health/Check", []))
    assert h == "ALLOWED"
