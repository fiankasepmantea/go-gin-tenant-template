-- A WhatsApp number may be shared (a family phone, a demo account, a shared desk phone). Codes are asked for by
-- username or e-mail address, never by number, so nothing needs the number to be unique.
DROP INDEX IF EXISTS users_tenant_phone_uq;
DROP INDEX IF EXISTS users_platform_phone_uq;
CREATE INDEX users_phone_ix ON users (tenant_id, phone) WHERE deleted_at IS NULL AND phone <> '';
