# Chat Platform — Development Commands
# Requires: podman, just, go

set dotenv-filename := ".env.dev"

# Show available commands
default:
    @just --list

# --- Dev Infrastructure ---

# Start all dev services on berstuk
dev-up:
    ./deploy/dev/scripts/dev-up.sh

# Stop all dev services (preserves data)
dev-down:
    ./deploy/dev/scripts/dev-down.sh

# Destroy and recreate all dev services (deletes data)
dev-reset:
    ./deploy/dev/scripts/dev-reset.sh

# Wait for all dev services to be healthy
dev-wait timeout="60":
    ./deploy/dev/scripts/wait-for-services.sh {{timeout}}

# Show status of dev service containers
dev-status:
    podman --connection ${PODMAN_CONNECTION} ps \
        --filter name=chatplatform \
        --format "table {{{{.Names}}}}\t{{{{.Status}}}}\t{{{{.Ports}}}}"

# Show logs for a specific dev service (postgres, keycloak, spicedb)
dev-logs service:
    podman --connection ${PODMAN_CONNECTION} logs -f chatplatform-{{service}}

# --- Tests ---

# Run integration tests against dev services
test-integration:
    go test -tags integration -v -count=1 ./test/integration/...

# Run all unit tests
test:
    go test ./...
