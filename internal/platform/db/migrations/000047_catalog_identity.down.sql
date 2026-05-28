DROP INDEX IF EXISTS idx_token_usage_family;
DROP INDEX IF EXISTS idx_token_usage_offering;
ALTER TABLE token_usage DROP COLUMN IF EXISTS model_family_id;
ALTER TABLE token_usage DROP COLUMN IF EXISTS provider_offering_id;
ALTER TABLE provider_models DROP COLUMN IF EXISTS model_family_id;
DROP INDEX IF EXISTS uq_alias_global;
DROP INDEX IF EXISTS uq_alias_workspace_scoped;
DROP TABLE IF EXISTS model_aliases;
DROP TABLE IF EXISTS model_families;
