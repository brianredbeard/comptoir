-- Remove CHECK constraints
ALTER TABLE agent_blueprints DROP CONSTRAINT IF EXISTS valid_status;
ALTER TABLE agent_blueprints DROP CONSTRAINT IF EXISTS valid_visibility;
ALTER TABLE agent_installs DROP CONSTRAINT IF EXISTS valid_install_status;
ALTER TABLE agent_installs DROP CONSTRAINT IF EXISTS valid_update_channel;
