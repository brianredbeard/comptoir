CREATE TABLE IF NOT EXISTS message_votes (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    message_id UUID NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    vote       TEXT NOT NULL CHECK (vote IN ('up', 'down')),
    category   TEXT,
    feedback   TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(message_id, user_id)
);

CREATE INDEX idx_message_votes_message_id ON message_votes(message_id);
CREATE INDEX idx_message_votes_user_id ON message_votes(user_id);
