-- Reverse Part B: Drop unified budgets table
DROP INDEX IF EXISTS budgets_scope_type_enabled;
DROP INDEX IF EXISTS budgets_scope_unique;
DROP TABLE IF EXISTS budgets;

-- Reverse Part A: Restore token_usage constraints

-- Drop indexes added in .up migration
DROP INDEX IF EXISTS idx_token_usage_sa_spend;
DROP INDEX IF EXISTS idx_token_usage_integration_key;
DROP INDEX IF EXISTS idx_token_usage_deployment;

-- Remove columns added in .up migration
ALTER TABLE token_usage DROP COLUMN IF EXISTS integration_key_id;
ALTER TABLE token_usage DROP COLUMN IF EXISTS deployment_id;

-- Restore NOT NULL constraints on conversation_id and message_id
-- WARNING: This will fail if any rows have NULL values
-- Clean up NULL rows before running down migration
ALTER TABLE token_usage ALTER COLUMN message_id SET NOT NULL;
ALTER TABLE token_usage ALTER COLUMN conversation_id SET NOT NULL;

-- Restore FK constraints
-- Re-create the foreign keys that were dropped
ALTER TABLE token_usage ADD CONSTRAINT token_usage_message_id_fkey
    FOREIGN KEY (message_id) REFERENCES messages(id) ON DELETE CASCADE;
ALTER TABLE token_usage ADD CONSTRAINT token_usage_conversation_id_fkey
    FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE;

-- Restore user_id NOT NULL
-- WARNING: This will fail if any rows have NULL user_id
-- Clean up SA rows before running down migration
ALTER TABLE token_usage ALTER COLUMN user_id SET NOT NULL;
