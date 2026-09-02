# Chat Platform STANDARD Deployment Profile

This directory contains hardened container and environment configurations for **STANDARD (production)** deployments of the Chat Platform. These configurations address the security findings in TM-001 (deployment hardening).

## Overview

The STANDARD profile differs from the DEV stack in four critical ways:

1. **Externalized Secrets** — No hardcoded credentials; all secrets sourced from operator-provided environment files (outside the repository).
2. **Internal-Only Datastore Ports** — PostgreSQL, SpiceDB, and Vault do NOT publish ports to the host; reach them only via the internal `chatplatform` network.
3. **Sealed, Non-Dev Vault** — No in-memory `server -dev` mode; Vault is either externally managed (recommended) or runs with a sealed, persistent storage backend.
4. **TLS** — All exposed endpoints (API, Keycloak, Vault) terminate TLS via an ingress controller / reverse proxy, or configure TLS directly in the container.

## Deployment Model

The STANDARD profile assumes:

- **Kubernetes (recommended)** or **Podman systemd** with host isolation.
- **Secrets are operator-managed** (Kubernetes Secrets, Podman secrets, or environment files in `/etc/chatplatform/`).
- **TLS ingress** (e.g., HAProxy, nginx, Istio Ingress) terminates TLS and routes to the internal API service.
- **External Vault** (HashiCorp Vault, or other secret manager) for key rotation and gateway-key storage.
- **Persistent PostgreSQL**, **persistent Keycloak DB**, and **persistent SpiceDB DB** (NOT in-container).

## File Structure

### Container Files

- **`chatplatform-postgres.container`** — PostgreSQL + pgvector, no published ports, secrets from env file.
- **`chatplatform-spicedb.container`** — SpiceDB authorization, internal network only, strong token from env file.
- **`chatplatform-keycloak.container`** — Keycloak OIDC, persistent PostgreSQL backend, strong admin password.
- **`chatplatform-vault.container`** — Vault (if self-managed; external Vault recommended).
- **`chatplatform-api.container`** — Chat Platform API, STANDARD mode, TLS-required database and SpiceDB.
- **`chatplatform-sidecar.container`** — AI Sidecar, internal network, requires auth token.

### Environment Files (Examples)

Each `*.env.example` file shows the secrets and configuration the **operator must provide**:

- `postgres.env.example` — PostgreSQL user/password.
- `spicedb.env.example` — SpiceDB datastore URI and gRPC token.
- `keycloak.env.example` — Keycloak admin credentials and PostgreSQL backend config.
- `api.env.example` — API secrets: DB credentials, Keycloak client secret, SpiceDB token, Vault token, gateway-key HMAC, bootstrap admins, external URLs.
- `sidecar.env.example` — Sidecar secrets: database URL, auth token, TLS paths.

## Operator Checklist

### 1. Create Operator Environment Files

Do **NOT commit real secrets**. Create these files on the deployment host:

```bash
# Create secret directory (protected)
sudo mkdir -p /etc/chatplatform
sudo chmod 700 /etc/chatplatform

# Copy and populate each example file
sudo cp deploy/standard/postgres.env.example /etc/chatplatform/postgres.env
sudo cp deploy/standard/spicedb.env.example /etc/chatplatform/spicedb.env
sudo cp deploy/standard/keycloak.env.example /etc/chatplatform/keycloak.env
sudo cp deploy/standard/api.env.example /etc/chatplatform/api.env
sudo cp deploy/standard/sidecar.env.example /etc/chatplatform/sidecar.env

# Restrict file permissions
sudo chmod 600 /etc/chatplatform/*.env
```

### 2. Generate Secrets

Generate strong, unique secrets for each service:

```bash
# Generate SpiceDB gRPC token
openssl rand -hex 32

# Generate HMAC secret for gateway-key auth
openssl rand -hex 32

# Generate encryption key (if Vault is unavailable)
openssl rand -hex 32

# Generate sidecar auth token
openssl rand -hex 32

# PostgreSQL passwords, Keycloak admin password, etc. — use a password manager
```

### 3. Configure Persistent Databases

The STANDARD profile requires persistent database backends:

- **PostgreSQL:** Deploy a PostgreSQL 16+ instance (managed service, external container, etc.) with:
  - A `chatplatform` user for the API.
  - A `chatplatform_spicedb` database for SpiceDB.
  - A `keycloak` database for Keycloak.
  - TLS connections (`sslmode=require`).

- **Keycloak:** Use the external PostgreSQL backend (not the in-container H2).

- **SpiceDB:** Uses the PostgreSQL `chatplatform_spicedb` database (shared with the main app is an option).

### 4. Configure Vault

**Recommended:** Use an external Vault instance (HashiCorp Cloud Platform, self-managed, or other secret manager).

**If self-managed:**
- Deploy Vault with a sealed, persistent storage backend (file, PostgreSQL, Raft, or Consul).
- Perform initial unseal and root-token generation **outside** this deployment.
- Configure Vault TLS with a signed certificate.
- Point `CHATPLATFORM_VAULT_ADDR` to the Vault server.
- Populate `VAULT_TOKEN` with a long-lived auth token (AppRole, JWT, or other).

**If external Vault:**
- Simply disable the `chatplatform-vault.container` service:
  ```bash
  systemctl disable --now chatplatform-vault.service
  ```

### 5. Configure TLS Ingress

The API and other exposed services require TLS termination. Use one of:

- **Kubernetes Ingress** (e.g., Istio, nginx-ingress) with a signed certificate.
- **HAProxy / nginx reverse proxy** with TLS termination.
- **Container TLS** (if deploying a single-container Keycloak or API with TLS; see `KC_HTTPS_*` and similar options).

