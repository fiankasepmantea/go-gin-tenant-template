-- The contract of a tenant: what the customer pays for and until when. The platform operator edits it (tenantctl or
-- the operator API); a tenant whose contract ran out, plus the grace days, can no longer sign in. tenants is a
-- platform table without row level security.
ALTER TABLE tenants
    ADD COLUMN contract_amount    bigint,
    ADD COLUMN contract_starts_on date,
    ADD COLUMN contract_ends_on   date,
    ADD COLUMN grace_days         integer     NOT NULL DEFAULT 7,
    ADD COLUMN contract_note      text,
    ADD COLUMN suspended_at       timestamptz,
    ADD COLUMN suspended_reason   text,
    ADD CONSTRAINT tenants_contract_amount_valid CHECK (contract_amount IS NULL OR contract_amount >= 0),
    ADD CONSTRAINT tenants_grace_days_valid CHECK (grace_days BETWEEN 0 AND 365),
    ADD CONSTRAINT tenants_contract_dates_valid CHECK (contract_starts_on IS NULL OR contract_ends_on IS NULL OR contract_ends_on >= contract_starts_on);
