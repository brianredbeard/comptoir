#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"

source "$PROJECT_ROOT/.env.dev"

TIMEOUT="${1:-60}"
echo "==> Waiting for dev services (timeout: ${TIMEOUT}s)"

# PostgreSQL
echo -n "    PostgreSQL... "
for i in $(seq 1 "$TIMEOUT"); do
    if pg_isready -h "$CHATPLATFORM_DB_HOST" -p "$CHATPLATFORM_DB_PORT" -U "$CHATPLATFORM_DB_USER" &>/dev/null; then
        echo "OK"
        break
    fi
    if [ "$i" -eq "$TIMEOUT" ]; then echo "FAILED"; exit 1; fi
    sleep 1
done

# Keycloak
echo -n "    Keycloak... "
for i in $(seq 1 "$TIMEOUT"); do
    if curl -sf "${CHATPLATFORM_KEYCLOAK_URL}/health/ready" &>/dev/null; then
        echo "OK"
        break
    fi
    if [ "$i" -eq "$TIMEOUT" ]; then echo "FAILED"; exit 1; fi
    sleep 1
done

# SpiceDB
echo -n "    SpiceDB... "
for i in $(seq 1 "$TIMEOUT"); do
    if curl -sf "http://${CHATPLATFORM_DB_HOST}:8443/healthz" &>/dev/null; then
        echo "OK"
        break
    fi
    if [ "$i" -eq "$TIMEOUT" ]; then echo "FAILED"; exit 1; fi
    sleep 1
done

echo "==> All services ready"
