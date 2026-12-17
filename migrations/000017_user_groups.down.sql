DROP TABLE IF EXISTS user_groups;
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_tenant_user_uq;
