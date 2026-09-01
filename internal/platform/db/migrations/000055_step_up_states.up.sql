CREATE TABLE IF NOT EXISTS step_up_states (
    state        TEXT PRIMARY KEY,
    session_id   TEXT NOT NULL,
    expected_sub TEXT NOT NULL,
    return_to    TEXT NOT NULL DEFAULT '/',
    expires_at   TIMESTAMPTZ NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_step_up_states_expires_at ON step_up_states (expires_at);
