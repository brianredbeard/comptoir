CREATE TYPE mcp_transport AS ENUM ('stdio', 'sse', 'streamable_http');
CREATE TYPE mcp_server_status AS ENUM ('active', 'disabled');

CREATE TABLE IF NOT EXISTS mcp_server_definitions (
    id              UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    name            TEXT UNIQUE NOT NULL,
    description     TEXT,
    image           TEXT,
    transport       mcp_transport NOT NULL DEFAULT 'streamable_http',
    endpoint_url    TEXT,
    config          JSONB,
    vault_path      TEXT,
    status          mcp_server_status NOT NULL DEFAULT 'active',
    created_by      UUID REFERENCES users(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
