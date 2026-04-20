-- Drop token_usage table
DROP TABLE IF EXISTS token_usage;

-- Remove budget fields from users
ALTER TABLE users DROP COLUMN IF EXISTS budget_reset_day;
ALTER TABLE users DROP COLUMN IF EXISTS monthly_budget_usd;
ALTER TABLE users DROP COLUMN IF EXISTS default_cost_center;

-- Remove cost center from workspaces
ALTER TABLE workspaces DROP COLUMN IF EXISTS cost_center;
