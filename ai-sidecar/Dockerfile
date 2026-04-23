# Python AI Sidecar
FROM registry.access.redhat.com/ubi9/python-311:latest

WORKDIR /app

# System deps for docling/OpenCV (PDF processing needs libGL)
USER 0
RUN dnf install -y --nodocs mesa-libGL && dnf clean all
USER 1001

# Install uv
RUN pip install --no-cache-dir uv

# Copy project files
COPY pyproject.toml uv.lock ./
RUN uv sync --no-dev --frozen

# Copy source and proto
COPY src/ ./src/
COPY proto/ ./proto/

USER 1001
EXPOSE 50052

CMD ["uv", "run", "python", "-m", "src.server"]
