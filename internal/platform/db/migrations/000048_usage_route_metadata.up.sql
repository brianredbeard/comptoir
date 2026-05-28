-- Phase 8B: Add route metadata column to token_usage table for routing observability
-- JSONB is nullable and backward-compatible (old code ignores it, new code writes it conditionally)

ALTER TABLE token_usage ADD COLUMN IF NOT EXISTS route_metadata JSONB;

COMMENT ON COLUMN token_usage.route_metadata IS 'Phase 8B routing metadata: {deployment_id, fallback_used, retry_count, degraded}. Nullable.';
