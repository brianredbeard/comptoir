-- Rollback Phase 8B route metadata column

ALTER TABLE token_usage DROP COLUMN IF EXISTS route_metadata;
