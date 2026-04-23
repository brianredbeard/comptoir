DROP INDEX IF EXISTS idx_token_usage_workspace_snapshot;

ALTER TABLE token_usage
    DROP COLUMN IF EXISTS workspace_name,
    DROP COLUMN IF EXISTS workspace_id_snapshot;
