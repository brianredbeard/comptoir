-- First-class service-account registry, mirroring how users are upserted from
-- OIDC on login. `id` is the Keycloak subject UUID — the same value
-- MapPrincipalToSubject already uses for service-account ReBAC/budget tuples —
-- so nothing downstream shifts. Rows are upserted when a service account
-- authenticates (see internal/auth). This makes SAs manageable, gives audit
-- logs human-readable names, and lets other resources (e.g. gateway keys) own
-- to a service account via foreign key.
CREATE TABLE IF NOT EXISTS service_accounts (
    id           UUID PRIMARY KEY,
    client_id    TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
