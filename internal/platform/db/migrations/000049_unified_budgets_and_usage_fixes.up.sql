-- Part A: Relax token_usage constraints for SA and gateway usage

-- Make user_id nullable (FK stays intact — PostgreSQL FKs skip NULL values)
-- This allows SA rows (user_id=NULL) to bypass FK while user rows remain integrity-protected
ALTER TABLE token_usage ALTER COLUMN user_id DROP NOT NULL;

-- Drop conversation/message FKs (gateway requests have no conversation/message rows)
ALTER TABLE token_usage DROP CONSTRAINT IF EXISTS token_usage_conversation_id_fkey;
ALTER TABLE token_usage DROP CONSTRAINT IF EXISTS token_usage_message_id_fkey;
ALTER TABLE token_usage ALTER COLUMN conversation_id DROP NOT NULL;
ALTER TABLE token_usage ALTER COLUMN message_id DROP NOT NULL;

-- Add top-level deployment_id column for efficient spend aggregation
-- (was previously only in route_metadata JSONB from migration 000048)
ALTER TABLE token_usage ADD COLUMN IF NOT EXISTS deployment_id UUID;
CREATE INDEX IF NOT EXISTS idx_token_usage_deployment ON token_usage (deployment_id);

-- Backfill deployment_id from route_metadata JSONB for existing records
-- This ensures deployment budget queries include pre-migration usage in the current period
UPDATE token_usage
SET deployment_id = (route_metadata->>'deployment_id')::UUID
WHERE deployment_id IS NULL
  AND route_metadata IS NOT NULL
  AND route_metadata->>'deployment_id' IS NOT NULL;

-- Add integration_key_id for per-key spend aggregation
ALTER TABLE token_usage ADD COLUMN IF NOT EXISTS integration_key_id UUID;
CREATE INDEX IF NOT EXISTS idx_token_usage_integration_key
    ON token_usage (integration_key_id)
    WHERE integration_key_id IS NOT NULL;

-- Index for SA spend queries (uses actor_principal columns from migration 000043)
CREATE INDEX IF NOT EXISTS idx_token_usage_sa_spend
    ON token_usage (actor_principal_type, actor_principal_id, created_at)
    WHERE actor_principal_type = 'service_account';


-- Part B: Unified budgets table

CREATE TABLE budgets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    scope_type TEXT NOT NULL,  -- 'user', 'workspace', 'service_account', 'integration_key', 'provider', 'deployment'
    scope_id UUID NOT NULL,    -- user_id, workspace_id, SA client_id, key_id, provider_id, deployment_id
    period_type TEXT NOT NULL DEFAULT 'monthly',  -- 'daily', 'weekly', 'monthly'
    limit_usd NUMERIC(12,4) NOT NULL,
    reset_day INT NOT NULL DEFAULT 1,  -- day of month (1-28) for monthly; day of week (1=Mon..7=Sun) for weekly; ignored for daily
    over_budget_behavior TEXT NOT NULL DEFAULT 'fail',  -- 'fail' or 'fallback' (only meaningful for provider/deployment scopes)
    enabled BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- One budget per scope entity
CREATE UNIQUE INDEX budgets_scope_unique ON budgets (scope_type, scope_id);

-- Efficient lookup for enabled budgets by type
CREATE INDEX budgets_scope_type_enabled ON budgets (scope_type, enabled)
    WHERE enabled = true;
