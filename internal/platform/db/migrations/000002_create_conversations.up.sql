CREATE TABLE IF NOT EXISTS conversations (
    id              UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    workspace_id    UUID,               -- nullable, FK added in Phase 3
    owner_id        UUID NOT NULL REFERENCES users(id),
    title           TEXT,
    model_id        TEXT,
    system_prompt   TEXT,
    metadata        JSONB,              -- temperature, top_p, etc.
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_conversations_owner_id ON conversations (owner_id);
CREATE INDEX idx_conversations_updated_at ON conversations (updated_at DESC);
