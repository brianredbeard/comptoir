-- Add command slug, typed variables, and enable/disable toggle
ALTER TABLE prompt_templates ADD COLUMN command TEXT;
ALTER TABLE prompt_templates ADD COLUMN variables JSONB DEFAULT '[]';
ALTER TABLE prompt_templates ADD COLUMN is_enabled BOOLEAN DEFAULT true;

-- Indexes for slash command lookup
CREATE UNIQUE INDEX idx_prompt_templates_command_version ON prompt_templates (command, version) WHERE command IS NOT NULL;
CREATE INDEX idx_prompt_templates_command_enabled ON prompt_templates (command, is_enabled) WHERE command IS NOT NULL;
