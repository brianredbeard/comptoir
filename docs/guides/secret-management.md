# Secret Management (encryption key & gateway HMAC)

The platform needs two long-lived secrets:

| Secret | Purpose | Vault field | Env fallback |
| --- | --- | --- | --- |
| Encryption key | AES-256-GCM encryption of provider credentials at rest | `encryption_key` | `CHATPLATFORM_ENCRYPTION_KEY` |
| Gateway HMAC secret | HMAC lookup/validation of `gk_` gateway keys | `gateway_hmac_secret` | `GATEWAY_KEY_HMAC_SECRET` |

Both must be a 32-byte value; the encryption key is stored/consumed as 64 hex
characters.

## Sourcing and precedence (TM-008)

At startup the server resolves each secret **Vault-first, env-fallback**:

1. If a Vault client is configured (`CHATPLATFORM_VAULT_ADDR` + token) and the
   value exists at the secrets path, it is used (`source=vault` in the log).
2. Otherwise the environment variable is used (`source=env`).

The secrets path defaults to `secret/data/chatplatform/keys` and is overridable
with `CHATPLATFORM_VAULT_SECRETS_PATH`.

In **non-dev modes** (`standard`/`scaled`) startup fails closed if the resolved
encryption key is missing or is not a valid 32-byte hex value. **Dev mode**
skips this check and falls back to the env var.

## Provisioning per-install secrets into Vault

Do **not** copy key material between installs or leave it in committed `.env`
files. Generate fresh secrets directly into Vault:

```sh
CHATPLATFORM_VAULT_ADDR=https://vault.internal:8200 \
CHATPLATFORM_VAULT_TOKEN=<provisioning-token> \
  go run ./cmd/secrets-init          # add -force to rotate existing values
```

This writes `encryption_key` and `gateway_hmac_secret` to the secrets path
without printing the values. The running server then reads them back via Vault;
no env var needs to hold the key material.

> **Rotation note:** rotating `encryption_key` makes previously-encrypted
> provider credentials undecryptable. Rotate the key only alongside re-encrypting
> (re-entering) stored provider credentials.
