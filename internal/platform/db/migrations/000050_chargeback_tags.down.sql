-- Remove chargeback_tags column and index
DROP INDEX IF EXISTS idx_token_usage_chargeback_tags;
ALTER TABLE token_usage DROP COLUMN IF EXISTS chargeback_tags;
