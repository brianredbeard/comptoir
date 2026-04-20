-- Add cost center to workspaces
ALTER TABLE workspaces ADD COLUMN IF NOT EXISTS cost_center TEXT;

-- Add budget fields to users
ALTER TABLE users ADD COLUMN IF NOT EXISTS default_cost_center TEXT;
ALTER TABLE users ADD COLUMN IF NOT EXISTS monthly_budget_usd DECIMAL(10,2);
ALTER TABLE users ADD COLUMN IF NOT EXISTS budget_reset_day INT DEFAULT 1;

-- Create token_usage table for cost accounting
CREATE TABLE IF NOT EXISTS token_usage (
    id                UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    workspace_id      UUID REFERENCES workspaces(id) ON DELETE SET NULL,
    provider_id       UUID REFERENCES model_providers(id) ON DELETE SET NULL,
    model_id          TEXT NOT NULL,
    conversation_id   UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    message_id        UUID NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    input_tokens      INT NOT NULL,
    output_tokens     INT NOT NULL,
    cost_usd          DECIMAL(12,8),
    cost_center       TEXT,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Indexes for analytics queries
CREATE INDEX idx_token_usage_user_created ON token_usage (user_id, created_at);
CREATE INDEX idx_token_usage_workspace ON token_usage (workspace_id);
CREATE INDEX idx_token_usage_cost_center ON token_usage (cost_center);
CREATE INDEX idx_token_usage_model ON token_usage (model_id);
