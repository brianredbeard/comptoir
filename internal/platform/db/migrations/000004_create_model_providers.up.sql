CREATE TYPE provider_type AS ENUM ('vllm', 'ramalama', 'openai', 'anthropic', 'gemini', 'custom');

CREATE TABLE IF NOT EXISTS model_providers (
    id              UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    name            TEXT UNIQUE NOT NULL,
    type            provider_type NOT NULL,
    endpoint_url    TEXT,
    vault_path      TEXT,
    is_enabled      BOOLEAN NOT NULL DEFAULT true,
    config          JSONB,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
