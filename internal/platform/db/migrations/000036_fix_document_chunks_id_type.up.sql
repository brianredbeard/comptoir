-- Fix document_chunks.document_id type mismatch
-- The column was UUID FK to documents(id), but the application sends string values
-- like "attachment:<uuid>" for attachment-sourced documents.
-- This migration changes the column to TEXT and replaces the FK cascade with a trigger.

-- Drop FK constraint
ALTER TABLE document_chunks DROP CONSTRAINT IF EXISTS document_chunks_document_id_fkey;

-- Change column type to TEXT
ALTER TABLE document_chunks ALTER COLUMN document_id TYPE TEXT;

-- Create cascade-replacement trigger function
CREATE OR REPLACE FUNCTION delete_document_chunks_on_doc_delete()
RETURNS trigger AS $$
BEGIN
    DELETE FROM document_chunks WHERE document_id = OLD.id::text;
    RETURN OLD;
END;
$$ LANGUAGE plpgsql;

-- Create trigger to maintain cascade behavior for document-backed chunks
CREATE TRIGGER trg_cascade_document_chunks
    AFTER DELETE ON documents
    FOR EACH ROW
    EXECUTE FUNCTION delete_document_chunks_on_doc_delete();

-- Note: Attachment-backed chunks (document_id like "attachment:<uuid>")
-- have no documents row, so this trigger doesn't apply to them.
-- Those are cleaned up by AttachmentStore.Delete() in the Go server.
