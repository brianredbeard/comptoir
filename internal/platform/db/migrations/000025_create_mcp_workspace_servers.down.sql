DROP TABLE IF EXISTS mcp_workspace_servers;
ALTER TABLE mcp_server_definitions DROP COLUMN IF EXISTS scope;
DROP TYPE IF EXISTS mcp_server_scope;
