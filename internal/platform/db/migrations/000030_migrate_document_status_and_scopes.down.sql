-- Drop the message_document_scopes table
DROP TABLE IF EXISTS message_document_scopes;

-- Revert status names back to original values
UPDATE documents SET status = 'pending' WHERE status = 'queued';
UPDATE documents SET status = 'error' WHERE status = 'failed';
