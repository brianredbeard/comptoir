-- Make creator/owner columns nullable to support service account principals
-- Service accounts have no local user row, so these foreign keys cannot be enforced

ALTER TABLE workspaces ALTER COLUMN owner_id DROP NOT NULL;
ALTER TABLE agent_blueprints ALTER COLUMN created_by DROP NOT NULL;
ALTER TABLE agent_blueprint_versions ALTER COLUMN created_by DROP NOT NULL;
ALTER TABLE agent_installs ALTER COLUMN created_by DROP NOT NULL;
ALTER TABLE agent_schedules ALTER COLUMN created_by DROP NOT NULL;
