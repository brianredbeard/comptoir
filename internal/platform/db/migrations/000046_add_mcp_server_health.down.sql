ALTER TABLE mcp_server_definitions
  DROP COLUMN IF EXISTS last_tested_at,
  DROP COLUMN IF EXISTS last_test_status,
  DROP COLUMN IF EXISTS last_test_error,
  DROP COLUMN IF EXISTS last_discovered_tool_count;
