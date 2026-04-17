-- Add new columns to model_providers
ALTER TABLE model_providers ADD COLUMN IF NOT EXISTS default_max_context_tokens INT DEFAULT 32768;
ALTER TABLE model_providers ADD COLUMN IF NOT EXISTS encrypted_credentials BYTEA;
ALTER TABLE model_providers ADD COLUMN IF NOT EXISTS auth_method TEXT;

-- Create provider_models table for model allowlist
CREATE TABLE IF NOT EXISTS provider_models (
    id                      UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    provider_id             UUID NOT NULL REFERENCES model_providers(id) ON DELETE CASCADE,
    model_id                TEXT NOT NULL,
    display_name            TEXT,
    is_enabled              BOOLEAN NOT NULL DEFAULT false,
    max_context_tokens      INT,
    cost_per_input_token    DECIMAL(12,8),
    cost_per_output_token   DECIMAL(12,8),
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(provider_id, model_id)
);

CREATE INDEX idx_provider_models_enabled ON provider_models (provider_id, is_enabled);