Example HAProxy frontend for the API:

```haproxy
frontend api_frontend
    bind 0.0.0.0:443 ssl crt /etc/ssl/certs/api.pem
    default_backend api_backend

backend api_backend
    server api_local localhost:8080 check
```

### 6. Set Bootstrap Admins

Provide one or more UUID(s) in `CHATPLATFORM_BOOTSTRAP_ADMINS` to grant initial platform-admin access:

```bash
BOOTSTRAP_ADMINS="550e8400-e29b-41d4-a716-446655440000,650e8400-e29b-41d4-a716-446655440001"
```

These users are created as `platform:system#bootstrap_admin@user:<uuid>` in SpiceDB on startup (immutable).

### 7. Load Initial Data (Keycloak Realm, SpiceDB Schema)

The STANDARD profile does NOT auto-import data. Before starting the API, ensure:

- **Keycloak:** The realm is imported and configured with clients, users, and roles. (Consider using Keycloak's `IMPORT_REALM` or an automation script.)
- **SpiceDB:** The permission schema is loaded (e.g., `zed schema write <schema.zed>`).

Example:

```bash
# Load SpiceDB schema
podman exec chatplatform-spicedb \
  zed schema write /dev/stdin \
  --endpoint chatplatform-spicedb:50051 \
  --token "<SPICEDB_TOKEN>" \
  --insecure < deploy/dev/spicedb/schema.zed

# (Keycloak: use the admin console or import realm JSON)
```

### 8. Systemd Service Files (Podman)

If deploying with Podman + systemd (not Kubernetes), generate systemd units from the quadlet files:

```bash
cp deploy/standard/*.container /etc/containers/systemd/

# Regenerate systemd units
systemctl daemon-reload

# Start services
systemctl start chatplatform-postgres.service
systemctl start chatplatform-spicedb.service
systemctl start chatplatform-keycloak.service
systemctl start chatplatform-vault.service  # (if self-managed)
systemctl start chatplatform-api.service
systemctl start chatplatform-sidecar.service

# Enable on boot
systemctl enable chatplatform-postgres.service chatplatform-spicedb.service \
  chatplatform-keycloak.service chatplatform-api.service chatplatform-sidecar.service
```

## Network Isolation

The STANDARD profile uses the `chatplatform` internal network:

- **Datastore ports (5432, 50051, 8200, etc.)** are NOT published to the host.
- All service-to-service communication occurs over the internal network.
- Only the **API port (8080)** is published, and it should be accessed via an ingress controller / reverse proxy (not directly).

This prevents accidental exposure of datastore credentials and reduces the attack surface.

## Security Properties

### Secrets

✓ No hardcoded secrets in the committed configuration.
✓ Operators source secrets from environment files (outside the repository).
✓ Vault is available for key rotation and gateway-key storage.

### Network

✓ Datastore ports are internal-only.
✓ API is exposed via TLS ingress (not direct access).
✓ SpiceDB and Vault are reachable only from the API container.

### Vault

✓ Non-dev mode (sealed, persistent, or external).
✓ TLS recommended for Vault communication.
✓ Root token is operator-managed (not in container logs or env files).

### Databases

✓ TLS for database connections (`sslmode=require`).
✓ Strong passwords for all database users.
✓ Persistent storage backends (not in-container).

## Troubleshooting

### Missing Environment Variables

If services fail to start, check for missing environment files:

```bash
# Verify environment files exist
ls -la /etc/chatplatform/*.env

# Check service logs
systemctl status chatplatform-api.service
journalctl -u chatplatform-api.service -n 50
```

### Database Connection Issues

If the API can't connect to PostgreSQL:

- Verify `CHATPLATFORM_DB_SSLMODE=require` is set.
- Ensure the PostgreSQL server is reachable from the container (network/firewall).
- Check PostgreSQL logs for authentication errors.

### Vault Unsealing

If Vault is self-managed and sealed:

```bash
# Unseal Vault using operator-managed keys
podman exec chatplatform-vault vault unseal <KEY1>
podman exec chatplatform-vault vault unseal <KEY2>
# ... (up to the unseal threshold)
```

### SpiceDB Schema Loading

If SpiceDB starts but the schema is missing:

```bash
# Load the schema from the dev directory
podman exec chatplatform-spicedb \
  zed schema write /dev/stdin \
  --endpoint localhost:50051 \
  --token "<SPICEDB_TOKEN>" \
  --insecure < deploy/dev/spicedb/schema.zed
```

## Comparison: DEV vs. STANDARD

| Aspect | DEV | STANDARD |
|--------|-----|----------|
| **Secrets** | Hardcoded in containers | Operator-provided env files |
| **Datastore Ports** | Published to host (5432, 50051, 8200) | Internal network only |
| **Vault Mode** | `server -dev` (in-memory, root token) | External or sealed self-managed |
| **TLS** | None (HTTP) | Required for all exposed endpoints |
| **Database Backends** | In-container (or local volumes) | External PostgreSQL |
| **Keycloak Mode** | `start-dev` (H2 in-memory) | `start` (external PostgreSQL) |
| **Use Case** | Local development, testing | Production deployments |

## Further Reading

- **TM-001 Threat Model Finding:** Deployment configuration hardening.
- **Vault Documentation:** https://www.vaultproject.io/docs
- **Keycloak Production:** https://www.keycloak.org/server/installation
- **SpiceDB Production:** https://authzed.com/docs/deployment/production
- **Chat Platform Security Guide:** `docs/guides/security.md` (if available).

## Support

For issues or questions regarding the STANDARD profile, contact the platform security team or refer to the threat-model remediation documentation.
