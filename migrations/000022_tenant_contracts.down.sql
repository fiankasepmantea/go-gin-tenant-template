ALTER TABLE tenants
    DROP CONSTRAINT IF EXISTS tenants_contract_dates_valid,
    DROP CONSTRAINT IF EXISTS tenants_grace_days_valid,
    DROP CONSTRAINT IF EXISTS tenants_contract_amount_valid,
    DROP COLUMN IF EXISTS suspended_reason,
    DROP COLUMN IF EXISTS suspended_at,
    DROP COLUMN IF EXISTS contract_note,
    DROP COLUMN IF EXISTS grace_days,
    DROP COLUMN IF EXISTS contract_ends_on,
    DROP COLUMN IF EXISTS contract_starts_on,
    DROP COLUMN IF EXISTS contract_amount;
