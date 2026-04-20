-- Remove indexes
DROP INDEX IF EXISTS idx_prompt_templates_command_enabled;
DROP INDEX IF EXISTS idx_prompt_templates_command_version;

-- Remove columns
ALTER TABLE prompt_templates DROP COLUMN IF EXISTS is_enabled;
ALTER TABLE prompt_templates DROP COLUMN IF EXISTS variables;
ALTER TABLE prompt_templates DROP COLUMN IF EXISTS command;
