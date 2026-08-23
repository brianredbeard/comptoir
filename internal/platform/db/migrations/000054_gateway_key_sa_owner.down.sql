ALTER TABLE gateway_keys DROP CONSTRAINT IF EXISTS gateway_keys_one_owner;
ALTER TABLE gateway_keys DROP COLUMN IF EXISTS owner_service_account_id;
ALTER TABLE gateway_keys ALTER COLUMN owner_user_id SET NOT NULL;
