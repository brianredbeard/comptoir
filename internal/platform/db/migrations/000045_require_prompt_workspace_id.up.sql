-- Backfill NULL workspace_id values to creator's personal workspace
UPDATE prompt_templates
SET workspace_id = (
    SELECT w.id
    FROM workspaces w
    WHERE w.owner_id = prompt_templates.created_by
    LIMIT 1
)
WHERE workspace_id IS NULL AND created_by IS NOT NULL;

-- Delete orphan prompts (no creator, no workspace)
DELETE FROM prompt_templates WHERE workspace_id IS NULL;

-- Add NOT NULL constraint
ALTER TABLE prompt_templates ALTER COLUMN workspace_id SET NOT NULL;
