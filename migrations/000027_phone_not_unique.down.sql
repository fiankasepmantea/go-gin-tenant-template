DROP INDEX IF EXISTS users_phone_ix;
CREATE UNIQUE INDEX users_tenant_phone_uq ON users (tenant_id, phone) WHERE deleted_at IS NULL AND tenant_id IS NOT NULL AND phone <> '';
CREATE UNIQUE INDEX users_platform_phone_uq ON users (phone) WHERE deleted_at IS NULL AND tenant_id IS NULL AND phone <> '';
