# Secret Rotation Runbook (post-audit)

The dev secrets in `.env.dev` were committed to git and pushed to GitHub, so
they must be treated as **compromised**. `.env.dev` is now untracked and its
local values were regenerated, but that does **not** rotate anything in running
systems. Rotate each secret below in your live infrastructure. These commands
are illustrative — adapt hostnames/paths to your deployment.

Affected secrets (env keys):
- `CHATPLATFORM_ENCRYPTION_KEY` — AES-256-GCM key for provider credentials at rest
- `CHATPLATFORM_DB_PASSWORD` — PostgreSQL app user password
- `CHATPLATFORM_KEYCLOAK_CLIENT_SECRET` — OIDC confidential-client secret
- `CHATPLATFORM_SPICEDB_TOKEN` — SpiceDB preshared key (authorization backend)

Generate strong replacements:
```
openssl rand -hex 32   # encryption key (32 bytes)
openssl rand -hex 24   # client secret / spicedb token
openssl rand -hex 16   # db password
```

## 1. `CHATPLATFORM_ENCRYPTION_KEY` — ⚠️ requires re-encryption

This key encrypts provider API keys stored in `model_providers` (the DB-fallback
path when Vault is absent). **Simply changing the key makes existing stored
provider credentials undecryptable.** Options:

- **Preferred:** if provider secrets live in Vault, the DB-fallback ciphertext is
  not authoritative — set the new key, then re-save each provider's credentials
  through the admin provider wizard so they are re-encrypted/re-stored.
- **DB-fallback in use:** decrypt-then-reencrypt each `model_providers` row with a
  one-off migration/script (old key → plaintext → new key) during a maintenance
  window, or re-enter each provider's API key via the wizard after rotating.

Then set `CHATPLATFORM_ENCRYPTION_KEY=<new>` in the API service config (Vault /
k8s Secret / Quadlet env) and restart. Verify a RAG/provider call still works.

## 2. `CHATPLATFORM_DB_PASSWORD`

```
-- as a superuser
ALTER ROLE chatplatform WITH PASSWORD '<new-password>';
```
Update the secret store (k8s `secretKeyRef`, Quadlet env, Vault), then roll the
API pods/containers. Confirm DB connectivity in logs.

## 3. `CHATPLATFORM_KEYCLOAK_CLIENT_SECRET`

In Keycloak admin: realm → Clients → `chatplatform-app` → Credentials →
**Regenerate Secret**. Copy the new value into the API secret store and restart.
Verify OIDC login end-to-end. (Also review N2: set `CHATPLATFORM_ACCEPTED_AUDIENCES`
if any additional clients must be accepted.)

## 4. `CHATPLATFORM_SPICEDB_TOKEN`

Rotate the preshared key on the SpiceDB deployment (`--grpc-preshared-key`, or
the `SPICEDB_GRPC_PRESHARED_KEY` env / config) and the API's
`CHATPLATFORM_SPICEDB_TOKEN` together, then restart both. In production also set
`CHATPLATFORM_SPICEDB_INSECURE=false` and use TLS. Verify an authorization check
(e.g. open a conversation) succeeds after rollout.

## 5. Verify and monitor

- Confirm login, a chat completion, a document upload/RAG retrieval, and an
  admin action all succeed after rotation.
- The old secrets remain in git history / GitHub caches. If you later decide to
  scrub history, coordinate a `git filter-repo` + force-push (rewrites all commit
  SHAs; breaks existing clones/forks) — but rotation above is the effective fix.
