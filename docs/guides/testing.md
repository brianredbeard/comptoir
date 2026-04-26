# Testing Guide

This repository uses three different test modes with different expectations.

## Unit Tests

- Commands: `go test ./...`, `cd web && npm test`
- Expectation: self-contained and runnable in a normal developer environment
- Failure meaning: code or test regression

## Integration Tests

- Commands: `make test-integration`, `go test -tags integration -v -count=1 ./test/integration/...`
- Expectation: require configured and reachable dev infrastructure
- Required services: PostgreSQL, SpiceDB, Keycloak
- Required config: `CHATPLATFORM_DB_*`, `CHATPLATFORM_SPICEDB_*`, `CHATPLATFORM_KEYCLOAK_*`

Integration tests are intentionally fail-fast.

- Missing required environment variables is a configuration error and should fail immediately.
- Configured but unreachable services is a dev-stack health error and should fail immediately.
- These tests are not designed to silently skip when required infrastructure is absent.

The exception is execution-provider-dependent coverage:

- Tests that require model-provider credentials may skip when optional provider credentials are not configured.
- This skip behavior is limited to provider-dependent execution paths, not core infra dependencies.

## E2E Tests

- Command: `make test-e2e`
- Expectation: run against a fully running stack
- Failure meaning: stack health issue, broken cross-service contract, or product regression

## Recommended Workflow

1. Run unit tests during normal development.
2. Run `make test-integration` only when the dev stack is expected to be up and reachable.
3. Treat integration preflight failures as setup problems first, not skipped coverage.
