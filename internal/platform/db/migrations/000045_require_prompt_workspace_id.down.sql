-- Remove NOT NULL constraint (data is not reversible but column constraint is)
ALTER TABLE prompt_templates ALTER COLUMN workspace_id DROP NOT NULL;
