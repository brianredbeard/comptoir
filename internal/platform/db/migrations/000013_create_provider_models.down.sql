DROP TABLE IF EXISTS provider_models;

ALTER TABLE model_providers DROP COLUMN IF EXISTS auth_method;
ALTER TABLE model_providers DROP COLUMN IF EXISTS encrypted_credentials;
ALTER TABLE model_providers DROP COLUMN IF EXISTS default_max_context_tokens;
