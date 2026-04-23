-- Add scope enum and column to mcp_server_definitions
CREATE TYPE mcp_server_scope AS ENUM ('global', 'workspace_only');
ALTER TABLE mcp_server_definitions ADD COLUMN scope mcp_server_scope NOT NULL DEFAULT 'global';

-- Create workspace-server association table
CREATE TABLE IF NOT EXISTS mcp_workspace_servers (
    workspace_id  UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    server_id     UUID NOT NULL REFERENCES mcp_server_definitions(id) ON DELETE CASCADE,
    added_by      UUID REFERENCES users(id),
    added_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (workspace_id, server_id)
);

CREATE INDEX idx_mcp_workspace_servers_workspace ON mcp_workspace_servers(workspace_id);
CREATE INDEX idx_mcp_workspace_servers_server ON mcp_workspace_servers(server_id);
