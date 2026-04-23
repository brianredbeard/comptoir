ALTER TABLE token_usage
    ADD COLUMN IF NOT EXISTS workspace_id_snapshot UUID,
    ADD COLUMN IF NOT EXISTS workspace_name TEXT;

UPDATE token_usage tu
SET
    workspace_id_snapshot = tu.workspace_id,
    workspace_name = COALESCE(ws.name, 'Personal'),
    cost_center = COALESCE(
        NULLIF(BTRIM(tu.cost_center), ''),
        NULLIF(BTRIM(ws.cost_center), ''),
        NULLIF(BTRIM(u.default_cost_center), '')
    )
FROM users u
LEFT JOIN workspaces ws ON ws.id = tu.workspace_id
WHERE tu.user_id = u.id;

UPDATE token_usage
SET workspace_name = 'Personal'
WHERE workspace_name IS NULL;

ALTER TABLE token_usage
    ALTER COLUMN workspace_name SET NOT NULL;

CREATE INDEX IF NOT EXISTS idx_token_usage_workspace_snapshot
    ON token_usage (workspace_id_snapshot);
