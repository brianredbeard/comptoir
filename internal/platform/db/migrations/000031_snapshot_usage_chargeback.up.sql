ALTER TABLE token_usage
    ADD COLUMN IF NOT EXISTS workspace_id_snapshot UUID,
    ADD COLUMN IF NOT EXISTS workspace_name TEXT;

-- Correlate workspaces via subqueries rather than a JOIN: Postgres forbids
-- referencing the UPDATE target (tu) inside a FROM join condition, so the
-- previous `FROM users u LEFT JOIN workspaces ws ON ws.id = tu.workspace_id`
-- failed to apply on a fresh database.
UPDATE token_usage tu
SET
    workspace_id_snapshot = tu.workspace_id,
    workspace_name = COALESCE(
        (SELECT ws.name FROM workspaces ws WHERE ws.id = tu.workspace_id),
        'Personal'
    ),
    cost_center = COALESCE(
        NULLIF(BTRIM(tu.cost_center), ''),
        NULLIF(BTRIM((SELECT ws.cost_center FROM workspaces ws WHERE ws.id = tu.workspace_id)), ''),
        NULLIF(BTRIM(u.default_cost_center), '')
    )
FROM users u
WHERE tu.user_id = u.id;

UPDATE token_usage
SET workspace_name = 'Personal'
WHERE workspace_name IS NULL;

ALTER TABLE token_usage
    ALTER COLUMN workspace_name SET NOT NULL;

CREATE INDEX IF NOT EXISTS idx_token_usage_workspace_snapshot
    ON token_usage (workspace_id_snapshot);
