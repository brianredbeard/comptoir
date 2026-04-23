# Stage 1: Install system deps as root
FROM registry.access.redhat.com/ubi10/python-312-minimal:latest AS base
USER 0
RUN microdnf install -y --nodocs mesa-libGL && microdnf clean all
USER 1001

# Stage 2: Build and run as default user
FROM base
RUN pip install --no-cache-dir uv
COPY pyproject.toml uv.lock ./
RUN uv sync --no-dev --frozen
COPY src/ ./src/
COPY proto/ ./proto/
EXPOSE 50052
CMD ["uv", "run", "python", "-m", "src.server"]
