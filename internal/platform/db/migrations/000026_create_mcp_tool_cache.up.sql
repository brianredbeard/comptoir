CREATE TABLE IF NOT EXISTS mcp_tool_cache (
    id            UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    server_id     UUID NOT NULL REFERENCES mcp_server_definitions(id) ON DELETE CASCADE,
    tool_name     TEXT NOT NULL,
    description   TEXT,
    input_schema  JSONB NOT NULL,
    is_enabled    BOOLEAN DEFAULT true,
    cached_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(server_id, tool_name)
);

CREATE INDEX idx_mcp_tool_cache_server ON mcp_tool_cache(server_id) WHERE is_enabled = true;
