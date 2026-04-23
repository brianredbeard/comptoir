-- Add GIN index on document_chunks.metadata for JSONB containment queries (@>)
CREATE INDEX IF NOT EXISTS idx_document_chunks_metadata
    ON document_chunks USING gin (metadata jsonb_path_ops);
