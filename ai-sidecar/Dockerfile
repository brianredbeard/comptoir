# Python AI Sidecar
FROM registry.access.redhat.com/ubi10/python-312-minimal:latest

WORKDIR /app

# System deps for docling/OpenCV (PDF processing needs libGL)
USER 0
RUN microdnf install -y --nodocs mesa-libGL && microdnf clean all

# Install uv
RUN pip install --no-cache-dir uv

# Copy project files and install deps (as root so .venv is writable)
COPY pyproject.toml uv.lock ./
RUN uv sync --no-dev --frozen

# Copy source and proto
COPY src/ ./src/
COPY proto/ ./proto/

# Fix ownership and drop to non-root
RUN chown -R 1001:0 /app
USER 1001
ENV UV_CACHE_DIR=/app/.cache/uv
ENV HF_HOME=/app/.cache/huggingface
ENV TRANSFORMERS_CACHE=/app/.cache/huggingface

EXPOSE 50052

CMD ["uv", "run", "python", "-m", "src.server"]
