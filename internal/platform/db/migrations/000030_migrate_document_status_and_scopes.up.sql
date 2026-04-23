-- Migrate existing document data to use new status values
UPDATE documents SET status = 'queued' WHERE status = 'pending';
UPDATE documents SET status = 'failed' WHERE status = 'error';

-- Create join table for message-scoped document focus
CREATE TABLE IF NOT EXISTS message_document_scopes (
    message_id  UUID NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    document_id UUID NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    PRIMARY KEY (message_id, document_id)
);

CREATE INDEX idx_message_document_scopes_message ON message_document_scopes (message_id);
