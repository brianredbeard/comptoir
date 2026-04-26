-- Add health/discovery metadata to MCP server definitions
ALTER TABLE mcp_server_definitions
  ADD COLUMN IF NOT EXISTS last_tested_at            TIMESTAMPTZ,
  ADD COLUMN IF NOT EXISTS last_test_status           TEXT,  -- 'ok', 'offline', 'error'
  ADD COLUMN IF NOT EXISTS last_test_error            TEXT,
  ADD COLUMN IF NOT EXISTS last_discovered_tool_count INT;
