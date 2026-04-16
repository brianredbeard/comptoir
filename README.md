# Chat Platform

Enterprise-focused, self-hosted, privacy-first AI chat web interface. Designed as an open source Red Hat product.

## Architecture

- **Go API Server** — Modular monolith serving REST API, WebSocket, and static frontend assets
- **Python AI Sidecar** — Model provider abstraction (vLLM, ramalama, OpenAI, Anthropic), RAG pipeline, embeddings
- **PostgreSQL 16 + pgvector** — Single data layer for relational data, vector embeddings, and full-text search
- **SpiceDB** — Relationship-based access control (Zanzibar-style)
- **Keycloak** — OIDC identity provider
- **React + PatternFly** — Frontend (Red Hat design system)

See `docs/superpowers/specs/2026-04-15-enterprise-chat-platform-design.md` for the full design specification.

## Prerequisites

- [Go 1.23+](https://go.dev/dl/)
- [Podman](https://podman.io/) with a configured system connection named `berstuk`
- [just](https://github.com/casey/just) command runner
- `psql` client (for manual database inspection)

### Verify Podman connection

```bash
podman system connection list
# Should show "berstuk" in the list

podman --connection berstuk info
# Should return system info from the remote host
```

## Quick Start

### 1. Start dev services

```bash
just dev-up
```

This starts three containers on `berstuk`:

| Service | Address | Credentials |
|---------|---------|-------------|
| PostgreSQL | `berstuk:5432` | `chatplatform` / `devpassword` (app), `postgres` / `postgres` (admin) |
| Keycloak | `http://berstuk:8180` | Admin: `admin` / `admin` |
| SpiceDB | `berstuk:50051` | Token: `chatplatform-dev-token` |

### 2. Verify services

```bash
just dev-wait
```

### 3. Run integration tests

```bash
just test-integration
```

### 4. Check service status

```bash
just dev-status
```

### 5. View logs

```bash
just dev-logs postgres
just dev-logs keycloak
just dev-logs spicedb
```

## Dev Lifecycle

| Command | Description |
|---------|-------------|
| `just dev-up` | Start all services (idempotent) |
| `just dev-down` | Stop services (preserves data) |
| `just dev-reset` | Destroy everything and recreate from scratch |
| `just dev-status` | Show container status |
| `just dev-logs <service>` | Tail logs for postgres, keycloak, or spicedb |
| `just dev-wait` | Block until all services are healthy |
| `just test-integration` | Run integration tests against dev services |
| `just test` | Run unit tests |

## Test Users (Keycloak)

| Username | Password | Groups | Role |
|----------|----------|--------|------|
| `admin` | `admin` | `platform-admins` | Platform administrator |
| `alice` | `alice` | `engineering` | Standard user |
| `bob` | `bob` | `data-science` | Standard user |

## Environment

Copy `.env.dev` and modify if your Podman connection or host differs from the defaults.

## Project Structure

```
cmd/                    # Application entrypoints (server, cli, tui)
internal/               # Go domain modules (auth, chat, rebac, etc.)
pkg/                    # Shared types (API models, domain types)
deploy/
  dev/                  # Dev infrastructure (scripts, configs)
  quadlet/              # Production Quadlet unit files
test/
  integration/          # Integration tests against real services
docs/
  superpowers/
    specs/              # Design specifications
    plans/              # Implementation plans
```
