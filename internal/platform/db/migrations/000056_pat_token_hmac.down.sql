DROP INDEX IF EXISTS idx_pat_token_hmac;

ALTER TABLE personal_access_tokens DROP COLUMN token_hmac;
