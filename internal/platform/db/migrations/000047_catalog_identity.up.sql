-- Model families: canonical grouping identity (e.g., "GPT-4o" across providers)
CREATE TABLE model_families (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name        TEXT NOT NULL UNIQUE,       -- e.g., "gpt-4o", "claude-sonnet-4"
    vendor      TEXT NOT NULL,              -- e.g., "openai", "anthropic"
    display_name TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_model_families_vendor ON model_families (vendor);

-- Model aliases: user-facing names that resolve to offerings or families
CREATE TABLE model_aliases (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name            TEXT NOT NULL,                  -- e.g., "gpt-4o", "fast-model"
    offering_id     UUID REFERENCES provider_models(id) ON DELETE CASCADE,
    family_id       UUID REFERENCES model_families(id) ON DELETE CASCADE,
    workspace_id    UUID,                           -- NULL = global alias
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_alias_target CHECK (
        (offering_id IS NOT NULL AND family_id IS NULL) OR
        (offering_id IS NULL AND family_id IS NOT NULL)
    )
);

-- Unique constraint for workspace-scoped aliases
CREATE UNIQUE INDEX uq_alias_workspace_scoped ON model_aliases (name, workspace_id)
    WHERE workspace_id IS NOT NULL;

-- Unique constraint for global aliases (workspace_id IS NULL)
-- PostgreSQL allows multiple NULLs in a regular unique constraint, so we use a partial index
CREATE UNIQUE INDEX uq_alias_global ON model_aliases (name)
    WHERE workspace_id IS NULL;

CREATE INDEX idx_model_aliases_name ON model_aliases (name);
CREATE INDEX idx_model_aliases_workspace ON model_aliases (workspace_id) WHERE workspace_id IS NOT NULL;

-- Add family_id FK to provider_models (offering-level metadata)
ALTER TABLE provider_models
    ADD COLUMN model_family_id UUID REFERENCES model_families(id) ON DELETE SET NULL;

CREATE INDEX idx_provider_models_family ON provider_models (model_family_id) WHERE model_family_id IS NOT NULL;

-- Add offering/family ID columns to token_usage for dual-write
-- NOTE: provider_offering_id = provider_models.id (the specific model offering)
-- This is DISTINCT from existing provider_id = model_providers.id (the provider org)
ALTER TABLE token_usage
    ADD COLUMN provider_offering_id UUID REFERENCES provider_models(id) ON DELETE SET NULL,
    ADD COLUMN model_family_id      UUID REFERENCES model_families(id) ON DELETE SET NULL;

-- Indexes for ID-based analytics queries (partial — only non-null values)
CREATE INDEX idx_token_usage_offering ON token_usage (provider_offering_id) WHERE provider_offering_id IS NOT NULL;
CREATE INDEX idx_token_usage_family ON token_usage (model_family_id) WHERE model_family_id IS NOT NULL;
