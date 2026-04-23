# Chat Platform

Enterprise-focused, self-hosted, privacy-first AI chat web interface. Designed as an open source Red Hat product.

## Deployment Modes

This platform supports three deployment modes with different runtime requirements:

| Mode | Target | Auth | Database | Collaboration | RAG |
|------|--------|------|----------|---------------|-----|
| **LOCAL** | Single user, single machine | Local accounts | SQLite | No | No |
| **STANDARD** | Small team, self-hosted | Keycloak/OIDC | Postgres | Yes | Optional |
| **SCALED** | Enterprise, Kubernetes/OpenShift | Keycloak/OIDC | Postgres | Yes | Optional |

**See deployment guides:**
- [LOCAL mode](docs/guides/local-mode.md) - Minimal dependencies, single binary/container
- [STANDARD mode](docs/guides/standard-deployment.md) - Podman Quadlet for self-hosted teams
- [SCALED mode](docs/guides/scaled-deployment.md) - Kubernetes/OpenShift with horizontal scaling

---

## Architecture (STANDARD/SCALED)

- **Go API Server** — Modular monolith serving REST API and static frontend assets
- **Python AI Sidecar** — Model provider abstraction (vLLM, ramalama, OpenAI, Anthropic), RAG pipeline, embeddings
- **PostgreSQL 16 + pgvector** — Relational data, vector embeddings, persistent sessions
- **SpiceDB** — Relationship-based access control (Zanzibar-style)
- **Keycloak** — OIDC identity provider
- **React + PatternFly** — Frontend (Red Hat design system)

LOCAL mode uses: SQLite, local auth, in-memory sessions, no SpiceDB/Keycloak/RAG.

See `docs/superpowers/specs/2026-04-15-enterprise-chat-platform-design.md` for the full design specification.

## Prerequisites

- [Go 1.23+](https://go.dev/dl/)
- [Podman](https://podman.io/) with a configured system connection named `berstuk`
- GNU Make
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
make dev-up
```

This starts three containers on `berstuk`:

| Service | Address | Credentials |
|---------|---------|-------------|
| PostgreSQL | `berstuk:5432` | `chatplatform` / `devpassword` (app), `postgres` / `postgres` (admin) |
| Keycloak | `http://berstuk:8180` | Admin: `admin` / `admin` |
| SpiceDB | `berstuk:50051` | Token: `chatplatform-dev-token` |

### 2. Verify services

```bash
make dev-wait
```

### 3. Run integration tests

```bash
make test-integration
```

### 4. Check service status

```bash
make dev-status
```

### 5. View logs

```bash
make dev-logs SVC=postgres
make dev-logs SVC=keycloak
make dev-logs SVC=spicedb
```

## Dev Lifecycle

| Command | Description |
|---------|-------------|
| `make dev-up` | Start all services (idempotent) |
| `make dev-down` | Stop services (preserves data) |
| `make dev-reset` | Destroy everything and recreate from scratch |
| `make dev-status` | Show container status |
| `make dev-logs SVC=<name>` | Tail logs for postgres, keycloak, or spicedb |
| `make dev-wait` | Block until all services are healthy |
| `make test-integration` | Run integration tests against dev services |
| `make test` | Run unit tests |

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
