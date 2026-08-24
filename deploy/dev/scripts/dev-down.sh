#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"

source "$PROJECT_ROOT/.env.dev"

# Use a remote connection only when PODMAN_CONNECTION is set; otherwise local Podman.
PODMAN="podman ${PODMAN_CONNECTION:+--connection $PODMAN_CONNECTION}"

echo "==> Stopping dev services on connection: ${PODMAN_CONNECTION}"

for container in chatplatform-ai-sidecar chatplatform-vault chatplatform-spicedb chatplatform-keycloak chatplatform-postgres; do
    if $PODMAN container exists "$container" 2>/dev/null; then
        echo "    Stopping $container"
        $PODMAN stop "$container" 2>/dev/null || true
    fi
done

echo "==> All dev services stopped"
echo "    Data volumes preserved. Use 'just dev-reset' to destroy everything."
