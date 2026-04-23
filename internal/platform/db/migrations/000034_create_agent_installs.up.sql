-- Create agent_installs table
CREATE TABLE IF NOT EXISTS agent_installs (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    blueprint_id UUID REFERENCES agent_blueprints(id) ON DELETE SET NULL,
    blueprint_version_id UUID REFERENCES agent_blueprint_versions(id) ON DELETE SET NULL,
    display_name TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active',
    update_channel TEXT NOT NULL DEFAULT 'pinned',
    overrides JSONB,
    created_by UUID NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_agent_installs_workspace ON agent_installs (workspace_id);
CREATE INDEX IF NOT EXISTS idx_agent_installs_blueprint ON agent_installs (blueprint_id);
