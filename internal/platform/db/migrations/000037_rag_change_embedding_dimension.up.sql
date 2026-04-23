-- ========================================================================
-- OPERATOR MIGRATION: Change embedding dimension from 1536 to 384
-- ========================================================================
--
-- This migration is DESTRUCTIVE and OPTIONAL.
-- Apply when switching from remote (OpenAI 1536-dim) to local (384-dim) embeddings.
-- Do NOT apply if using remote provider or custom dimensions.
--
-- BEFORE applying:
--   1. Backup your database
--   2. Verify CHATPLATFORM_RAG_EMBEDDING_PROVIDER=local
--   3. Verify CHATPLATFORM_RAG_EMBEDDING_MODEL=all-MiniLM-L6-v2 (or another 384-dim model)
--
-- AFTER applying:
--   1. Restart the sidecar - it will validate dimension matches
--   2. Re-ingest all documents via IngestDocument RPC or bulk script
--   3. Monitor progress: SELECT status, COUNT(*) FROM documents GROUP BY status
--   4. All documents should reach status='ready' when reindex completes
--
-- ========================================================================

-- Drop HNSW index (required before altering vector type)
DROP INDEX IF EXISTS idx_document_chunks_embedding;

-- Truncate all existing chunks (wrong dimension, must reindex)
TRUNCATE document_chunks;

-- Change embedding column dimension from vector(1536) to vector(384)
ALTER TABLE document_chunks ALTER COLUMN embedding TYPE vector(384);

-- Recreate HNSW index with same parameters
CREATE INDEX idx_document_chunks_embedding ON document_chunks
    USING hnsw (embedding vector_cosine_ops)
    WITH (m = 16, ef_construction = 64);

-- Mark all documents for reindex
UPDATE documents SET status = 'pending', chunk_count = 0;
