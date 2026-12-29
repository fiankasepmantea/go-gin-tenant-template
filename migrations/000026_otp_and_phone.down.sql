DROP TABLE IF EXISTS otp_codes;
DROP INDEX IF EXISTS users_platform_phone_uq;
DROP INDEX IF EXISTS users_tenant_phone_uq;
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_phone_format;
ALTER TABLE users DROP COLUMN IF EXISTS phone;
