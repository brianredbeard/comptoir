# SCALED Mode Deployment with Kubernetes/OpenShift

**Target:** Kubernetes or OpenShift cluster with horizontal scaling and external dependencies.

**Runtime mode:** `SCALED`
**Providers:** Postgres (external), Keycloak/OIDC (external), SpiceDB (external or in-cluster), RAG sidecar, postgres-backed sessions

---

## Prerequisites

- Kubernetes 1.24+ or OpenShift 4.12+
- Helm 3.8+
- External Postgres instance or in-cluster Postgres operator
- External Keycloak/OIDC provider or in-cluster deployment
- A storage class that can provision a `ReadWriteMany` volume for multiple API replicas
- Ingress controller (Kubernetes) or Route (OpenShift)

---

## Quick Start

1. **Create namespace**:

```bash
kubectl create namespace chatplatform
```

2. **Create secrets**:

```bash
# Database credentials
kubectl create secret generic chatplatform-db-credentials \
  --from-literal=password='your-db-password' \
  -n chatplatform

# OIDC client secret
kubectl create secret generic chatplatform-oidc-credentials \
  --from-literal=client-secret='your-keycloak-secret' \
  -n chatplatform

# SpiceDB token
kubectl create secret generic chatplatform-spicedb-credentials \
  --from-literal=token='your-spicedb-token' \
  -n chatplatform
```

3. **Configure values**:

Create `values-production.yaml`:

```yaml
mode: scaled
externalURL: https://chat.example.com

providers:
  auth: oidc
  authz: spicedb
  session: postgres
  db: postgres
  rag: sidecar

database:
  host: postgres.example.com
  port: 5432
  name: chatplatform
  user: chatplatform
  sslMode: require

keycloak:
  url: https://sso.example.com
  realm: chatplatform
  clientId: chatplatform-app

spicedb:
  endpoint: spicedb.chatplatform.svc:50051
  insecure: false

ingress:
  enabled: true
  className: nginx
  hosts:
    - host: chat.example.com
      paths:
        - path: /
          pathType: Prefix
  tls:
    - secretName: chatplatform-tls
      hosts:
        - chat.example.com

api:
  replicas: 3  # Horizontal scaling
  resources:
    limits:
      cpu: "2"
      memory: 512Mi
    requests:
      cpu: 500m
      memory: 256Mi

uploads:
  accessModes:
    - ReadWriteMany
  size: 10Gi
  storageClassName: your-shared-storage-class
  fsGroup: 1001
```

The chart creates an upload claim unless `uploads.existingClaim` names one. API replicas share this volume so attachments survive pod replacement and remain available across replicas. A single API replica can use the default `ReadWriteOnce` claim. Set `uploads.fsGroup` to a value allowed by your cluster's security policy and writable by the volume.

4. **Install chart**:

```bash
helm install chatplatform deploy/helm/chatplatform \
  -f values-production.yaml \
  -n chatplatform
```

5. **Verify**:

```bash
kubectl get pods -n chatplatform
kubectl logs -f deployment/chatplatform-api -n chatplatform
curl https://chat.example.com/healthz
curl https://chat.example.com/readyz
```

---

## OpenShift Route

For OpenShift, disable ingress and use a Route instead:

```yaml
ingress:
  enabled: false

# Create route separately:
# oc expose service chatplatform-api --hostname=chat.apps.cluster.example.com
```

---

## Session Portability

SCALED mode uses postgres-backed sessions to survive replica restarts and rolling deploys. Sessions are stored in the `sessions` table and remain valid across all replicas.

**No sticky sessions needed** - session affinity is handled by the postgres session store.

---

## Horizontal Scaling

### API Replicas

Set `api.replicas` based on load:

For more than one replica, configure `uploads.accessModes` with `ReadWriteMany` and provision a shared volume. Helm rejects multiple replicas with the default `ReadWriteOnce` setting.

- **Low** (< 100 users): 2-3 replicas
- **Medium** (100-1000 users): 3-5 replicas
- **High** (1000+ users): 5+ replicas with HPA

### Autoscaling

```yaml
api:
  autoscaling:
    enabled: true
    minReplicas: 3
    maxReplicas: 10
    targetCPUUtilizationPercentage: 70
```

