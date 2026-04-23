-- Add new document_status enum values
-- NOTE: ALTER TYPE ... ADD VALUE cannot run inside a transaction
-- and must be committed before the new values can be used in subsequent statements
ALTER TYPE document_status ADD VALUE IF NOT EXISTS 'queued';
ALTER TYPE document_status ADD VALUE IF NOT EXISTS 'failed';
ALTER TYPE document_status ADD VALUE IF NOT EXISTS 'unavailable';
