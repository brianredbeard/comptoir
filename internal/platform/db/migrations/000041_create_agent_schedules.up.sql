-- Create agent_schedules table
CREATE TABLE IF NOT EXISTS agent_schedules (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    install_id UUID NOT NULL REFERENCES agent_installs(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    cron_expr TEXT NOT NULL,
    timezone TEXT NOT NULL DEFAULT 'UTC',
    enabled BOOLEAN NOT NULL DEFAULT true,
    next_run_at TIMESTAMPTZ,
    last_run_at TIMESTAMPTZ,
    last_run_id UUID REFERENCES agent_runs(id) ON DELETE SET NULL,
    input_params JSONB,
    created_by UUID NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Indexes for common queries and scheduler polling
CREATE INDEX IF NOT EXISTS idx_agent_schedules_workspace ON agent_schedules (workspace_id);
CREATE INDEX IF NOT EXISTS idx_agent_schedules_install ON agent_schedules (install_id);
CREATE INDEX IF NOT EXISTS idx_agent_schedules_due ON agent_schedules (enabled, next_run_at) WHERE enabled = true;
