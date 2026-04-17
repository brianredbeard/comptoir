CREATE TABLE IF NOT EXISTS prompt_templates (
    id              UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    workspace_id    UUID,
    name            TEXT NOT NULL,
    content         TEXT NOT NULL,
    version         INT NOT NULL DEFAULT 1,
    tags            TEXT[],
    created_by      UUID REFERENCES users(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_prompt_templates_workspace ON prompt_templates (workspace_id);
CREATE INDEX idx_prompt_templates_name ON prompt_templates (name, version DESC);
