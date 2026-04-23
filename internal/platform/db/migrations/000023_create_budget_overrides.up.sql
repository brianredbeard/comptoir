CREATE TABLE budget_overrides (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id         UUID NOT NULL REFERENCES users(id),
  override_usd    DECIMAL(10,2) NOT NULL,
  expires_at      TIMESTAMPTZ NOT NULL,
  granted_by      UUID REFERENCES users(id),
  reason          TEXT,
  created_at      TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX idx_budget_overrides_user_active ON budget_overrides (user_id, expires_at);
