-- Add per-key scopes to gateway keys for least-privilege access.
-- gk_ keys reach the AI-gateway (/openai/v1) surface, guarded by
-- chat:read / chat:write. A key is limited to the scopes it was granted.
ALTER TABLE gateway_keys ADD COLUMN IF NOT EXISTS scopes TEXT[] NOT NULL DEFAULT '{}';

-- Backfill any existing keys with full gateway access so a change in enforcement
-- does not silently break already-issued credentials. New keys are scoped at
-- creation time.
UPDATE gateway_keys SET scopes = ARRAY['chat:read', 'chat:write'] WHERE scopes = '{}';
