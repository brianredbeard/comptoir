#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"

# Load dev environment
source "$PROJECT_ROOT/.env.dev"

# Use a remote connection only when PODMAN_CONNECTION is set; otherwise local Podman.
PODMAN="podman ${PODMAN_CONNECTION:+--connection $PODMAN_CONNECTION}"
NETWORK="chatplatform"
REMOTE_DATA_DIR="\$HOME/.local/share/chatplatform"
SSH_KEY="/Users/bharrington/.ssh/podman"
SSH_HOST="bharrington@${PODMAN_CONNECTION}"

echo "==> Setting up dev infrastructure on connection: ${PODMAN_CONNECTION}"

# --- Sync config files to remote host ---
# Remote Podman can't mount local files — sync them first
echo "==> Syncing config files to ${PODMAN_CONNECTION}..."
ssh -i "$SSH_KEY" "$SSH_HOST" "mkdir -p ~/.local/share/chatplatform/deploy/dev/{postgres,keycloak,spicedb}"
rsync -az -e "ssh -i $SSH_KEY" \
    "$PROJECT_ROOT/deploy/dev/postgres/init.sql" \
    "$SSH_HOST:~/.local/share/chatplatform/deploy/dev/postgres/"
rsync -az -e "ssh -i $SSH_KEY" \
    "$PROJECT_ROOT/deploy/dev/keycloak/chatplatform-realm.json" \
    "$SSH_HOST:~/.local/share/chatplatform/deploy/dev/keycloak/"
rsync -az -e "ssh -i $SSH_KEY" \
    "$PROJECT_ROOT/deploy/dev/spicedb/schema.zed" \
    "$SSH_HOST:~/.local/share/chatplatform/deploy/dev/spicedb/"

# Get the resolved remote path (expand $HOME on remote)
REMOTE_BASE=$(ssh -i "$SSH_KEY" "$SSH_HOST" 'echo $HOME/.local/share/chatplatform')
echo "==> Config files synced to ${PODMAN_CONNECTION}:${REMOTE_BASE}"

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
        --volume "$REMOTE_BASE/deploy/dev/postgres/init.sql:/docker-entrypoint-initdb.d/init.sql:ro,Z" \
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

# --- Keycloak ---
KEYCLOAK_CONTAINER="chatplatform-keycloak"
if $PODMAN container exists "$KEYCLOAK_CONTAINER" 2>/dev/null; then
    echo "==> Container $KEYCLOAK_CONTAINER already exists, starting if stopped"
    $PODMAN start "$KEYCLOAK_CONTAINER" 2>/dev/null || true
else
    echo "==> Creating Keycloak container"

    $PODMAN volume create chatplatform-keycloak-data 2>/dev/null || true

    $PODMAN run -d \
        --name "$KEYCLOAK_CONTAINER" \
        --network "$NETWORK" \
        --publish 8180:8080 \
        --volume "$REMOTE_BASE/deploy/dev/keycloak/chatplatform-realm.json:/opt/keycloak/data/import/chatplatform-realm.json:ro,Z" \
        --env KEYCLOAK_ADMIN=admin \
        --env KEYCLOAK_ADMIN_PASSWORD=admin \
        --health-cmd "exec 3<>/dev/tcp/localhost/8080 && echo -e 'GET /health/ready HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n' >&3 && cat <&3 | grep -q '200'" \
        --health-interval 10s \
        --health-retries 12 \
        quay.io/keycloak/keycloak:latest \
        start-dev --import-realm

    echo "==> Waiting for Keycloak to be ready (this takes 30-60 seconds)..."
    for i in $(seq 1 60); do
        if $PODMAN exec "$KEYCLOAK_CONTAINER" bash -c 'exec 3<>/dev/tcp/localhost/8080 && echo -e "GET /health/ready HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n" >&3 && cat <&3 | grep -q "200"' &>/dev/null; then
            echo "==> Keycloak is ready"
            break
        fi
        if [ "$i" -eq 60 ]; then
            echo "ERROR: Keycloak failed to start within 60 seconds"
            echo "       Check logs: podman --connection $PODMAN_CONNECTION logs $KEYCLOAK_CONTAINER"
            exit 1
        fi
        sleep 2
    done
fi

