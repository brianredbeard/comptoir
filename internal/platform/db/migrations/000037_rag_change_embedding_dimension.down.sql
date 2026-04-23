-- Reverse embedding dimension change from 384 back to 1536
-- This is DESTRUCTIVE - all embeddings are truncated

-- Drop HNSW index
DROP INDEX IF EXISTS idx_document_chunks_embedding;

-- Truncate chunks
TRUNCATE document_chunks;

-- Change embedding dimension back to vector(1536)
ALTER TABLE document_chunks ALTER COLUMN embedding TYPE vector(1536);

-- Recreate HNSW index
CREATE INDEX idx_document_chunks_embedding ON document_chunks
    USING hnsw (embedding vector_cosine_ops)
    WITH (m = 16, ef_construction = 64);

-- Reset document status
UPDATE documents SET status = 'pending', chunk_count = 0;
