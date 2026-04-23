-- Remove principal metadata index
DROP INDEX IF EXISTS idx_token_usage_principal;

-- Remove principal metadata columns from token_usage
ALTER TABLE token_usage DROP COLUMN IF EXISTS auth_method;
ALTER TABLE token_usage DROP COLUMN IF EXISTS actor_principal_id;
ALTER TABLE token_usage DROP COLUMN IF EXISTS actor_principal_type;
