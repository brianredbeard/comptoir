-- Partial index for deleted messages admin query
-- Only indexes deleted rows to keep index size small
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_messages_deleted_at
ON messages (deleted_at)
WHERE deleted_at IS NOT NULL;
