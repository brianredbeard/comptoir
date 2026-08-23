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
- **Start the server under test with rate limiting disabled** (`CHATPLATFORM_RATE_LIMIT_RPS=0`). The suite issues many requests in a few seconds from a single IP; the default per-IP limit (20 rps) otherwise trips and the tests see spurious `429`s.
- The `TestE2E_CostTracking_*` tests require a configured, reachable LLM provider (and Vault for provider credentials). Without one they fail on `424 (no LLM provider)`; treat as environment-dependent, not a product regression.

## Coverage

Go coverage is wired through `go test -cover`. Generated protobuf, vendored, and
test-only helper packages are excluded so the percentage reflects hand-written code.

- `make test-coverage` — per-package unit coverage. Writes `coverage.out` and an
  HTML report (`coverage.html`) and prints the total. Fast; no dev stack needed.
- `make test-coverage-all` — merged **unit + integration** coverage via
  `-test.gocoverdir` + `go tool covdata`. Requires the dev stack (same env as
  `make test-integration`). This is the accurate picture: much of the server code
  (e.g. `cmd/server`, `internal/chat`) is exercised by integration tests, so the
  unit-only number understates real coverage.
- `make test-coverage-check` — fails if the total is below `COVERAGE_MIN`
  (default 45%). Override with `make test-coverage-check COVERAGE_MIN=50`. Intended
  as a regression floor to ratchet upward over time.

Inspect gaps with `go tool cover -func=coverage.out` (per-function) or open
`coverage.html` (per-line, in-browser). Coverage artifacts are git-ignored.

## CI

- `.github/workflows/ci.yml` (GitHub / Gitea Actions) runs build + vet + the unit
  coverage gate (`make test-coverage-check`) on every push/PR — no services needed.
- `.github/workflows/integration.yml` stands up Postgres + SpiceDB + Keycloak via
  `deploy/ci/docker-compose.yml` (mirroring `dev-up.sh`) and reports **merged**
  unit + integration coverage. It is **manual (`workflow_dispatch`) until validated
  on a runner** — flip it to `push`/`pull_request` once it passes.
- `make migrate` applies the Postgres schema standalone (idempotent) — CI uses it
  because integration tests need a migrated DB without booting the server.

## Recommended Workflow

1. Run unit tests during normal development.
2. Run `make test-integration` only when the dev stack is expected to be up and reachable.
3. Treat integration preflight failures as setup problems first, not skipped coverage.
4. Check coverage with `make test-coverage` (fast) or `make test-coverage-all`
   (accurate, needs the stack) before merging changes to critical packages.
