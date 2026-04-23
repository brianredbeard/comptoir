# LOCAL Mode Deployment

**Target:** Single-user, single-machine deployment with minimal dependencies.

**Runtime mode:** `LOCAL`
**Providers:** SQLite, local auth, in-memory sessions, no RAG
**Use case:** Personal use, development, embedded scenarios

---

## Quick Start (Binary)

1. **Set mode**:

```bash
export CHATPLATFORM_MODE=local
export CHATPLATFORM_SQLITE_PATH=./data/chatplatform.db
```

2. **Run server**:

```bash
./chatplatform-server
```

3. **Access**:

Open `http://localhost:8080` in your browser.

4. **Bootstrap admin login**:

On first startup, a default admin account is created:
- **Username**: `admin`
- **Password**: `admin`

⚠️ **Change the password immediately** after first login.

---

## Quick Start (Container)

```bash
podman run -d \
  --name chatplatform \
  -p 8080:8080 \
  -v ./data:/data:Z \
  -e CHATPLATFORM_MODE=local \
  -e CHATPLATFORM_SQLITE_PATH=/data/chatplatform.db \
  quay.io/redhat/chatplatform-api:latest
```

Access at `http://localhost:8080`.

---

## What's Included in LOCAL Mode

✅ **Available:**
- Conversations and messages
- Personal workspace
- Prompt templates
- Unauthenticated share links
- Personal Access Tokens (PATs)
- Basic settings

❌ **Not available (requires STANDARD mode):**
- Workspace collaboration / team members
- Documents and RAG/embeddings
- MCP server governance
- Usage analytics and budgets
- Moderation features

---

## Configuration

All config via environment variables:

| Variable | Default | Description |
|----------|---------|-------------|
| `CHATPLATFORM_MODE` | `standard` | Must be `local` |
| `CHATPLATFORM_SQLITE_PATH` | `data/chatplatform.db` | SQLite database file |
| `CHATPLATFORM_LISTEN_ADDR` | `:8080` | HTTP listen address |
| `CHATPLATFORM_UPLOAD_DIR` | `data/uploads/` | Attachment storage |

Provider overrides not needed — LOCAL mode sets all providers automatically.

### LLM Provider Setup

After first login, navigate to **Admin** in the top nav to configure an AI provider:

1. Click **Add Provider**
2. Select provider type (OpenAI, Anthropic, Ollama, etc.)
3. Enter API key or endpoint URL
4. Enable desired models

Once configured, the model picker in Chat will show available models.

---

## Data Storage

### SQLite Database

- **Location**: `CHATPLATFORM_SQLITE_PATH` (default: `data/chatplatform.db`)
- **Mode**: WAL (write-ahead logging) for concurrent access
- **Busy timeout**: 5 seconds
- **Size**: Grows with usage - typical: 10-100MB for personal use

### Uploads

- **Location**: `CHATPLATFORM_UPLOAD_DIR` (default: `data/uploads/`)
- **Structure**: `{conversation_id}/{attachment_id}/{filename}`

---

## Single-User Model

LOCAL mode is **single-user only**:
- One account (the bootstrap admin)
- No user management or registration
- No workspace sharing or collaboration
- All created resources belong to the single user

For multi-user scenarios, use **STANDARD mode** instead.

### Authorization Differences

LOCAL mode uses a simplified authorization model:
- **Auth provider**: Local username/password (not Keycloak/OIDC)
- **Authorization**: Owner-all policy (single user owns all resources)
- **No SpiceDB**: Permission checks use a local checker that grants all permissions to the owner
- **No service accounts**: Client credentials and service account principals are not supported in LOCAL mode
- **No PAT scopes**: Personal Access Tokens work, but scope enforcement is not active

For fine-grained permissions, workspace collaboration, and service account support, use **STANDARD mode** with Keycloak and SpiceDB.

---

## Sessions

Sessions are **in-memory** in LOCAL mode - restarting the server requires re-login. This is intentional for single-process simplicity.

For persistent sessions across restarts, use **STANDARD mode** with postgres-backed sessions.

---

## Backup

### Database

```bash
# SQLite backup
cp data/chatplatform.db data/chatplatform-backup-$(date +%Y%m%d).db
```

### Uploads

```bash
# Archive uploads
tar -czf uploads-backup.tar.gz data/uploads/
```

---

## Upgrading to STANDARD Mode

When you need team collaboration or advanced features:

1. **Export data** (if migration tools available)
2. **Deploy STANDARD mode** with Postgres/Keycloak/SpiceDB (see `standard-deployment.md`)
3. **Import data** (if migration tools available)

Direct SQLite → Postgres migration is not currently automated.

---

## Troubleshooting

### Can't log in after first startup

The bootstrap admin is created automatically on first run if no users exist:
- **Username**: `admin`
- **Password**: `admin`

If you changed the password and forgot it, delete the SQLite database and restart (⚠️ loses all data).

### Database is locked errors

This indicates WAL mode failed to initialize. Check:
1. SQLite path is writable
2. Filesystem supports WAL mode (some network filesystems don't)
3. No other process has the database open

### Port already in use

Change the listen address:

```bash
export CHATPLATFORM_LISTEN_ADDR=:8081
```

### Want RAG features

RAG is not available in LOCAL mode. Use **STANDARD mode** instead, which includes the Python AI sidecar.

---

## Performance

LOCAL mode is optimized for single-user workloads:
- SQLite WAL mode handles concurrent HTTP handlers efficiently
- In-memory sessions avoid database round-trips
- No external service dependencies

Expected capacity: 1 user, 1000s of conversations, smooth performance on modest hardware (2 CPU, 4GB RAM).

---

## Security Notes

### Default credentials

The bootstrap admin account (`admin`/`admin`) is intentionally weak. **Change it immediately** in production use.

### No TLS by default

LOCAL mode serves plain HTTP. For encrypted connections:
- Run behind a TLS-terminating reverse proxy (Caddy, nginx)
- Or use STANDARD mode with proper TLS configuration

### Data at rest

SQLite database is **not encrypted** by default. Store on encrypted storage if needed.

---

## When to Use LOCAL vs STANDARD

| Scenario | Recommended Mode |
|----------|------------------|
| Personal AI assistant | LOCAL |
| Learning/experimentation | LOCAL |
| Embedded in another app | LOCAL |
| Small team (2-10 people) | STANDARD |
| Enterprise deployment | STANDARD or SCALED |
| Need collaboration | STANDARD or SCALED |
| Need audit trail | STANDARD or SCALED |
