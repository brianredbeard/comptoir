-- Create agent_runs table
CREATE TABLE IF NOT EXISTS agent_runs (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    install_id UUID REFERENCES agent_installs(id) ON DELETE SET NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    trigger_type TEXT NOT NULL DEFAULT 'manual',
    trigger_ref UUID,
    initiated_by UUID REFERENCES users(id),
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    error_message TEXT,
    artifacts JSONB,
    event_history JSONB NOT NULL DEFAULT '[]'::jsonb,
    billing_workspace_id UUID NOT NULL REFERENCES workspaces(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Add CHECK constraints for enums
ALTER TABLE agent_runs ADD CONSTRAINT valid_run_status
    CHECK (status IN ('pending', 'running', 'completed', 'failed', 'cancelled'));

ALTER TABLE agent_runs ADD CONSTRAINT valid_trigger_type
    CHECK (trigger_type IN ('manual', 'schedule', 'interface_call'));

-- Indexes for common queries
CREATE INDEX IF NOT EXISTS idx_agent_runs_workspace ON agent_runs (workspace_id);
CREATE INDEX IF NOT EXISTS idx_agent_runs_install ON agent_runs (install_id);
CREATE INDEX IF NOT EXISTS idx_agent_runs_status ON agent_runs (status);
CREATE INDEX IF NOT EXISTS idx_agent_runs_billing ON agent_runs (billing_workspace_id);
