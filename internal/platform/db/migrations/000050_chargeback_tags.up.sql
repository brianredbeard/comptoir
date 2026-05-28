-- Add chargeback_tags column for supplemental cost attribution metadata
-- Phase 8: Chargeback tags are caller-provided via X-Chargeback-Tags header
-- They supplement (never override) the server-derived cost_center column

ALTER TABLE token_usage ADD COLUMN chargeback_tags TEXT[];

-- Index for tag-based queries (e.g., "show all requests tagged with team:ml-platform")
CREATE INDEX idx_token_usage_chargeback_tags
    ON token_usage USING GIN (chargeback_tags)
    WHERE chargeback_tags IS NOT NULL;
