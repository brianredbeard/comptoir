# Chat Platform — Development Commands
# Requires: podman, make, go

# Optional so targets that don't need the dev stack (build, vet, unit coverage)
# work in CI where .env.dev is absent.
-include .env.dev
export

.PHONY: help dev-up dev-down dev-reset dev-wait dev-status dev-logs \
        test test-integration test-execution test-e2e \
        test-coverage test-coverage-all test-coverage-check migrate \
        proto-gen web-build build docker-build

help: ## Show available commands
	@grep -hE '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  %-20s %s\n", $$1, $$2}'

# --- Dev Infrastructure ---

dev-up: ## Start all dev services on berstuk
	./deploy/dev/scripts/dev-up.sh

dev-down: ## Stop all dev services (preserves data)
	./deploy/dev/scripts/dev-down.sh

dev-reset: ## Destroy and recreate all dev services (deletes data)
	./deploy/dev/scripts/dev-reset.sh

dev-wait: ## Wait for all dev services to be healthy
	./deploy/dev/scripts/wait-for-services.sh $(TIMEOUT)

dev-status: ## Show status of dev service containers
	podman --connection $(PODMAN_CONNECTION) ps \
		--filter name=chatplatform \
		--format "table {{.Names}}\t{{.Status}}\t{{.Ports}}"

dev-logs: ## Show logs for a service (usage: make dev-logs SVC=postgres)
	podman --connection $(PODMAN_CONNECTION) logs -f chatplatform-$(SVC)

# --- Code Generation ---

proto-gen: ## Regenerate gRPC stubs from proto files
	cd proto && buf generate

# --- Build ---

web-build: ## Build React frontend
	cd web && npm run build
	rm -rf internal/assets/dist
	cp -r web/dist internal/assets/dist

build: web-build ## Build Go binary with embedded frontend
	go build -o chatplatform-server ./cmd/server
	go build -o chatui ./cmd/cli

docker-build: ## Build Docker images for API server and sidecar
	podman build -t chatplatform-api .
	podman build -t chatplatform-ai-sidecar ai-sidecar/

# --- Tests ---

# Unit tests are expected to be self-contained.
# Integration tests are intentionally fail-fast:
# - missing required env vars is a configuration error
# - unreachable dev services is a stack health error
# Provider-backed execution coverage may still skip when optional model credentials are absent.

test-integration: ## Run fail-fast integration tests against configured dev services
	go test -tags integration -v -count=1 ./test/integration/...

test-execution: ## Run provider-backed execution integration tests
	go test -tags integration -v -count=1 -timeout 180s -run 'TestExecutionFixture|TestAgentExecutionE2E|TestMCPHarness|TestMCPExecution|TestExecutionReliability' ./test/integration/...

test-e2e: ## Run E2E tests against running stack
	go test -tags e2e -v -count=1 ./test/e2e/...

test: ## Run all unit tests
	go test ./...

# --- Coverage ---
#
# Packages measured for coverage exclude generated protobuf, vendored code, and
# test-only helper packages so the percentage reflects real, hand-written code.
# Lazy (=) so `go list` only runs for the coverage targets, not every `make`.
COVER_PKGS = $(shell go list ./... | grep -vE '/(gen|proto|node_modules|mockprovider)(/|$$)')
COVER_PKG_CSV = $(shell echo "$(COVER_PKGS)" | tr ' ' ',')
COVERAGE_MIN ?= 60

test-coverage: ## Unit coverage per package (excl. generated code) → coverage.out + coverage.html
	go test -covermode=atomic -coverprofile=coverage.out $(COVER_PKGS)
	@go tool cover -func=coverage.out | tail -1
	@go tool cover -html=coverage.out -o coverage.html
	@echo "HTML report: coverage.html"

test-coverage-all: ## Merged unit + integration coverage (requires dev stack) → coverage.out
	rm -rf coverage-data && mkdir -p coverage-data
	go test -covermode=atomic -coverpkg=$(COVER_PKG_CSV) $(COVER_PKGS) -args -test.gocoverdir=$(CURDIR)/coverage-data
	go test -tags integration -covermode=atomic -coverpkg=$(COVER_PKG_CSV) ./test/integration/... -args -test.gocoverdir=$(CURDIR)/coverage-data
	go tool covdata textfmt -i=coverage-data -o=coverage.out
	@go tool cover -func=coverage.out | tail -1
	@go tool cover -html=coverage.out -o coverage.html
	@echo "HTML report: coverage.html"

test-coverage-check: test-coverage ## Fail if total coverage < COVERAGE_MIN (default 45%)
	@total=$$(go tool cover -func=coverage.out | awk '/^total:/ {gsub("%","",$$3); print $$3}'); \
	echo "total coverage: $$total% (minimum $(COVERAGE_MIN)%)"; \
	awk -v t="$$total" -v m="$(COVERAGE_MIN)" 'BEGIN { exit (t+0 < m+0) }' || \
	  { echo "FAIL: coverage $$total% is below minimum $(COVERAGE_MIN)%"; exit 1; }

# --- Database ---

migrate: ## Apply Postgres schema migrations (idempotent; uses CHATPLATFORM_DB_* env)
	go run ./cmd/migrate

# Defaults
TIMEOUT ?= 60
SVC ?= postgres