echo "==> Keycloak available at ${CHATPLATFORM_KEYCLOAK_URL}"
echo "    Admin console: ${CHATPLATFORM_KEYCLOAK_URL}/admin (admin / admin)"
echo "    Realm:         chatplatform"
echo "    OIDC discovery: ${CHATPLATFORM_KEYCLOAK_URL}/realms/chatplatform/.well-known/openid-configuration"
echo "    Test users:    admin/admin, alice/alice, bob/bob"

# --- SpiceDB ---
SPICEDB_CONTAINER="chatplatform-spicedb"
SPICEDB_TOKEN="chatplatform-dev-token"

if $PODMAN container exists "$SPICEDB_CONTAINER" 2>/dev/null; then
    echo "==> Container $SPICEDB_CONTAINER already exists, starting if stopped"
    $PODMAN start "$SPICEDB_CONTAINER" 2>/dev/null || true
else
    echo "==> Running SpiceDB datastore migration"

    # Run migration against the SpiceDB database in PostgreSQL
    $PODMAN run --rm \
        --network "$NETWORK" \
        docker.io/authzed/spicedb:latest \
        migrate head \
        --datastore-engine=postgres \
        --datastore-conn-uri="postgres://postgres:postgres@chatplatform-postgres:5432/chatplatform_spicedb?sslmode=disable"

    echo "==> Creating SpiceDB container"

    $PODMAN run -d \
        --name "$SPICEDB_CONTAINER" \
        --network "$NETWORK" \
        --publish 50051:50051 \
        --publish 8443:8443 \
        docker.io/authzed/spicedb:latest \
        serve \
        --datastore-engine=postgres \
        --datastore-conn-uri="postgres://postgres:postgres@chatplatform-postgres:5432/chatplatform_spicedb?sslmode=disable" \
        --grpc-preshared-key="$SPICEDB_TOKEN"

    echo "==> Waiting for SpiceDB to be ready..."
    for i in $(seq 1 30); do
        if $PODMAN exec "$SPICEDB_CONTAINER" sh -c "wget -q -O- http://localhost:8443/healthz" &>/dev/null; then
            echo "==> SpiceDB is ready"
            break
        fi
        if [ "$i" -eq 30 ]; then
            echo "ERROR: SpiceDB failed to start within 30 seconds"
            echo "       Check logs: podman --connection $PODMAN_CONNECTION logs $SPICEDB_CONTAINER"
            exit 1
        fi
        sleep 1
    done

    # Load the permission schema
    echo "==> Loading SpiceDB permission schema"
    $PODMAN run --rm \
        --network "$NETWORK" \
        --volume "$REMOTE_BASE/deploy/dev/spicedb/schema.zed:/schema.zed:ro,Z" \
        docker.io/authzed/zed:latest \
        schema write /schema.zed \
        --endpoint "$SPICEDB_CONTAINER:50051" \
        --token "$SPICEDB_TOKEN" \
        --insecure

    echo "==> SpiceDB schema loaded successfully"
fi

echo "==> SpiceDB available at ${CHATPLATFORM_SPICEDB_ENDPOINT}"
echo "    gRPC:    berstuk:50051 (token: $SPICEDB_TOKEN)"
echo "    HTTP:    http://berstuk:8443"
echo "    Metrics: http://berstuk:9090"

# --- Vault (dev mode; secret storage for gateway keys) ---
VAULT_CONTAINER="chatplatform-vault"
VAULT_TOKEN="dev-token"

if $PODMAN container exists "$VAULT_CONTAINER" 2>/dev/null; then
    echo "==> Container $VAULT_CONTAINER already exists, starting if stopped"
    $PODMAN start "$VAULT_CONTAINER" 2>/dev/null || true
