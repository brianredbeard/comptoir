ALTER TABLE personal_access_tokens ADD COLUMN token_hmac BYTEA;

CREATE INDEX IF NOT EXISTS idx_pat_token_hmac ON personal_access_tokens (token_hmac);
