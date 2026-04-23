# STANDARD Mode Deployment with Podman Quadlet

**Target:** Self-hosted server or small team deployment using Podman Quadlet on a single host.

**Runtime mode:** `STANDARD`
**Providers:** Postgres, Keycloak/OIDC, SpiceDB, RAG sidecar (optional)

---

## Prerequisites

- Podman 4.4+ with Quadlet support
- Systemd
- Single host (VM or bare metal) with 4GB+ RAM
- Ports available: 8080 (API), 8180 (Keycloak), 5432 (Postgres), 50051 (SpiceDB), 50052 (RAG)

---

## Quick Start

1. **Copy Quadlet files** to `~/.config/containers/systemd/`:

```bash
mkdir -p ~/.config/containers/systemd
cp deploy/quadlet/*.container ~/.config/containers/systemd/
cp deploy/quadlet/*.volume ~/.config/containers/systemd/
cp deploy/quadlet/*.network ~/.config/containers/systemd/
```

2. **Reload systemd**:

```bash
systemctl --user daemon-reload
```

3. **Start services**:

```bash
# Start network first
systemctl --user start chatplatform.network

# Start backing services
systemctl --user start chatplatform-postgres
systemctl --user start chatplatform-keycloak
systemctl --user start chatplatform-spicedb

# Optional: Start RAG sidecar (only if RAG features needed)
systemctl --user start chatplatform-sidecar

# Start API server
systemctl --user start chatplatform-api
```

4. **Verify**:

```bash
curl http://localhost:8080/healthz
curl http://localhost:8080/readyz
```

---

## Configuration

### Required Secrets

Update these in `chatplatform-api.container` before starting:

| Variable | Default | Production Value |
|----------|---------|------------------|
| `CHATPLATFORM_DB_PASSWORD` | `postgres` | Strong password |
| `CHATPLATFORM_KEYCLOAK_CLIENT_SECRET` | `dev-client-secret` | From Keycloak client |
| `CHATPLATFORM_SPICEDB_TOKEN` | `chatplatform-dev-token` | Random secure token |

### External Access

For access from other hosts or behind a reverse proxy:

1. Set `CHATPLATFORM_EXTERNAL_URL` in `chatplatform-api.container`:

```
Environment=CHATPLATFORM_EXTERNAL_URL=https://chat.example.com
```

2. Update Keycloak redirect URIs to match the external URL.

3. Configure reverse proxy (nginx, Caddy, Traefik) to forward to `localhost:8080`.

---

## Authorization Model

The platform uses a unified principal-based authorization model:

### Authentication Methods

| Method | Principal Type | Use Case |
|--------|---------------|----------|
| Web session | `user` | Browser-based UI access |
| CLI PKCE/OIDC bearer | `user` | Human CLI users (`chatplatform login`) |
| Personal Access Token (PAT) | `user` (delegated) | Automation with user scopes |
| Client credentials | `service_account` | Machine-to-machine automation |

### Workspace Permissions

All workspace-scoped operations require SpiceDB permission checks:

- `workspace:view` — List resources, view metadata
- `workspace:edit` — Modify workspace settings
- `workspace:manage` — Full admin (delete, manage members)
- `workspace:use_tools` — Access MCP tools (`GET /mcp/tools`)
- `workspace:use_prompts` — Create/use prompt templates
- `workspace:use_documents` — Upload/view documents
- `workspace:run_agents` — Execute agent runs
- `workspace:manage_integrations` — Add/remove MCP servers
- `workspace:view_billing` — View usage/costs

### Service Account Setup

For automation workflows, create a Keycloak confidential client:

1. **Create client in Keycloak:**
   - Client ID: `automation-bot`
   - Access Type: `confidential`
   - Service Accounts Enabled: `ON`
   - Standard Flow: `OFF`

2. **Obtain client credentials** from Keycloak client settings

3. **Grant workspace access** via API (as workspace admin):
   ```bash
   curl -X POST http://localhost:8080/api/v1/workspaces/{workspace_id}/members \
     -H "Authorization: Bearer ${ADMIN_TOKEN}" \
     -H "Content-Type: application/json" \
     -d '{"user_id": "automation-bot", "role": "viewer"}'
   ```

4. **Authenticate** using client credentials:
   ```bash
   TOKEN=$(curl -X POST http://localhost:8180/realms/chatplatform/protocol/openid-connect/token \
     -d "grant_type=client_credentials" \
     -d "client_id=automation-bot" \
     -d "client_secret=${CLIENT_SECRET}" | jq -r .access_token)
   ```

5. **Use token** for API requests:
   ```bash
   curl http://localhost:8080/api/v1/mcp/tools?workspace_id={id} \
     -H "Authorization: Bearer ${TOKEN}"
   ```

### Actor vs Billing Owner

- **Actor:** The authenticated user or service account making the request
- **Billing workspace:** The workspace that incurs usage charges

A service account acting in a workspace is billed to the workspace, not to any user account.

---

## Optional: Disable RAG

If RAG features are not needed:

1. In `chatplatform-api.container`, change:
   ```
   Environment=CHATPLATFORM_RAG_PROVIDER=disabled
   ```

2. Do not start `chatplatform-sidecar.service`.

---

## Monitoring

### Health Checks

- **Liveness**: `GET /healthz` (returns 200 when server is running)
- **Readiness**: `GET /readyz` (returns service status + mode/providers)

### Logs

```bash
journalctl --user -u chatplatform-api -f
journalctl --user -u chatplatform-postgres -f
journalctl --user -u chatplatform-keycloak -f
journalctl --user -u chatplatform-spicedb -f
```

---

## Backup

### Database

```bash
podman exec chatplatform-postgres pg_dump -U postgres chatplatform > backup.sql
```

### Volumes

```bash
podman volume export chatplatform-postgres-data --output postgres-data.tar
```

---

## Troubleshooting

### API won't start

1. Check dependencies are healthy:
   ```bash
   systemctl --user status chatplatform-postgres
   systemctl --user status chatplatform-keycloak
   systemctl --user status chatplatform-spicedb
   ```

2. Check API logs:
   ```bash
   journalctl --user -u chatplatform-api --no-pager | tail -50
   ```

### Keycloak login fails

1. Verify `CHATPLATFORM_EXTERNAL_URL` matches how users access the app
2. Check Keycloak client redirect URIs include `${EXTERNAL_URL}/api/v1/auth/callback`
3. Ensure Keycloak realm is configured (see `deploy/dev/keycloak/chatplatform-realm.json`)

### SpiceDB authorization errors

1. Verify SpiceDB is healthy: `curl http://localhost:8443/healthz`
2. Check schema is loaded: Deploy schema from `deploy/dev/spicedb/schema.zed`
3. Verify token matches in both API and SpiceDB containers

---

## Upgrade Procedure

1. **Stop API** (keeps user sessions):
   ```bash
   systemctl --user stop chatplatform-api
   ```

2. **Pull new images**:
   ```bash
   podman pull quay.io/redhat/chatplatform-api:latest
   ```

3. **Run migrations** (automatic on API startup)

4. **Start API**:
   ```bash
   systemctl --user start chatplatform-api
   ```

5. **Verify readiness**:
   ```bash
   curl http://localhost:8080/readyz
   ```

---

## Port Reference

| Service | Port | Purpose |
|---------|------|---------|
| API | 8080 | HTTP API + frontend |
| Keycloak | 8180 | Identity provider UI |
| Postgres | 5432 | Database |
| SpiceDB | 50051 | gRPC authorization |
| SpiceDB | 8443 | HTTP health/metrics |
| RAG Sidecar | 50052 | gRPC embeddings |
