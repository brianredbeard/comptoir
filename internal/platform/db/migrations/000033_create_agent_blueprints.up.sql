-- Create agent_blueprints table
CREATE TABLE IF NOT EXISTS agent_blueprints (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    slug TEXT NOT NULL,
    name TEXT NOT NULL,
    description TEXT,
    status TEXT NOT NULL DEFAULT 'draft',
    visibility TEXT NOT NULL DEFAULT 'private',
    current_version_id UUID,
    created_by UUID NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT unique_workspace_slug UNIQUE (workspace_id, slug)
);

CREATE INDEX IF NOT EXISTS idx_agent_blueprints_workspace ON agent_blueprints (workspace_id);

-- Create agent_blueprint_versions table
CREATE TABLE IF NOT EXISTS agent_blueprint_versions (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    blueprint_id UUID NOT NULL REFERENCES agent_blueprints(id) ON DELETE CASCADE,
    version TEXT NOT NULL,
    manifest JSONB NOT NULL,
    published_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT unique_blueprint_version UNIQUE (blueprint_id, version)
);

CREATE INDEX IF NOT EXISTS idx_agent_blueprint_versions_blueprint ON agent_blueprint_versions (blueprint_id);

-- Add foreign key constraint for current_version_id (after versions table exists)
ALTER TABLE agent_blueprints
    ADD CONSTRAINT fk_current_version
    FOREIGN KEY (current_version_id)
    REFERENCES agent_blueprint_versions(id)
    ON DELETE SET NULL;