else
    echo "==> Creating Vault container (dev mode)"

    # Dev mode: in-memory storage, KV v2 at secret/, unsealed with a root token.
    # For local development only — never for production.
    $PODMAN run -d \
        --name "$VAULT_CONTAINER" \
        --network "$NETWORK" \
        --publish 8200:8200 \
        --cap-add IPC_LOCK \
        --env VAULT_DEV_ROOT_TOKEN_ID="$VAULT_TOKEN" \
        --env VAULT_DEV_LISTEN_ADDRESS=0.0.0.0:8200 \
        docker.io/hashicorp/vault:1.17 \
        server -dev

    echo "==> Waiting for Vault to be ready..."
    for i in $(seq 1 30); do
        if $PODMAN exec "$VAULT_CONTAINER" sh -c "wget -q -O- http://localhost:8200/v1/sys/health" &>/dev/null; then
            echo "==> Vault is ready"
            break
        fi
        if [ "$i" -eq 30 ]; then
            echo "ERROR: Vault failed to start within 30 seconds"
            echo "       Check logs: podman --connection $PODMAN_CONNECTION logs $VAULT_CONTAINER"
            exit 1
        fi
        sleep 1
    done
fi

echo "==> Vault available at ${CHATPLATFORM_VAULT_ADDR:-http://berstuk:8200} (token: $VAULT_TOKEN)"
echo "    Required for gateway-key creation (no encrypted-DB fallback)."

# --- AI Sidecar (RAG / Embeddings) ---
# Sidecar is application code — always rebuild from source (no stale container reuse)
SIDECAR_CONTAINER="chatplatform-ai-sidecar"
SIDECAR_IMAGE="chatplatform-ai-sidecar:dev"
DB_URL="postgresql://chatplatform:devpassword@chatplatform-postgres:5432/chatplatform"

if $PODMAN container exists "$SIDECAR_CONTAINER" 2>/dev/null; then
    echo "==> Removing existing sidecar container (will rebuild from source)"
    $PODMAN rm -f "$SIDECAR_CONTAINER" 2>/dev/null || true
fi

echo "==> Syncing ai-sidecar source to ${PODMAN_CONNECTION}..."
    rsync -az --delete -e "ssh -i $SSH_KEY" \
        "$PROJECT_ROOT/ai-sidecar/" \
        "$SSH_HOST:~/.local/share/chatplatform/ai-sidecar/"

# Also sync proto files (needed for gRPC stubs)
rsync -az -e "ssh -i $SSH_KEY" \
    "$PROJECT_ROOT/proto/" \
    "$SSH_HOST:~/.local/share/chatplatform/ai-sidecar/proto/"

echo "==> Building ai-sidecar image on ${PODMAN_CONNECTION}..."
ssh -i "$SSH_KEY" "$SSH_HOST" "cd $REMOTE_BASE/ai-sidecar && podman build -t $SIDECAR_IMAGE ."

echo "==> Creating AI sidecar container"

$PODMAN run -d \
    --name "$SIDECAR_CONTAINER" \
    --network "$NETWORK" \
    --publish 50052:50052 \
    --env CHATPLATFORM_DATABASE_URL="$DB_URL" \
    --env CHATPLATFORM_SIDECAR_PORT=50052 \
    --env CHATPLATFORM_RAG_EMBEDDING_PROVIDER=local \
    --env CHATPLATFORM_RAG_LOCAL_BACKEND=torch \
    "$SIDECAR_IMAGE"

echo "==> Waiting for AI sidecar to be ready (up to 60s)..."
    for i in $(seq 1 30); do
        # Check if container is still running
        if ! $PODMAN container inspect "$SIDECAR_CONTAINER" --format '{{.State.Running}}' 2>/dev/null | grep -q true; then
            echo "ERROR: AI sidecar container exited"
            echo "       Check logs: podman --connection $PODMAN_CONNECTION logs $SIDECAR_CONTAINER"
            break
        fi
        # Check if gRPC port is listening
        if $PODMAN exec "$SIDECAR_CONTAINER" sh -c 'exec 3<>/dev/tcp/localhost/50052' &>/dev/null; then
            echo "==> AI sidecar is ready"
            break
        fi
        if [ "$i" -eq 30 ]; then
            echo "WARNING: AI sidecar may not be ready yet (continuing anyway)"
            echo "         Check logs: podman --connection $PODMAN_CONNECTION logs $SIDECAR_CONTAINER"
        fi
        sleep 2
    done

echo "==> AI sidecar available at ${PODMAN_CONNECTION}:50052 (gRPC)"
echo "    Embedding model: sentence-transformers/all-MiniLM-L6-v2 (local torch)"

echo ""
echo "============================================"
echo "  All dev services are running on $PODMAN_CONNECTION"
echo "============================================"
echo ""
