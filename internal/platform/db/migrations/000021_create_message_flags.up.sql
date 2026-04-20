CREATE TABLE IF NOT EXISTS message_flags (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    message_id    UUID NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    reporter_id   UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    reason        TEXT,
    status        TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'dismissed', 'acknowledged', 'escalated')),
    resolved_by   UUID REFERENCES users(id),
    resolved_note TEXT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at   TIMESTAMPTZ
);

CREATE INDEX idx_message_flags_message_id ON message_flags(message_id);
CREATE INDEX idx_message_flags_reporter_id ON message_flags(reporter_id);
CREATE INDEX idx_message_flags_status ON message_flags(status);
