CREATE TABLE IF NOT EXISTS shared_links (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    message_id      UUID REFERENCES messages(id) ON DELETE CASCADE,
    created_by      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token           TEXT NOT NULL UNIQUE,
    visibility      TEXT NOT NULL DEFAULT 'public' CHECK (visibility IN ('public', 'authenticated')),
    expires_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_shared_links_token ON shared_links(token);
CREATE INDEX idx_shared_links_conversation_id ON shared_links(conversation_id);
CREATE INDEX idx_shared_links_created_by ON shared_links(created_by);
