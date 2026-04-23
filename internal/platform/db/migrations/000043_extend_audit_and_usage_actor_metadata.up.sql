-- Add principal metadata columns to token_usage
ALTER TABLE token_usage ADD COLUMN IF NOT EXISTS actor_principal_type TEXT;
ALTER TABLE token_usage ADD COLUMN IF NOT EXISTS actor_principal_id TEXT;
ALTER TABLE token_usage ADD COLUMN IF NOT EXISTS auth_method TEXT;

-- Create index for querying by principal
CREATE INDEX IF NOT EXISTS idx_token_usage_principal ON token_usage (actor_principal_type, actor_principal_id);
