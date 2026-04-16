#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"

# Load dev environment
source "$PROJECT_ROOT/.env.dev"

PODMAN="podman --connection ${PODMAN_CONNECTION}"
NETWORK="chatplatform"

echo "==> Setting up dev infrastructure on connection: ${PODMAN_CONNECTION}"

# --- Network ---
if ! $PODMAN network exists "$NETWORK" 2>/dev/null; then
    echo "==> Creating network: $NETWORK"
    $PODMAN network create "$NETWORK"
else
    echo "==> Network $NETWORK already exists"
fi

# --- PostgreSQL + pgvector ---
POSTGRES_CONTAINER="chatplatform-postgres"
if $PODMAN container exists "$POSTGRES_CONTAINER" 2>/dev/null; then
    echo "==> Container $POSTGRES_CONTAINER already exists, starting if stopped"
    $PODMAN start "$POSTGRES_CONTAINER" 2>/dev/null || true
else
    echo "==> Creating PostgreSQL + pgvector container"

    # Create volume for persistent data
    $PODMAN volume create chatplatform-postgres-data 2>/dev/null || true

    $PODMAN run -d \
        --name "$POSTGRES_CONTAINER" \
        --network "$NETWORK" \
        --publish 5432:5432 \
        --volume chatplatform-postgres-data:/var/lib/postgresql/data:Z \
        --volume "$PROJECT_ROOT/deploy/dev/postgres/init.sql:/docker-entrypoint-initdb.d/init.sql:ro,Z" \
        --env POSTGRES_USER=postgres \
        --env POSTGRES_PASSWORD=postgres \
        --env POSTGRES_DB=postgres \
        --health-cmd "pg_isready -U postgres" \
        --health-interval 5s \
        --health-retries 5 \
        docker.io/pgvector/pgvector:pg16

    echo "==> Waiting for PostgreSQL to be ready..."
    for i in $(seq 1 30); do
        if $PODMAN exec "$POSTGRES_CONTAINER" pg_isready -U postgres &>/dev/null; then
            echo "==> PostgreSQL is ready"
            break
        fi
        if [ "$i" -eq 30 ]; then
            echo "ERROR: PostgreSQL failed to start within 30 seconds"
            exit 1
        fi
        sleep 1
    done
fi

echo ""
echo "==> PostgreSQL available at ${CHATPLATFORM_DB_HOST}:${CHATPLATFORM_DB_PORT}"
echo "    App DB:     chatplatform (user: chatplatform / devpassword)"
echo "    SpiceDB DB: chatplatform_spicedb (user: postgres / postgres)"
echo "    Admin:      postgres (user: postgres / postgres)"
