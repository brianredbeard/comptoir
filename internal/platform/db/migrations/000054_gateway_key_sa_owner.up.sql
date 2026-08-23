-- Generalize gateway-key ownership to allow a service-account owner in addition
-- to a user owner. Exactly one owner is set (CHECK). owner_service_account_id
-- references the first-class service_accounts registry (migration 000053).
ALTER TABLE gateway_keys ALTER COLUMN owner_user_id DROP NOT NULL;
ALTER TABLE gateway_keys ADD COLUMN IF NOT EXISTS owner_service_account_id UUID REFERENCES service_accounts(id);
ALTER TABLE gateway_keys ADD CONSTRAINT gateway_keys_one_owner CHECK (
    (owner_user_id IS NOT NULL AND owner_service_account_id IS NULL) OR
    (owner_user_id IS NULL AND owner_service_account_id IS NOT NULL)
);
