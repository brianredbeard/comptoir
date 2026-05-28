-- Gateway keys: workspace-scoped API keys with HMAC-SHA256 lookup and Vault-backed secret storage
CREATE TABLE gateway_keys (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    description TEXT,
    hmac_hash BYTEA NOT NULL,              -- HMAC-SHA256 hash for O(1) lookup (deterministic, index-addressable)
    vault_path TEXT NOT NULL,               -- Vault KV2 path where plaintext key is stored
    owner_user_id UUID NOT NULL REFERENCES users(id),  -- user-owned only (SA-owned deferred to Phase 9)
    enabled BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ,              -- updated async on successful validation
    expires_at TIMESTAMPTZ                 -- null = no expiry
);

CREATE UNIQUE INDEX idx_gateway_keys_hmac ON gateway_keys (hmac_hash);  -- O(1) lookup in middleware
CREATE UNIQUE INDEX idx_gateway_keys_ws_name ON gateway_keys (workspace_id, name);  -- prevent duplicate names
CREATE INDEX idx_gateway_keys_workspace ON gateway_keys (workspace_id) WHERE enabled = true;

-- Guardrails: workspace-scoped content governance rules
CREATE TABLE guardrails (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    description TEXT,
    rule_type TEXT NOT NULL,              -- 'content_filter', 'topic_restriction', 'token_limit', 'injection_detection'
    config JSONB NOT NULL,                -- type-specific configuration
    action TEXT NOT NULL DEFAULT 'block', -- 'block', 'warn', 'log'
    priority INT NOT NULL DEFAULT 100,    -- lower = higher priority, evaluated in order
    enabled BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_guardrails_ws_name ON guardrails (workspace_id, name);  -- prevent duplicate names
CREATE INDEX idx_guardrails_workspace ON guardrails (workspace_id, priority) WHERE enabled = true;
