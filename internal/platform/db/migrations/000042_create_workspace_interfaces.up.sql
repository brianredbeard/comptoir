-- Create workspace_interfaces table
CREATE TABLE IF NOT EXISTS workspace_interfaces (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    blueprint_version_id UUID NOT NULL REFERENCES agent_blueprint_versions(id) ON DELETE CASCADE,
    slug TEXT NOT NULL,
    name TEXT NOT NULL,
    description TEXT,
    status TEXT NOT NULL DEFAULT 'draft',
    invocation_mode TEXT NOT NULL DEFAULT 'sync',
    auth_policy JSONB,
    exposure_policy TEXT NOT NULL DEFAULT 'workspace',
    input_schema JSONB,
    output_schema JSONB,
    a2a_overrides JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT unique_workspace_interface_slug UNIQUE (workspace_id, slug),
    CONSTRAINT unique_blueprint_version_interface UNIQUE (blueprint_version_id),
    CONSTRAINT valid_interface_status CHECK (status IN ('draft', 'active', 'deprecated')),
    CONSTRAINT valid_invocation_mode CHECK (invocation_mode IN ('sync', 'async', 'stream')),
    CONSTRAINT valid_exposure_policy CHECK (exposure_policy IN ('workspace', 'org', 'public'))
);

CREATE INDEX IF NOT EXISTS idx_workspace_interfaces_workspace ON workspace_interfaces (workspace_id);
CREATE INDEX IF NOT EXISTS idx_workspace_interfaces_exposure ON workspace_interfaces (exposure_policy);
CREATE INDEX IF NOT EXISTS idx_workspace_interfaces_version ON workspace_interfaces (blueprint_version_id);
