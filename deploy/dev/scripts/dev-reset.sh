#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"

source "$PROJECT_ROOT/.env.dev"

# Use a remote connection only when PODMAN_CONNECTION is set; otherwise local Podman.
PODMAN="podman ${PODMAN_CONNECTION:+--connection $PODMAN_CONNECTION}"

echo "==> Destroying all dev services on connection: ${PODMAN_CONNECTION}"
echo "    WARNING: This deletes all data volumes!"
echo ""

# Stop and remove containers
for container in chatplatform-ai-sidecar chatplatform-vault chatplatform-spicedb chatplatform-keycloak chatplatform-postgres; do
    if $PODMAN container exists "$container" 2>/dev/null; then
        echo "    Removing $container"
        $PODMAN rm -f "$container" 2>/dev/null || true
    fi
done

# Remove volumes
for volume in chatplatform-postgres-data chatplatform-keycloak-data; do
    if $PODMAN volume exists "$volume" 2>/dev/null; then
        echo "    Removing volume $volume"
        $PODMAN volume rm "$volume" 2>/dev/null || true
    fi
done

# Remove network
if $PODMAN network exists chatplatform 2>/dev/null; then
    echo "    Removing network chatplatform"
    $PODMAN network rm chatplatform 2>/dev/null || true
fi

echo "==> All dev services destroyed"
echo "    Run 'just dev-up' to recreate everything from scratch."
