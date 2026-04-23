-- Reverse document_id type change
-- WARNING: This will fail if any non-UUID values exist in document_chunks.document_id
-- (e.g., "attachment:<uuid>" strings). This is acceptable for rollback scenarios
-- where the migration hasn't been used in production yet.

-- Drop the cascade trigger
DROP TRIGGER IF EXISTS trg_cascade_document_chunks ON documents;
DROP FUNCTION IF EXISTS delete_document_chunks_on_doc_delete();

-- Change column type back to UUID
-- This will fail if non-UUID strings exist
ALTER TABLE document_chunks ALTER COLUMN document_id TYPE UUID USING document_id::uuid;

-- Restore FK constraint
ALTER TABLE document_chunks
    ADD CONSTRAINT document_chunks_document_id_fkey
    FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE CASCADE;
