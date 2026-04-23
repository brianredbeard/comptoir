-- Add CHECK constraints for agent_blueprints enums
DO $$ BEGIN
    ALTER TABLE agent_blueprints ADD CONSTRAINT valid_status CHECK (status IN ('draft', 'published', 'archived'));
EXCEPTION
    WHEN duplicate_object THEN NULL;
END $$;

DO $$ BEGIN
    ALTER TABLE agent_blueprints ADD CONSTRAINT valid_visibility CHECK (visibility IN ('private', 'org', 'public_internal'));
EXCEPTION
    WHEN duplicate_object THEN NULL;
END $$;

-- Add CHECK constraints for agent_installs enums
DO $$ BEGIN
    ALTER TABLE agent_installs ADD CONSTRAINT valid_install_status CHECK (status IN ('active', 'paused'));
EXCEPTION
    WHEN duplicate_object THEN NULL;
END $$;

DO $$ BEGIN
    ALTER TABLE agent_installs ADD CONSTRAINT valid_update_channel CHECK (update_channel IN ('pinned', 'auto_minor', 'auto_patch'));
EXCEPTION
    WHEN duplicate_object THEN NULL;
END $$;