---

## External Dependencies

### Postgres

- **Min version**: PostgreSQL 14+ with pgvector extension
- **Capacity**: 10GB+ for production
- **Backups**: Automated daily snapshots required
- **Connection pooling**: PgBouncer recommended for 100+ users

### Keycloak

- **Redirect URIs**: Must include `${externalURL}/api/v1/auth/callback`
- **Client type**: Confidential
- **Scopes**: `openid`, `profile`, `email`
- **Groups claim**: Include user groups in ID token

### SpiceDB

- **Deployment**: In-cluster or external
- **Schema**: Deploy from `deploy/dev/spicedb/schema.zed` (includes workspace capability permissions)
- **Token**: Secure preshared key
- **Required definitions**: `user`, `service_account`, `workspace` with capability permissions (`use_tools`, `use_prompts`, `use_documents`, `run_agents`, `manage_integrations`, `view_billing`)

---

## Authorization Model

The platform uses a unified principal-based authorization system:

### Authentication Methods

| Method | Principal Type | Auth Flow |
|--------|---------------|-----------|
| Web session | `user` | OIDC authorization code flow |
| CLI bearer token | `user` | PKCE flow via `chatplatform login` |
| Personal Access Token | `user` (delegated) | Bearer token with scopes |
| Client credentials | `service_account` | OAuth2 client credentials grant |

### Service Account Setup for Automation

1. **Create Keycloak confidential client** with service accounts enabled
2. **Grant workspace access** - workspace admin adds service account via member management API
3. **Authenticate** using client credentials grant to obtain bearer token
4. **Authorization** - service accounts use the same SpiceDB permission checks as users

Service accounts without workspace relationships receive 403 Forbidden on workspace-scoped endpoints.

### Actor vs Billing Attribution

- **Actor**: Authenticated principal (user or service account) making the request
- **Billing workspace**: Workspace incurring the usage charge

Audit logs and usage records capture both actor identity and billing workspace. Service account actions are billed to the workspace, not to a user account.

---

## Monitoring

### Readiness Probe

The `/readyz` endpoint reports:
- Mode and providers
- Database connectivity
- SpiceDB health
- RAG sidecar status

### Metrics

Prometheus metrics available at `/metrics`:
- `chatplatform_rebac_checks_total` - Authorization checks
- `chatplatform_rebac_check_duration_seconds` - Authorization latency

---

## Troubleshooting

### Pods crash-looping

1. Check logs: `kubectl logs deployment/chatplatform-api -n chatplatform`
2. Verify secrets exist and are correctly named
3. Check database connectivity from pod

### Sessions not persisting across replicas

1. Verify `CHATPLATFORM_SESSION_PROVIDER=postgres` in deployment
2. Check `sessions` table exists in database
3. Confirm postgres connection is healthy

### OIDC redirect fails

1. Verify `externalURL` matches the ingress/route hostname exactly
2. Update Keycloak redirect URIs to match `${externalURL}/api/v1/auth/callback`
3. Check ingress TLS termination if using HTTPS

---

## Upgrade Procedure

1. **Backup database**:
   ```bash
   kubectl exec -n chatplatform deployment/postgres -- pg_dump chatplatform > backup.sql
   ```

2. **Rolling update**:
   ```bash
   helm upgrade chatplatform deploy/helm/chatplatform \
     -f values-production.yaml \
     -n chatplatform
   ```

3. **Migrations run automatically** on pod startup.

4. **Verify health**:
   ```bash
   kubectl rollout status deployment/chatplatform-api -n chatplatform
   curl https://chat.example.com/readyz
   ```

---

## Cost Optimization

### Lower environments

For staging/dev clusters:

```yaml
api:
  replicas: 1
  resources:
    requests:
      cpu: 100m
      memory: 128Mi

sidecar:
  replicas: 0  # Disable RAG in non-production

providers:
  rag: disabled
```

### Node affinity

Pin to specific node pools:

```yaml
api:
  nodeSelector:
    workload: chatplatform
  tolerations:
    - key: chatplatform
      operator: Equal
      value: "true"
      effect: NoSchedule
```
