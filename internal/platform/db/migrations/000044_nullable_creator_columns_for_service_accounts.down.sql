-- Restore NOT NULL constraints on creator/owner columns
-- WARNING: Will fail if any rows have NULL values

ALTER TABLE agent_schedules ALTER COLUMN created_by SET NOT NULL;
ALTER TABLE agent_installs ALTER COLUMN created_by SET NOT NULL;
ALTER TABLE agent_blueprint_versions ALTER COLUMN created_by SET NOT NULL;
ALTER TABLE agent_blueprints ALTER COLUMN created_by SET NOT NULL;
ALTER TABLE workspaces ALTER COLUMN owner_id SET NOT NULL;
