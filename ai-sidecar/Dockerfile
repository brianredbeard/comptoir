# Python AI Sidecar
FROM registry.access.redhat.com/ubi10/python-312-minimal:latest

# System deps for docling/OpenCV (PDF processing needs libGL)
USER 0
RUN microdnf install -y --nodocs mesa-libGL && microdnf clean all
USER 1001

# Install uv
RUN pip install --no-cache-dir uv

# Copy project files and install deps
COPY pyproject.toml uv.lock ./
RUN uv sync --no-dev --frozen

# Copy source and proto
COPY src/ ./src/
COPY proto/ ./proto/

EXPOSE 50052

CMD ["uv", "run", "python", "-m", "src.server"]
