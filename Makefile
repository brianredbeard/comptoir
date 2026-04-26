# Chat Platform — Development Commands
# Requires: podman, make, go

include .env.dev
export

.PHONY: help dev-up dev-down dev-reset dev-wait dev-status dev-logs \
        test test-integration test-execution test-e2e proto-gen web-build build docker-build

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

# Defaults
TIMEOUT ?= 60
SVC ?= postgres
